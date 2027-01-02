package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf16"
)

func wideINI(s string) []byte {
	data := []byte{0xff, 0xfe}
	for _, ch := range utf16.Encode([]rune(s)) {
		data = binary.LittleEndian.AppendUint16(data, ch)
	}
	return data
}

const desktopSection = "[.ShellClassInfo]\r\nLocalizedResourceName="
const desktopSuccess = "已把显示名设为真实文件夹名，并删除 desktop.ini"

func TestDesktopShortName(t *testing.T) {
	k := newKey()
	root := t.TempDir()
	path := sample(t, filepath.Join(root, strings.Repeat("a", maxFileName+1)), []byte("keep"))
	b := scan(t, path)
	for _, name := range []string{"desktop.ini", "Desktop.INI", "DESKTOP.INI", "dEsKTop.iNi"} {
		err := validateShortName(name, false)
		if err == nil || !strings.Contains(err.Error(), desktopFile) || !strings.Contains(err.Error(), "配置") {
			t.Fatalf("%q: missing dialog explanation: %v", name, err)
		}
		if _, err := b.prepare(t.Context(), k, Encrypt, map[string]string{path: name}); err == nil {
			t.Fatal("accepted reserved short name", name)
		}
		if err := validateShortName(name, true); err != nil {
			t.Fatal("unexpected directory restriction", err)
		}
	}
	if only(t, root) != path || string(read(t, path)) != "keep" {
		t.Fatal("preflight changed the source")
	}
}

func checkDesktopPreserved(t *testing.T, data []byte, reason string) {
	t.Helper()
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "Disk")
	path := sample(t, filepath.Join(root, desktopFile), data)
	auto(t, k, root, 2, 4096)
	enc := only(t, dir)
	log := run(t, prepare(t, scan(t, enc), k, Decrypt, nil), k, Options{}, Summary{OK: 2})
	if only(t, dir) != root || only(t, root) != path || !bytes.Equal(read(t, path), data) {
		t.Fatal("lost or changed ordinary file", log)
	}
	file := log[0]
	if !file.Plaintext || file.Target != path || file.Verification != Verified ||
		file.Withdrawal != NoWithdrawal || !strings.Contains(file.line(), "疑似普通文件，已保留，请核对") ||
		!strings.Contains(file.Detail, reason) || strings.Contains(file.line()+log[1].line(), "删除") {
		t.Fatal(log)
	}
}

func TestDesktopQuotedInfoTipRoundTrip(t *testing.T) {
	// A valid display name would authorize cleanup if the bad tip were missed.
	const prefix = desktopSection + "中文名\r\nInfoTip="
	for _, tip := range []struct{ label, value string }{
		{"empty", "\"\""},
		{"todo", "\"TODO\""},
		{"singleEmpty", "''"},
		{"singleTodo", "'tOdO'"},
		{"blank", "\" \t\""},
		{"draft", " \t\" 待填写 \""},
	} {
		for _, tail := range []struct{ label, space string }{
			{"none", ""}, {"space", " "}, {"tab", "\t"}, {"mixed", " \t "},
		} {
			ini := prefix + tip.value + tail.space + "\r\n"
			label := tip.label + "/" + tail.label
			t.Run("UTF8/"+label, func(t *testing.T) {
				checkDesktopPreserved(t, []byte(ini), errDesktopOrdinary.Error())
			})
			t.Run("UTF16LE/"+label, func(t *testing.T) {
				checkDesktopPreserved(t, wideINI(ini), errDesktopOrdinary.Error())
			})
		}
	}
}

func TestDesktopAmbiguousQuotesRoundTrip(t *testing.T) {
	const name = desktopSection + "中文名\n"
	const icon = "[.ShellClassInfo]\nIconResource=keep.ico,0\n"
	for _, tc := range []struct{ label, ini string }{
		{"lone", name + "InfoTip='"},
		{"openSingle", name + "InfoTip='说明 \t"},
		{"openDouble", name + "InfoTip=\"说明"},
		{"closeOnly", name + "InfoTip=说明\" "},
		{"mismatch", name + "InfoTip='说明\""},
		{"embedded", name + "InfoTip=\"甲\"乙\""},
		{"nested", name + "InfoTip=\"'TODO'\" "},
		{"adjacent", name + "InfoTip=\"甲\"\"乙\""},
		{"suffix", name + "InfoTip=\"说明\" \t备注"},
		{"suffixIndex", name + "InfoTip=\"说明\",0"},
		{"afterIcon", icon + "InfoTip=\"\" \t备注"},
		{"unclosedName", icon + "LocalizedResourceName='中文名"},
		{"mixedPath", name + "IconResource=\"my'icon.ico\",0"},
		{"nestedPath", name + "IconResource='\"keep.ico\",0'"},
		{"reference", name + "InfoTip=@\"a'b.dll\",-1"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			checkDesktopPreserved(t, []byte(tc.ini), errDesktopOrdinary.Error())
		})
	}
}

func TestDesktopOrdinaryRoundTrip(t *testing.T) {
	const section = "[.ShellClassInfo]\n"
	for _, tc := range []struct {
		label string
		data  []byte
	}{
		{"empty", nil},
		{"document", []byte("普通文档\n含 [.ShellClassInfo] 示例")},
		{"binary", bytes.Repeat([]byte{1, 2, 0, 0xff}, 20000)},
		{"otherSection", []byte("[other]\nLocalizedResourceName=不要改名")},
		{"sectionOnly", []byte("[.ShellClassInfo]\n;comment")},
		{"otherKey", []byte("[.ShellClassInfo]\nNotes=保留")},
		{"mixedText", []byte(desktopSection + "示例\n这是笔记")},
		{"badSurrogate", append(wideINI(desktopSection+"text"), 0, 0xd8)},
		{"truncatedWide", append(wideINI(desktopSection+"名字\r\n"), 'X')},
		{"unknownWide", []byte{0, '[', 0, '.', 0, 'S', 0, ']'}},
		{"wideNoConfig", wideINI(";注释\r\n[other]\nkey=value")[2:]},
		{"blank", []byte(desktopSection + "\r\n")},
		{"badCharacter", []byte(desktopSection + "a:b")},
		{"device", []byte(desktopSection + "Nul.txt")},
		{"path", []byte(desktopSection + "../escape")},
		{"trailingSpace", []byte(desktopSection + "Folder ")},
		{"spaceInsideQuotes", []byte(desktopSection + "\"Folder \" \t")},
		{"reserved", []byte(desktopSection + ".yinxia-tmp-demo")},
		{"long", []byte(desktopSection + strings.Repeat("中", 54))},
		{"largeLine", []byte(desktopSection + strings.Repeat("x", 70<<10))},
		{"indexDraftWithNotes", []byte(section + "IconIndex=待填写\n[笔记]\n内容=草稿")},
		{"indexDraft", []byte(section + "IconIndex=待填写")},
		{"flagsDraft", []byte(section + "Flags=草稿")},
		{"blankDraft", []byte(desktopSection + "\n[笔记]\n内容=草稿")},
		{"placeholder", []byte(desktopSection + "待填写")},
		{"emptyQuotes", []byte(desktopSection + "\"   \"")},
		{"withNotes", wideINI(desktopSection + "中文名\r\n[笔记]\r\n内容=保留")},
		{"withUnknownKey", []byte(desktopSection + "中文名\nNote=保留")},
		{"withInvalidFlags", []byte(desktopSection + "中文名\nFlags=草稿")},
		{"withInvalidIndex", []byte(desktopSection + "中文名\nIconResource=x.ico,0\nIconIndex=草稿")},
		{"withEmptyName", []byte(section + "IconResource=x.ico,0\nLocalizedResourceName=  ")},
		{"duplicateName", []byte(desktopSection + "中文名\nlocalizedresourcename=另一个")},
		{"badReference", []byte(desktopSection + "@todo")},
		{"indexOnly", []byte(section + "IconIndex=1")},
		{"iconFileOnly", []byte(section + "IconFile=keep.ico")},
		{"badIcon", []byte(section + "IconResource=待填写,0")},
		{"badIconPath", []byte(section + "IconResource=bad?.ico,1")},
		{"indexOverflow", []byte(section + "IconResource=x.ico\nIconIndex=2147483648")},
		{"badInlineIndex", []byte(section + "IconResource=foo.ico,待填写")},
		{"quotedPathBadIndex", []byte(section + "IconResource=\"keep.ico\",0备注")},
		{"conflictingIndices", []byte(section + "IconResource=foo.ico,0\nIconIndex=1")},
		{"orphanIndex", []byte(desktopSection + "中文名\nIconIndex=0")},
		{"hiddenAfterSpaces", []byte(desktopSection + "中文名\n" + strings.Repeat(" ", 65536) + "记录=保留;备注")},
		{"onlyInfoTip", []byte(section + "InfoTip=保留笔记")},
		{"otherBeforeShell", []byte("[other]\nLocalizedResourceName=错\r\n" + desktopSection + "DISK")},
		{"otherAfterIcon", []byte(section + "IconResource=foo.ico,1\n[other]\nLocalizedResourceName=别处")},
		{"invalidView", []byte(desktopSection + "照片\n[ViewState]\nMode=草稿")},
	} {
		t.Run(tc.label, func(t *testing.T) {
			checkDesktopPreserved(t, tc.data, "")
		})
	}
}

func TestDesktopUnicodeRoundTrip(t *testing.T) {
	for _, name := range []string{"deſktop.ini", "desKtop.ini", "DEſKTOP.INI"} {
		t.Run(name, func(t *testing.T) {
			if !strings.EqualFold(name, desktopFile) || validateShortName(name, false) != nil {
				t.Fatal("expected an allowed Unicode variant")
			}
			k := newKey()
			dir := t.TempDir()
			root := filepath.Join(dir, "Disk")
			data := wideINI(desktopSection + "不要改名")
			path := sample(t, filepath.Join(root, name), data)
			auto(t, k, root, 2, 0)
			plan := prepare(t, scan(t, only(t, dir)), k, Decrypt, nil)
			if len(plan.desktopRestores().files) != 0 {
				t.Fatal("Unicode variant entered desktop.ini processing")
			}
			run(t, plan, k, Options{}, Summary{OK: 2})
			if only(t, dir) != root || only(t, root) != path || !bytes.Equal(read(t, path), data) {
				t.Fatal("Unicode variant was changed")
			}
		})
	}
}

func TestDesktopRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name         string
		data         []byte
		want, detail string
	}{
		{"UTF16LE", wideINI(desktopSection + "照片 🌸\r\nIconResource=other.ico,0\r\n[ViewState]\r\nMode=1"), "照片 🌸", desktopSuccess},
		{"noBOM", wideINI(desktopSection + "相册")[2:], "相册", desktopSuccess},
		{"noBOMChineseComment", wideINI(";中文注释\r\n" + desktopSection + "旅行照片")[2:], "旅行照片", desktopSuccess},
		{"noBOMSpacedComment", wideINI(" ; 中文注释\r\n  " + desktopSection + "旅行照片")[2:], "旅行照片", desktopSuccess},
		{"BOMChineseComment", wideINI(";中文注释\r\n" + desktopSection + "旅行照片"), "旅行照片", desktopSuccess},
		{"noBOMLongComment", wideINI(";" + strings.Repeat("中", 40000) + "\n" + desktopSection + "照片")[2:], "照片", desktopSuccess},
		{"UTF8", []byte(desktopSection + "中文=名称\nIconFile=keep.ico\nIconIndex=0"), "中文=名称", desktopSuccess},
		{"case", []byte("\xef\xbb\xbf[.shellclassInfo]\r\n; comment\n localizedresourcename = \"DISK\"\n"), "DISK", desktopSuccess},
		{"same", []byte(desktopSection + "Disk\r\nInfoTip=内容"), "Disk", "保留原文件夹名"},
		{"nameOnly", []byte(desktopSection + "中文名"), "中文名", desktopSuccess},
		{"quotedName", wideINI(desktopSection + "\t\"中文名\" \t"), "中文名", desktopSuccess},
		{"quotedTip", []byte(desktopSection + "中文名\nInfoTip= \t'相册说明'\t "), "中文名", desktopSuccess},
		{"quotedModule", []byte(desktopSection + "中文名\nInfoTip=@\"local module.dll\",-1"), "中文名", desktopSuccess},
		{"icons", []byte("[.ShellClassInfo]\nIconResource=keep.ico,0"), "Disk", "保留原文件夹名"},
		{"iconWithPath", []byte("[.ShellClassInfo]\nIconResource=\"C:\\My Icons\\keep.ico\",0\nIconIndex=0"), "Disk", "保留原文件夹名"},
		{"quotedIcon", wideINI("[.ShellClassInfo]\r\nIconResource= \"keep.ico,0\"\t "), "Disk", "保留原文件夹名"},
		{"iconIndex", []byte("[.ShellClassInfo]\nIconResource=%SystemRoot%\\system32\\shell32.dll\nIconIndex=-123"), "Disk", "保留原文件夹名"},
		{"legacyIcon", []byte("[.ShellClassInfo]\nIconIndex=0\nIconFile=keep.ico"), "Disk", "保留原文件夹名"},
		{"resource", wideINI(desktopSection + "@yinxia-nonexistent-test.dll,-142"), "Disk", "无法解析资源引用，显示名可能变回磁盘名"},
		{"limit", []byte(desktopSection + strings.Repeat("a", maxDirName)), strings.Repeat("a", maxDirName), desktopSuccess},
		{"UTF16CrossBoundary", wideINI(";" + strings.Repeat("中", 32766) + "🌸\r\n" + desktopSection + "跨界"), "跨界", desktopSuccess},
		{"UTF8CrossBoundary", []byte("\xef\xbb\xbf;" + strings.Repeat("a", 65534) + "中\n" + desktopSection + "跨界"), "跨界", desktopSuccess},
		{"UTF8LongChinese", []byte(";" + strings.Repeat("中文", 40000) + "\n" + desktopSection + "照片"), "照片", desktopSuccess},
		{"longComment", []byte(";" + strings.Repeat("x", 70<<10) + "\n" + desktopSection + "名"), "名", desktopSuccess},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			k := newKey()
			root := filepath.Join(dir, "Disk")
			sample(t, filepath.Join(root, "DeSkToP.InI"), tc.data)
			sample(t, filepath.Join(root, "keep.ico"), []byte("keep"))
			auto(t, k, root, 3, 4096)
			enc := only(t, dir)
			if len(contents(t, enc)) != 2 {
				t.Fatal("expected two ciphertexts")
			}
			for _, name := range contents(t, enc) {
				data := read(t, filepath.Join(enc, name))
				if !reservedCipherName(name, false) || !bytes.HasPrefix(data, []byte(magic)) || bytes.Contains(data, []byte("LocalizedResourceName")) {
					t.Fatalf("unexpected plaintext %q", name)
				}
			}
			log := run(t, prepare(t, scan(t, enc), k, Decrypt, nil), k, Options{}, Summary{OK: 3})
			got := only(t, dir)
			if filepath.Base(got) != tc.want || only(t, got) != filepath.Join(got, "keep.ico") || string(read(t, only(t, got))) != "keep" {
				t.Fatal(got, log)
			}
			for _, r := range log {
				if r.Path == enc {
					if !r.RestoredDir || r.Target != got || !strings.Contains(r.line(), tc.detail) || !strings.Contains(r.line(), "删除 desktop.ini") {
						t.Fatal(r.line())
					}
					if tc.detail != desktopSuccess && tc.detail != "保留原文件夹名" && !strings.Contains(r.line(), "显示名未能设为真实文件夹名") {
						t.Fatal(r.line())
					}
					return
				}
			}
			t.Fatal("missing folder report")
		})
	}
}

func TestDesktopLongLineEncoding(t *testing.T) {
	const head = desktopSection + "中文名\r\n;"
	for _, n := range []int{65535, 65536, 70000} {
		t.Run("UTF8/"+strconv.Itoa(n), func(t *testing.T) {
			data := []byte("\xef\xbb\xbf" + head + strings.Repeat("a", n-1) + "\xff")
			checkDesktopPreserved(t, data, "编码损坏")
		})
	}
	wide := wideINI(head + strings.Repeat("中", 34999))
	t.Run("UTF16/70000", func(t *testing.T) {
		checkDesktopPreserved(t, append(wide, 0x00, 0xd8), "编码损坏")
	})
	t.Run("UTF16/lowSurrogate", func(t *testing.T) {
		checkDesktopPreserved(t, append(wide, 0x00, 0xdc, '\n', 0), "编码损坏")
	})
	t.Run("UTF8/incomplete", func(t *testing.T) {
		checkDesktopPreserved(t, []byte("\xef\xbb\xbf"+head+strings.Repeat("中", 30000)+"\xe4\xb8\n"), "编码损坏")
	})
	t.Run("noBOM/unknown", func(t *testing.T) {
		checkDesktopPreserved(t, []byte(head+strings.Repeat("a", 69999)+"\xff"), "无法确认")
	})
	t.Run("UTF16/65536", func(t *testing.T) {
		data := wideINI(head + strings.Repeat("a", 32767))
		checkDesktopPreserved(t, append(data, 0x00, 0xd8, '\r', 0), "编码损坏")
	})
	t.Run("UTF16/noBOM", func(t *testing.T) {
		checkDesktopPreserved(t, append(wide[2:], 0x00, 0xd8), "无法确认")
	})
	t.Run("UTF8/multipleBuffers", func(t *testing.T) {
		data := []byte("\xef\xbb\xbf" + head + strings.Repeat("中", 70000) + "\xf0\x80\x80\x80\n")
		checkDesktopPreserved(t, data, "编码损坏")
	})
}

func TestDesktopResourceResolution(t *testing.T) {
	const ref = "@%SystemRoot%\\system32\\shell32.dll,-21770"
	for _, tc := range []struct{ resolved, want, detail string }{
		{"文档", "文档", desktopSuccess},
		{"Disk", "", "保留原文件夹名"},
		{"AUX", "", "名称不合法"},
		{"@again", "", "无法解析"},
		{"", "", "无法解析"},
	} {
		d := desktopName{name: ref, config: true}
		d.propose("Disk", func(s string) string {
			if s != ref {
				t.Fatal(s)
			}
			return tc.resolved
		})
		if d.name != tc.want || !strings.Contains(d.detail(true), tc.detail) || !strings.Contains(d.detail(true), "资源引用") {
			t.Fatal(d)
		}
	}
}

func TestDesktopReadFailure(t *testing.T) {
	// A one-time error during encoding detection must not look like an
	// empty INI. The same applies to an error half-way through a name.
	for _, data := range [][]byte{
		{0xff, 0xfe},
		[]byte(desktopSection + strings.Repeat("x", 5000)),
		[]byte(desktopSection + "完整名称\r\n;" + strings.Repeat("x", 5000)),
	} {
		name, err := readDesktopName(t.Context(), iotest.TimeoutReader(bytes.NewReader(data)))
		if name != "" || !errors.Is(err, iotest.ErrTimeout) {
			t.Fatal(name, err)
		}
	}
	// An I/O failure in a discarded suffix is not an encoding warning.
	long := strings.NewReader(desktopSection + "名字\n;" + strings.Repeat("中", 70000))
	src := io.MultiReader(long, iotest.ErrReader(iotest.ErrTimeout))
	var d desktopName
	if err := d.inspect(t.Context(), src); !errors.Is(err, iotest.ErrTimeout) || d.isConfig() {
		t.Fatal(d, err)
	}
}

func TestDesktopNested(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	a := filepath.Join(dir, "root")
	b := filepath.Join(a, "middle")
	c := filepath.Join(b, "child")
	sample(t, filepath.Join(a, desktopFile), wideINI(desktopSection+"根目录"))
	sample(t, filepath.Join(c, desktopFile), []byte(desktopSection+"新子目录"))
	sample(t, filepath.Join(c, "test.bin"), []byte("hello"))
	auto(t, k, a, 6, 7)
	enc := only(t, dir)
	log := run(t, prepare(t, scan(t, enc), k, Decrypt, nil), k, Options{}, Summary{OK: 6})
	root := only(t, dir)
	sub := only(t, only(t, root))
	if root != filepath.Join(dir, "根目录") || sub != filepath.Join(root, "middle", "新子目录") || string(read(t, only(t, sub))) != "hello" {
		t.Fatal(log)
	}
	count := 0
	for _, r := range log {
		if strings.Contains(r.line(), desktopSuccess) {
			count++
		}
		if r.Plaintext && !sameOrInside(r.Target, root) {
			t.Fatal(r)
		}
	}
	if count != 2 {
		t.Fatal(log)
	}
}

func TestDesktopConflicts(t *testing.T) {
	for _, mode := range []string{"file", "directory", "late", "planned", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			k := newKey()
			root := filepath.Join(dir, "root")
			sample(t, filepath.Join(root, desktopFile), []byte(desktopSection+"straße"))
			auto(t, k, root, 2, 0)
			paths := []string{only(t, dir)}
			witness := filepath.Join(dir, "STRAẞE")
			want := 2
			warnings := 1
			switch mode {
			case "file":
				sample(t, witness, []byte("keep"))
			case "directory":
				witness = sample(t, filepath.Join(witness, "keep"), []byte("keep"))
			case "planned", "duplicate":
				other := witness
				if mode == "duplicate" {
					other = filepath.Join(dir, "other")
					sample(t, filepath.Join(other, desktopFile), []byte(desktopSection+"STRAẞE"))
					warnings++
					want++
				}
				witness = sample(t, filepath.Join(other, "keep"), []byte("keep"))
				auto(t, k, other, want, 0)
				for _, name := range contents(t, dir) {
					if path := filepath.Join(dir, name); path != paths[0] {
						paths = append(paths, path)
					}
				}
				want += 2
			}
			plan := prepare(t, scan(t, paths...), k, Decrypt, nil)
			if mode == "late" {
				sample(t, witness, []byte("keep"))
			}
			log := run(t, plan, k, Options{}, Summary{OK: want})
			for _, r := range log {
				if strings.Contains(r.line(), "冲突") && strings.Contains(r.line(), "显示名未能设为真实文件夹名") && strings.Contains(r.line(), "删除 desktop.ini") {
					warnings--
				}
			}
			if warnings != 0 || len(contents(t, dir)) != 2 || len(contents(t, root)) != 0 || string(read(t, witness)) != "keep" || mode == "duplicate" && only(t, filepath.Dir(witness)) != witness {
				t.Fatal(log)
			}
		})
	}
}

func TestDesktopScope(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "folder")
	ini := sample(t, filepath.Join(root, desktopFile), []byte(desktopSection+"keep"))
	auto(t, k, ini, 1, 0)
	auto(t, k, only(t, root), 1, 0)
	if only(t, root) != ini || string(read(t, ini)) != desktopSection+"keep" {
		t.Fatal("single file changed")
	}
	auto(t, k, root, 2, 0)
	enc := only(t, dir)
	existing := sample(t, filepath.Join(enc, desktopFile), []byte("original"))
	log := run(t, prepare(t, scan(t, enc), k, Decrypt, nil), k, Options{SkipConflicts: true}, Summary{Skipped: 3})
	if only(t, dir) != enc || len(contents(t, enc)) != 2 || string(read(t, existing)) != "original" {
		t.Fatal(log)
	}
}

func TestDesktopMoveFailure(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "folder")
	sample(t, filepath.Join(root, desktopFile), []byte(desktopSection+"Renamed"))
	sample(t, filepath.Join(root, "sub", "report.txt"), []byte("content"))
	auto(t, k, root, 4, 0)
	enc := only(t, dir)
	plan := prepare(t, scan(t, enc), k, Decrypt, nil)
	originals := map[string][]byte{}
	for _, j := range plan.jobs {
		if !j.Dir {
			originals[filepath.Base(j.Path)] = read(t, j.Path)
		}
	}
	// A late directory change must abort the move after both files have been
	// published, without losing either version, even in an already moved child.
	late := sample(t, filepath.Join(enc, "added"), []byte("keep"))
	log := run(t, plan, k, Options{}, Summary{OK: 1, Failed: 3})
	if only(t, dir) != enc || string(read(t, late)) != "keep" || string(read(t, filepath.Join(enc, "sub", "report.txt"))) != "content" || string(read(t, filepath.Join(enc, desktopFile))) != desktopSection+"Renamed" {
		t.Fatal(log)
	}
	for _, r := range log {
		if r.Status == Failure && !strings.Contains(r.line(), "源密文") {
			t.Fatal(r.line())
		}
		if r.Plaintext {
			name := filepath.Base(r.Path)
			if !bytes.Equal(read(t, filepath.Join(filepath.Dir(r.Target), name)), originals[name]) {
				t.Fatal(r)
			}
			delete(originals, name)
		}
	}
	if len(originals) != 0 {
		t.Fatal("missing ciphertext reports")
	}
}

func TestDesktopUntrustedInput(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "folder")
	sample(t, filepath.Join(root, desktopFile), []byte(desktopSection+"wrong"))
	auto(t, k, root, 2, 0)
	enc := only(t, dir)
	cipher := only(t, enc)
	data := read(t, cipher)
	data[len(data)-1] ^= 1
	sample(t, cipher, data)
	log := run(t, prepare(t, scan(t, enc), k, Decrypt, nil), k, Options{}, Summary{Failed: 1, Skipped: 1})
	if only(t, dir) != enc || only(t, enc) != cipher || !bytes.Equal(data, read(t, cipher)) {
		t.Fatal(log)
	}
}

func TestDesktopCleanupFailure(t *testing.T) {
	for _, mode := range []string{"readOnly", "replaced", "sameMetadata", "cancel", "cancelReplaced", "cancelOrdinary"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			k := newKey()
			root := filepath.Join(dir, "folder")
			content, folder := desktopSection+"Renamed", "Renamed"
			if mode == "cancelOrdinary" {
				content, folder = "普通文件", "folder"
			}
			sample(t, filepath.Join(root, desktopFile), []byte(content))
			auto(t, k, root, 2, 0)
			enc := only(t, dir)
			cipher := only(t, enc)
			data := read(t, cipher)
			second := filepath.Join(t.TempDir(), "empty")
			if err := os.Mkdir(second, 0700); err != nil {
				t.Fatal(err)
			}
			auto(t, k, second, 1, 0)
			other := only(t, filepath.Dir(second))
			plan := prepare(t, scan(t, enc, other), k, Decrypt, nil)
			target := filepath.Join(dir, folder, desktopFile)
			canceling := strings.HasPrefix(mode, "cancel")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var log []Result
			s, err := plan.run(ctx, k, Options{Report: func(r Result) {
				log = append(log, r)
				if r.Path != other {
					return
				}
				switch mode {
				case "readOnly":
					if err := os.Chmod(target, 0400); err != nil {
						t.Fatal(err)
					}
				case "replaced", "cancelReplaced":
					if err := os.Rename(target, target+".saved"); err != nil {
						t.Fatal(err)
					}
					sample(t, target, []byte("unrelated"))
				case "sameMetadata":
					st, err := os.Stat(target)
					if err != nil {
						t.Fatal(err)
					}
					f, err := os.OpenFile(target, os.O_WRONLY, 0)
					if err != nil {
						t.Fatal(err)
					}
					_, writeErr := f.WriteAt([]byte("X"), st.Size()-1)
					if err = errors.Join(writeErr, f.Close(), os.Chtimes(target, st.ModTime(), st.ModTime())); err != nil {
						t.Fatal(err)
					}
				}
				if canceling {
					cancel()
				}
			}})
			if mode == "readOnly" {
				defer os.Chmod(target, 0600)
			}
			if len(log) != 3 || !bytes.Equal(data, read(t, filepath.Join(filepath.Dir(target), filepath.Base(cipher)))) || strings.Contains(log[2].line(), desktopSuccess) {
				t.Fatal(log)
			}
			file := log[1]
			if strings.Contains(file.line(), "隐藏和系统属性") != (mode != "cancelOrdinary") {
				t.Fatal(file.line())
			}
			if canceling {
				if !errors.Is(err, context.Canceled) || !errors.Is(file.Err, context.Canceled) || !strings.Contains(file.Detail, "已取消") {
					t.Fatal(s, err, log)
				}
				if mode == "cancelOrdinary" || mode == "cancel" && runtime.GOOS == "windows" {
					if !canceledOnly(file.Err) || file.Status != Skipped || s != (Summary{OK: 2, Skipped: 1}) {
						t.Fatal(s, file)
					}
				} else {
					cause := errors.ErrUnsupported
					if runtime.GOOS == "windows" {
						cause = changed
					}
					if !errors.Is(file.Err, cause) || canceledOnly(file.Err) || file.Status != Failure ||
						s != (Summary{OK: 2, Failed: 1}) || !strings.Contains(file.Detail, "无法确认隐藏和系统属性") {
						t.Fatal(s, file)
					}
				}
			} else if err != nil || s != (Summary{OK: 2, Failed: 1}) {
				t.Fatal(s, err, log)
			}
			if runtime.GOOS != "windows" && (mode == "readOnly" || mode == "replaced") {
				// The non-Windows attribute fallback always returns ErrUnsupported.
				err := log[1].Err
				if !errors.Is(err, errors.ErrUnsupported) ||
					mode == "replaced" && !errors.Is(err, changed) ||
					mode == "readOnly" && !strings.Contains(err.Error(), "删除 desktop.ini 失败") {
					t.Fatalf("lost cleanup or fallback cause: %v", err)
				}
			}
			got := string(read(t, target))
			if mode == "sameMetadata" {
				if got != desktopSection+"RenameX" || log[1].Verification != VerifyFailed {
					t.Fatal(got, log)
				}
				return
			}
			if mode == "replaced" || mode == "cancelReplaced" {
				content = "unrelated"
			}
			if got != content {
				t.Fatal(got)
			}
		})
	}
}

func TestDesktopAncestorMoveCollision(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "root")
	sample(t, filepath.Join(root, "child", desktopFile), []byte(desktopSection+"Renamed"))
	auto(t, k, root, 3, 0)
	enc := only(t, dir)
	cipher := only(t, only(t, enc))
	original := read(t, cipher)
	plan := prepare(t, scan(t, enc), k, Decrypt, nil)
	witness := sample(t, filepath.Join(root, "existing"), []byte("keep"))
	log := run(t, plan, k, Options{}, Summary{OK: 1, Failed: 2})
	moved := only(t, enc)
	if moved != filepath.Join(enc, "Renamed") || !bytes.Equal(read(t, filepath.Join(moved, filepath.Base(cipher))), original) ||
		string(read(t, filepath.Join(moved, desktopFile))) != desktopSection+"Renamed" || string(read(t, witness)) != "keep" {
		t.Fatal(log)
	}
	for _, r := range log {
		if r.Plaintext && (!strings.Contains(r.line(), "源密文") || r.Status != Failure) || strings.Contains(r.line(), desktopSuccess) {
			t.Fatal(r.line())
		}
	}
}

func TestDesktopExistingPlainINI(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "root")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	auto(t, k, root, 1, 0)
	enc := only(t, dir)
	sample(t, filepath.Join(enc, desktopFile), []byte(desktopSection+"unrelated"))
	log := run(t, prepare(t, scan(t, enc), k, Decrypt, nil), k, Options{}, Summary{OK: 1, Skipped: 1})
	if only(t, dir) != root || string(read(t, only(t, root))) != desktopSection+"unrelated" {
		t.Fatal(log)
	}
}
