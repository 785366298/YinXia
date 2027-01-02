package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

func TestDesktopOrdinaryRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		label string
		data  []byte
		check bool
	}{
		{"empty", nil, false},
		{"document", []byte("普通文档\n含 [.ShellClassInfo] 示例"), false},
		{"binary", bytes.Repeat([]byte{1, 2, 0, 0xff}, 20000), false},
		{"otherSection", []byte("[other]\nLocalizedResourceName=不要改名"), false},
		{"sectionOnly", []byte("[.ShellClassInfo]\n;comment"), false},
		{"otherKey", []byte("[.ShellClassInfo]\nNotes=保留"), false},
		{"mixedText", []byte(desktopSection + "示例\n这是笔记"), false},
		{"badSurrogate", append(wideINI(desktopSection+"text"), 0, 0xd8), true},
		{"truncatedWide", append(wideINI(desktopSection+"名字\r\n"), 'X'), true},
		{"unknownWide", []byte{0, '[', 0, '.', 0, 'S', 0, ']'}, true},
		{"wideNoConfig", wideINI(";注释\r\n[other]\nkey=value")[2:], true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			k := newKey()
			dir := t.TempDir()
			root := filepath.Join(dir, "Disk")
			path := sample(t, filepath.Join(root, desktopFile), tc.data)
			auto(t, k, root, 2, 4096)
			enc := only(t, dir)
			log := run(t, prepare(t, scan(t, enc), k, Decrypt, nil), k, Options{}, Summary{OK: 2})
			if only(t, dir) != root || only(t, root) != path || !bytes.Equal(read(t, path), tc.data) {
				t.Fatal("lost or changed ordinary file", log)
			}
			for _, r := range log {
				if r.Withdrawal != NoWithdrawal || strings.Contains(r.line(), "删除") ||
					(r.Plaintext && (r.Target != path || r.Verification != Verified || !strings.Contains(r.Detail, "普通文件") ||
						tc.check && !strings.Contains(r.Detail, "核对"))) {
					t.Fatal(r)
				}
			}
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
		{"UTF8", []byte(desktopSection + "中文=名称\nIconFile=keep.ico"), "中文=名称", desktopSuccess},
		{"case", []byte("\xef\xbb\xbf[other]\nLocalizedResourceName=错\r\n[.shellclassInfo]\r\n; comment\n localizedresourcename = \"DISK\"\n"), "DISK", desktopSuccess},
		{"same", []byte(desktopSection + "Disk\r\nInfoTip=内容"), "Disk", "保留原文件夹名"},
		{"icons", []byte("[.ShellClassInfo]\nIconResource=foo,1\n[other]\nLocalizedResourceName=别处"), "Disk", "保留原文件夹名"},
		{"blank", []byte(desktopSection + "\r\n"), "Disk", "显示名为空"},
		{"resource", wideINI(desktopSection + "@yinxia-nonexistent-test.dll,-142"), "Disk", "无法解析资源引用，显示名可能变回磁盘名"},
		{"badCharacter", []byte(desktopSection + "a:b"), "Disk", "名称不合法"},
		{"device", []byte(desktopSection + "Nul.txt"), "Disk", "保留设备名"},
		{"path", []byte(desktopSection + "../escape"), "Disk", "名称不合法"},
		{"trailingSpace", []byte(desktopSection + "Folder "), "Disk", "名称不合法"},
		{"reserved", []byte(desktopSection + ".yinxia-tmp-demo"), "Disk", "暂存文件"},
		{"long", []byte(desktopSection + strings.Repeat("中", 54)), "Disk", "名称过长"},
		{"limit", []byte(desktopSection + strings.Repeat("a", maxDirName)), strings.Repeat("a", maxDirName), desktopSuccess},
		{"largeLine", []byte(desktopSection + strings.Repeat("x", 70<<10)), "Disk", "所在行过长"},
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
	for _, mode := range []string{"readOnly", "replaced", "sameMetadata", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			k := newKey()
			root := filepath.Join(dir, "folder")
			sample(t, filepath.Join(root, desktopFile), []byte(desktopSection+"Renamed"))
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
			target := filepath.Join(dir, "Renamed", desktopFile)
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
				case "replaced":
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
				case "cancel":
					cancel()
				}
			}})
			if mode == "readOnly" {
				defer os.Chmod(target, 0600)
			}
			if mode == "cancel" {
				if !errors.Is(err, context.Canceled) || s != (Summary{OK: 2, Skipped: 1}) {
					t.Fatal(s, err, log)
				}
			} else if err != nil || s != (Summary{OK: 2, Failed: 1}) {
				t.Fatal(s, err, log)
			}
			if len(log) != 3 || !bytes.Equal(data, read(t, filepath.Join(filepath.Dir(target), filepath.Base(cipher)))) || !strings.Contains(log[1].line(), "隐藏和系统属性") || strings.Contains(log[2].line(), desktopSuccess) {
				t.Fatal(log)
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
			if mode == "replaced" && got != "unrelated" || mode != "replaced" && got != desktopSection+"Renamed" {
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
