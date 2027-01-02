package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func sample(t *testing.T, path string, b []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func contents(t *testing.T, dir string) []string {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		if strings.HasPrefix(f.Name(), ".yinxia-tmp-") {
			t.Fatal("temporary file", dir)
		}
		names = append(names, f.Name())
	}
	return names
}
func only(t *testing.T, dir string) string {
	t.Helper()
	list := contents(t, dir)
	if len(list) != 1 {
		t.Fatal(list)
	}
	return filepath.Join(dir, list[0])
}
func scan(t *testing.T, paths ...string) *Batch {
	t.Helper()
	b, err := collect(t.Context(), paths, Protection{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func prepare(t *testing.T, b *Batch, k *Key, d Direction, short map[string]string) *Plan {
	t.Helper()
	p, err := b.prepare(t.Context(), k, d, short)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func run(t *testing.T, p *Plan, k *Key, opt Options, want Summary) []Result {
	t.Helper()
	var log []Result
	opt.Report = func(r Result) { log = append(log, r) }
	got, err := p.run(t.Context(), k, opt)
	if err != nil || got != want || len(log) != len(p.jobs) {
		t.Fatalf("got %+v, want %+v, err %v, log %+v", got, want, err, log)
	}
	return log
}
func auto(t *testing.T, k *Key, path string, count int, chunk int) {
	t.Helper()
	b := scan(t, path)
	d, mixed := b.choice()
	if mixed {
		t.Fatal("unexpected mix")
	}
	run(t, prepare(t, b, k, d, nil), k, Options{Chunk: chunk}, Summary{OK: count})
}
func TestFileRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name        string
		size, chunk int
	}{
		{"空文件", 0, 64}, {"整块", 1024, 64}, {"末块", 2053, 31}, {"大文件", 5<<20 + 777, defaultChunk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newKey()
			dir := t.TempDir()
			data := make([]byte, tc.size)
			for i := range data {
				data[i] = byte(i * 37)
			}
			original := sample(t, filepath.Join(dir, "报告 🧾.dat"), data)
			auto(t, k, original, 1, tc.chunk)
			enc := only(t, dir)
			if !strings.HasSuffix(enc, suffix) || !bytes.HasPrefix(read(t, enc), []byte(magic)) {
				t.Fatal(enc)
			}
			if k.decodeLines(enc) != filepath.Base(original) {
				t.Fatal("file token")
			}
			auto(t, k, enc, 1, 0)
			if only(t, dir) != original || !bytes.Equal(read(t, original), data) {
				t.Fatal("round trip")
			}
		})
	}
}

func TestTreeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "相册")
	sub := filepath.Join(root, "秋")
	child := sample(t, filepath.Join(sub, "山.jpg"), []byte("mountain"))
	file := sample(t, filepath.Join(root, "图片.png"), []byte("photo"))
	empty := filepath.Join(sub, "空 文件夹")
	if err := os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	b := scan(t, child, root, root, sub)
	if len(b.entries) != 5 || b.Plain != 2 || b.PlainDirs != 3 {
		t.Fatal(b)
	}
	run(t, prepare(t, b, k, Encrypt, nil), k, Options{}, Summary{OK: 5})
	enc := only(t, dir)
	if k.decodeLines(enc) != "相册" {
		t.Fatal("encoded folder")
	}
	if err := filepath.WalkDir(enc, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !looksEncoded(d.Name()) || d.IsDir() == strings.HasSuffix(path, suffix) {
			t.Fatal(path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	auto(t, k, enc, 5, 0)
	if only(t, dir) != root || len(contents(t, root)) != 2 || len(contents(t, sub)) != 2 || len(contents(t, empty)) != 0 || string(read(t, child)) != "mountain" || string(read(t, file)) != "photo" {
		t.Fatal("tree mismatch")
	}
}

func TestEmptyFolder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "空")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	k := newKey()
	auto(t, k, path, 1, 0)
	auto(t, k, only(t, dir), 1, 0)
	if only(t, dir) != path {
		t.Fatal("empty directory")
	}
}

func TestShortNamesPreflight(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, strings.Repeat("长", 55))
	a := sample(t, filepath.Join(root, strings.Repeat("a", 156)), []byte("a"))
	b := sample(t, filepath.Join(root, strings.Repeat("文", 53)), []byte("b"))
	c := sample(t, filepath.Join(root, "readme"), []byte("c"))
	batch := scan(t, root)
	if len(batch.longNames()) != 3 {
		t.Fatal("list")
	}
	for _, names := range []map[string]string{nil, {a: "a", b: "A", root: "r"}, {a: "README", b: "b", root: "r"}, {a: "../abc", b: "b", root: "r"}, {a: "a", b: strings.Repeat("b", 156), root: "r"}} {
		if _, err := batch.prepare(t.Context(), k, Encrypt, names); err == nil {
			t.Fatal("invalid set accepted", names)
		}
	}
	short := map[string]string{a: "a", b: "b", root: "r"}
	plan := prepare(t, batch, k, Encrypt, short)
	if only(t, dir) != root || len(contents(t, root)) != 3 || string(read(t, a))+string(read(t, b))+string(read(t, c)) != "abc" {
		t.Fatal("preflight changed files")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if s, err := plan.run(ctx, k, Options{}); !errors.Is(err, context.Canceled) || s.Skipped != 4 || only(t, dir) != root || len(contents(t, root)) != 3 {
		t.Fatal("cancel", s, err)
	}
	run(t, plan, k, Options{}, Summary{OK: 4})
	auto(t, k, only(t, dir), 4, 0)
	if filepath.Base(only(t, dir)) != "r" || !slices.Equal(contents(t, only(t, dir)), []string{"a", "b", "readme"}) {
		t.Fatal("short names")
	}
}

func TestRejectDamaged(t *testing.T) {
	for _, kind := range []string{"tag", "payload", "salt", "magic", "length", "chunk", "version", "truncated", "trailing", "wrong-key", "empty-tag", "swapped-blocks"} {
		t.Run(kind, func(t *testing.T) {
			k := newKey()
			dir := t.TempDir()
			data := bytes.Repeat([]byte("abc"), 100)
			if kind == "empty-tag" {
				data = nil
			}
			auto(t, k, sample(t, filepath.Join(dir, "data"), data), 1, 16)
			path := only(t, dir)
			b := read(t, path)
			start := headerSize + int(b[37])
			switch kind {
			case "tag", "empty-tag":
				b[len(b)-1] ^= 1
			case "payload":
				b[start] ^= 1
			case "salt":
				b[10] ^= 1
			case "magic":
				b[0] ^= 1
			case "length":
				b[36] ^= 1
			case "chunk":
				b[25] = 0xff
			case "version":
				b[8]++
			case "truncated":
				b = b[:len(b)-2]
			case "trailing":
				b = append(b, 5)
			case "wrong-key":
				k = newKey()
			case "swapped-blocks":
				first := bytes.Clone(b[start : start+32])
				copy(b[start:], b[start+32:start+64])
				copy(b[start+32:], first)
			}
			sample(t, path, b)
			batch := scan(t, path)
			d, _ := batch.choice()
			log := run(t, prepare(t, batch, k, d, nil), k, Options{}, Summary{Failed: 1})
			if log[0].Status != Failure || only(t, dir) != path || !bytes.Equal(read(t, path), b) {
				t.Fatal("lost input", log)
			}
			if kind == "tag" && (!strings.Contains(log[0].Detail, "核对密钥") || strings.Contains(log[0].Detail, "排查存储")) {
				t.Fatal(log[0].Detail)
			}
		})
	}
}

func TestCancellation(t *testing.T) {
	for _, d := range []Direction{Encrypt, Decrypt} {
		k := newKey()
		dir := t.TempDir()
		path := sample(t, filepath.Join(dir, "input"), bytes.Repeat([]byte("x"), 1024))
		if d == Decrypt {
			auto(t, k, path, 1, 16)
			path = only(t, dir)
		}
		before := read(t, path)
		ctx, cancel := context.WithCancel(t.Context())
		var status Status
		plan := prepare(t, scan(t, path), k, d, nil)
		s, err := plan.run(ctx, k, Options{Chunk: 16, Progress: func(n, total int64) {
			if n >= 48 {
				cancel()
			}
		}, Report: func(r Result) { status = r.Status }})
		cancel()
		if !errors.Is(err, context.Canceled) || s.Skipped != 1 || status != Skipped || only(t, dir) != path || !bytes.Equal(before, read(t, path)) {
			t.Fatal(s, err, status)
		}
	}
}

func TestRenamedMagicPrefixes(t *testing.T) {
	k := newKey()
	for n := 0; n <= len(magic); n++ {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			dir := t.TempDir()
			auto(t, k, sample(t, filepath.Join(dir, "原件.txt"), []byte("data")), 1, 0)
			path := filepath.Join(dir, "download.bin")
			if err := os.Rename(only(t, dir), path); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(path, int64(n)); err != nil {
				t.Fatal(err)
			}
			b := scan(t, path)
			d, mixed := b.choice()
			e := b.entries[0]
			if mixed || b.Cipher != 0 {
				t.Fatal(b)
			}
			p := prepare(t, b, k, d, nil)
			switch {
			case n < 6:
				if b.Plain != 1 || e.Action != Encrypt || e.problem != nil {
					t.Fatal(b, e)
				}
				run(t, p, k, Options{}, Summary{OK: 1})
				auto(t, k, only(t, dir), 1, 0)
			case n < len(magic):
				r := run(t, p, k, Options{}, Summary{Skipped: 1})[0]
				if b.Plain != 0 || e.Action != 0 || e.problem == nil || r.Published ||
					!strings.Contains(r.Detail, "截断") || !strings.Contains(r.Detail, "核实") {
					t.Fatal(b, e, r)
				}
			default:
				r := run(t, p, k, Options{}, Summary{Failed: 1})[0]
				if b.Plain != 0 || e.Action != Decrypt || !errors.Is(r.Err, io.ErrUnexpectedEOF) || r.Published {
					t.Fatal(b, e, r)
				}
			}
			if only(t, dir) != path || string(read(t, path)) != magic[:n] {
				t.Fatal("prefix lost or changed")
			}
		})
	}
}

func TestSmallPlaintextAndSuspectSibling(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "下载")
	suspect := sample(t, filepath.Join(root, "download.bin"), []byte("YINXIA\r"))
	plain := []string{"x", "abc123", "YINXIB", "YINXIA!", "YINXIA\rX", "YINXIA text"}
	for i, data := range plain {
		sample(t, filepath.Join(root, strconv.Itoa(i)), []byte(data))
	}
	b := scan(t, root)
	if b.Plain != len(plain) || b.Cipher != 0 {
		t.Fatal(b)
	}
	for _, d := range []Direction{Encrypt, Decrypt} {
		run(t, prepare(t, b, k, d, nil), k, Options{}, Summary{OK: len(plain), Skipped: 2})
		if only(t, dir) != root || len(contents(t, root)) != len(plain)+1 || string(read(t, suspect)) != "YINXIA\r" {
			t.Fatal("affected suspect file or parent")
		}
		b = scan(t, root)
	}
	for i, data := range plain {
		if string(read(t, filepath.Join(root, strconv.Itoa(i)))) != data {
			t.Fatal("changed small plaintext", i)
		}
	}
}

func TestMixedMagic(t *testing.T) {
	for _, d := range []Direction{Encrypt, Decrypt} {
		k := newKey()
		dir := t.TempDir()
		a := sample(t, filepath.Join(dir, "a.txt"), []byte("old"))
		auto(t, k, a, 1, 0)
		renamed := filepath.Join(dir, "download.bin")
		if err := os.Rename(only(t, dir), renamed); err != nil {
			t.Fatal(err)
		}
		data := read(t, renamed)
		b := sample(t, filepath.Join(dir, "report.yinxia"), []byte("new"))
		batch := scan(t, renamed, b)
		if _, mixed := batch.choice(); !mixed || batch.Plain != 1 || batch.Cipher != 1 {
			t.Fatal(batch)
		}
		run(t, prepare(t, batch, k, d, nil), k, Options{}, Summary{OK: 1, Skipped: 1})
		if len(contents(t, dir)) != 2 {
			t.Fatal("unexpected outputs")
		}
		if d == Decrypt {
			if string(read(t, a)) != "old" || string(read(t, b)) != "new" {
				t.Fatal("mixed decrypt")
			}
		} else {
			if !bytes.Equal(data, read(t, renamed)) {
				t.Fatal("mixed encrypt")
			}
			if _, err := os.Stat(b); !os.IsNotExist(err) {
				t.Fatal("plain not removed")
			}
		}
	}
}

func TestConflictDecision(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	a := sample(t, filepath.Join(dir, "a.txt"), []byte("secret"))
	auto(t, k, a, 1, 0)
	enc := only(t, dir)
	protected := read(t, enc)
	other := sample(t, filepath.Join(dir, "b"), []byte("other"))
	auto(t, k, other, 1, 0)
	var second string
	for _, name := range contents(t, dir) {
		if filepath.Join(dir, name) != enc {
			second = filepath.Join(dir, name)
		}
	}
	target := sample(t, filepath.Join(dir, "A.txt"), []byte("keep"))
	p := prepare(t, scan(t, enc, second), k, Decrypt, nil)
	if len(p.Conflicts) != 1 {
		t.Fatal(p.Conflicts)
	}
	if s, err := p.run(t.Context(), k, Options{}); err != conflictsPending || s != (Summary{}) || len(contents(t, dir)) != 3 {
		t.Fatal(s, err)
	}
	run(t, p, k, Options{SkipConflicts: true}, Summary{OK: 1, Skipped: 1})
	if string(read(t, target)) != "keep" || !bytes.Equal(read(t, enc), protected) || string(read(t, other)) != "other" {
		t.Fatal("conflict lost")
	}
}

func TestPlannedConflict(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	a := sample(t, filepath.Join(dir, "a.txt"), []byte("secret"))
	auto(t, k, a, 1, 0)
	enc := only(t, dir)
	copyPath := sample(t, filepath.Join(dir, "copy.bin"), read(t, enc))
	p := prepare(t, scan(t, enc, copyPath), k, Decrypt, nil)
	if len(p.Conflicts) != 2 {
		t.Fatal(p.Conflicts)
	}
	run(t, p, k, Options{SkipConflicts: true}, Summary{Skipped: 2})
	if len(contents(t, dir)) != 2 {
		t.Fatal("duplicate restored")
	}
}

func TestLateCollisionAndChangedSource(t *testing.T) {
	for _, mode := range []string{"late", "replaced", "changed", "tampered-stage"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			k := newKey()
			a := sample(t, filepath.Join(dir, "a"), []byte("0123456789"))
			p := prepare(t, scan(t, a), k, Encrypt, nil)
			dest := p.jobs[0].target
			if mode == "replaced" {
				if err := os.Rename(a, a+".saved"); err != nil {
					t.Fatal(err)
				}
				sample(t, a, []byte("replacement"))
			}
			opt := Options{Chunk: 5, Progress: func(n, total int64) {
				if n != total {
					return
				}
				switch mode {
				case "late":
					sample(t, dest, []byte("keep"))
				case "changed":
					if runtime.GOOS == "windows" {
						if os.WriteFile(a, []byte("attempt"), 0600) == nil {
							t.Fatal("source not locked")
						}
					} else {
						sample(t, a, []byte("source changed"))
					}
				case "tampered-stage":
					paths, err := filepath.Glob(filepath.Join(dir, ".yinxia-tmp-*"))
					if err != nil || len(paths) != 1 {
						t.Fatal(paths, err)
					}
					if runtime.GOOS == "windows" {
						if os.WriteFile(paths[0], []byte("attempt"), 0600) == nil {
							t.Fatal("stage not locked")
						}
					} else {
						sample(t, paths[0], []byte("damaged"))
					}
				}
			}}
			if runtime.GOOS == "windows" && (mode == "changed" || mode == "tampered-stage") {
				run(t, p, k, opt, Summary{OK: 1})
				auto(t, k, only(t, dir), 1, 0)
				if string(read(t, a)) != "0123456789" {
					t.Fatal("locked data changed")
				}
				return
			}
			run(t, p, k, opt, Summary{Failed: 1})
			got := string(read(t, a))
			if mode == "late" && string(read(t, dest)) != "keep" {
				t.Fatal("overwritten")
			}
			if mode == "changed" && got != "source changed" || mode == "replaced" && got != "replacement" || (mode == "late" || mode == "tampered-stage") && got != "0123456789" {
				t.Fatal(got)
			}
			contents(t, dir)
		})
	}
}

func TestChildFailureBlocksAncestors(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "tree")
	sub := filepath.Join(root, "sub")
	a := sample(t, filepath.Join(sub, "a"), []byte("payload"))
	auto(t, k, a, 1, 0)
	enc := only(t, sub)
	b := read(t, enc)
	b[len(b)-1] ^= 1
	sample(t, enc, b)
	log := run(t, prepare(t, scan(t, root), k, Decrypt, nil), k, Options{}, Summary{Failed: 1, Skipped: 2})
	if !strings.Contains(log[1].Detail, "内部") || !strings.Contains(log[2].Detail, "内部") || only(t, dir) != root || only(t, root) != sub || only(t, sub) != enc {
		t.Fatal(log)
	}
}

func TestRefusedEntries(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	exe := sample(t, filepath.Join(dir, "YinXia.exe"), []byte("fake"))
	path := sample(t, keyPath(dir), []byte("blob"))
	target := sample(t, filepath.Join(dir, "other"), []byte("keep"))
	link := filepath.Join(dir, "symbolic")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	batch, err := collect(t.Context(), []string{exe, filepath.Dir(path), link}, Protection{exe, filepath.Dir(path)})
	if err != nil {
		t.Fatal(err)
	}
	run(t, prepare(t, batch, k, Encrypt, nil), k, Options{}, Summary{Failed: 3})
	if string(read(t, exe)) != "fake" || string(read(t, path)) != "blob" || string(read(t, target)) != "keep" {
		t.Fatal("protected file modified")
	}
}

func TestReadOnlyFailure(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	a := sample(t, filepath.Join(dir, "a"), []byte("keep"))
	if err := os.Chmod(a, 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(a, 0600)
	log := run(t, prepare(t, scan(t, a), k, Encrypt, nil), k, Options{}, Summary{Failed: 1})
	if string(read(t, a)) != "keep" || !strings.Contains(log[0].Detail, "只读") {
		t.Fatal(log)
	}
	r := log[0]
	if runtime.GOOS != "windows" && (!r.Published || r.Verification != Verified || r.Withdrawal != NoWithdrawal || !strings.Contains(r.line(), "结果已保留") || !strings.Contains(r.line(), r.Target) || r.Target == "") {
		t.Fatal(r)
	}
	contents(t, dir)
}

func TestHeaderBounds(t *testing.T) {
	k := newKey()
	token, err := k.encodeName("a", false)
	if err != nil {
		t.Fatal(err)
	}
	h, err := makeHeader(maxSize, defaultChunk, token)
	if err != nil || h.diskSize() != maxSize+10240*16+int64(headerSize+len(token)) {
		t.Fatal(err, h.diskSize())
	}
	if _, err = makeHeader(maxSize+1, defaultChunk, token); err == nil {
		t.Fatal("over maximum")
	}
}

func TestDirectoryConflictKeepsContents(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "tree")
	k := newKey()
	sample(t, filepath.Join(root, "child"), []byte("keep"))
	auto(t, k, root, 2, 0)
	enc := only(t, dir)
	child := only(t, enc)
	old := read(t, child)
	existing := sample(t, filepath.Join(root, "other"), []byte("existing"))
	plan := prepare(t, scan(t, enc), k, Decrypt, nil)
	if list := plan.conflictPrompt().list; !strings.Contains(list, "已有文件夹") ||
		!strings.Contains(list, enc) || !strings.Contains(list, root) || strings.Contains(list, "同批重名") {
		t.Fatal(list)
	}
	run(t, plan, k, Options{SkipConflicts: true}, Summary{Skipped: 2})
	if !bytes.Equal(old, read(t, child)) || string(read(t, existing)) != "existing" {
		t.Fatal("directory skip")
	}
}

func TestSkippedDirectoryReadError(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	folder, err := k.encodeName("tree", true)
	if err != nil {
		t.Fatal(err)
	}
	enc := filepath.Join(dir, folder)
	child := sample(t, filepath.Join(enc, "download.bin"), []byte(magic))
	existing := sample(t, filepath.Join(dir, "tree", "other"), []byte("existing"))
	for _, kind := range []string{"truncated", "storage"} {
		t.Run(kind, func(t *testing.T) {
			b := scan(t, enc)
			e := b.entries[0]
			if e.Path != child || !errors.Is(e.problem, io.ErrUnexpectedEOF) {
				t.Fatal(e)
			}
			cause := io.ErrUnexpectedEOF
			var fault *os.PathError
			if kind == "storage" {
				// Substitute a read failure at the same offset before preflight.
				cause = errors.New("synthetic disk error")
				fault = &os.PathError{Op: "read", Path: child, Err: cause}
				_, e.problem = readHeader(failingReadSeeker{bytes.NewReader([]byte(magic)), fault})
			}
			p := prepare(t, b, k, Decrypt, nil)
			log := run(t, p, k, Options{SkipConflicts: true}, Summary{Skipped: 2})
			r := log[0]
			if r.Path != child || r.Status != Skipped || r.Published || !strings.Contains(r.line(), "所在文件夹重名") ||
				!strings.Contains(r.line(), e.problem.Error()) || !errors.Is(r.Err, cause) {
				t.Fatalf("child line %q, error %v", r.line(), r.Err)
			}
			var pathErr *os.PathError
			if fault != nil && (!errors.As(r.Err, &pathErr) || pathErr != fault) {
				t.Fatal("lost original path error", r.Err)
			}
			if log[1].Path != enc || log[1].Err != nil || only(t, enc) != child || string(read(t, child)) != magic ||
				only(t, filepath.Dir(existing)) != existing || string(read(t, existing)) != "existing" {
				t.Fatal(log)
			}
		})
	}
}

func TestRepairPartialTree(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "tree")
	k := newKey()
	sub := filepath.Join(root, "sub")
	sample(t, filepath.Join(sub, "damaged"), []byte("original"))
	sample(t, filepath.Join(root, "sibling"), []byte("ok"))
	auto(t, k, root, 4, 0)
	encryptedRoot := only(t, dir)
	var encryptedSub string
	for _, name := range contents(t, encryptedRoot) {
		if !strings.HasSuffix(name, suffix) {
			encryptedSub = filepath.Join(encryptedRoot, name)
		}
	}
	broken := only(t, encryptedSub)
	original := read(t, broken)
	sample(t, broken, original[:len(original)-1])
	run(t, prepare(t, scan(t, encryptedRoot), k, Decrypt, nil), k, Options{}, Summary{OK: 1, Failed: 1, Skipped: 2})
	if only(t, dir) != encryptedRoot || only(t, encryptedSub) != broken || string(read(t, filepath.Join(encryptedRoot, "sibling"))) != "ok" {
		t.Fatal("failed subtree moved")
	}
	sample(t, broken, original)
	b := scan(t, encryptedRoot)
	if _, mixed := b.choice(); !mixed {
		t.Fatal("partial conversion must prompt")
	}
	run(t, prepare(t, b, k, Decrypt, nil), k, Options{}, Summary{OK: 3, Skipped: 1})
	if string(read(t, filepath.Join(sub, "damaged"))) != "original" || string(read(t, filepath.Join(root, "sibling"))) != "ok" {
		t.Fatal("retry")
	}
}

func TestChangedKeyStopsPlan(t *testing.T) {
	dir := t.TempDir()
	file := sample(t, filepath.Join(dir, "original"), []byte("data"))
	k := newKey()
	p := prepare(t, scan(t, file), k, Encrypt, nil)
	k.wipe()
	if _, err := p.run(t.Context(), k, Options{}); err == nil || only(t, dir) != file {
		t.Fatal("used cleared key")
	}
}
func TestLongNameBoundariesOnDisk(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, strings.Repeat("a", maxDirName))
	path := sample(t, filepath.Join(root, strings.Repeat("b", maxFileName)), []byte("test"))
	auto(t, k, root, 2, 0)
	enc := only(t, dir)
	if len(filepath.Base(enc)) != 255 || len(filepath.Base(only(t, enc))) != 254 {
		t.Fatal("wrong expansion")
	}
	auto(t, k, enc, 2, 0)
	if only(t, root) != path || string(read(t, path)) != "test" {
		t.Fatal("boundary names")
	}
}

type cancelOnRead struct {
	*bytes.Reader
	cancel context.CancelFunc
}

func (r cancelOnRead) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.cancel()
	return n, err
}

func TestPublishedVerification(t *testing.T) {
	b := bytes.Repeat([]byte("data"), defaultChunk)
	digest := sha256.Sum256(b)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := checkPublished(ctx, cancelOnRead{bytes.NewReader(b), cancel}, int64(len(b)), digest[:])
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, size := range []int64{int64(len(b) - 1), int64(len(b) + 1)} {
		if checkPublished(t.Context(), bytes.NewReader(b), size, digest[:]) == nil {
			t.Fatal("length accepted")
		}
	}
	b[0] ^= 1
	if checkPublished(t.Context(), bytes.NewReader(b), int64(len(b)), digest[:]) == nil {
		t.Fatal("changed content accepted")
	}
}
