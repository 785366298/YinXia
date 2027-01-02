package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
)

func TestDecryptConflictPrompt(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	encryptAs := func(name, alias string) string {
		t.Helper()
		path := sample(t, filepath.Join(dir, name), []byte(alias))
		result := run(t, prepare(t, scan(t, path), k, Encrypt, nil), k, Options{}, Summary{OK: 1})[0]
		moved := filepath.Join(dir, alias)
		if err := os.Rename(result.Target, moved); err != nil {
			t.Fatal(err)
		}
		return moved
	}
	a := encryptAs("报告.txt", "甲.bin")
	b := encryptAs("报告.txt", "乙.bin")
	c := encryptAs("笔记.txt", "丙.bin")
	report := filepath.Join(dir, "报告.txt")
	note := sample(t, filepath.Join(dir, "笔记.txt"), []byte("existing"))
	before := [][]byte{read(t, a), read(t, b), read(t, c)}

	p := prepare(t, scan(t, a, b), k, Decrypt, nil)
	prompt := p.conflictPrompt()
	if len(p.Conflicts) != 2 || !slices.Contains(p.Conflicts, a) || !slices.Contains(p.Conflicts, b) ||
		!strings.Contains(prompt.heading, "1 组") || !strings.Contains(prompt.list, "恢复目标") ||
		strings.Count(prompt.list, "来源　") != 2 ||
		!strings.Contains(prompt.list, "第 1 组") || !strings.Contains(prompt.list, "同批重名") ||
		strings.Contains(prompt.list, "已有文件") || strings.Count(prompt.list, report) != 1 ||
		strings.Count(prompt.list, a) != 1 || strings.Count(prompt.list, b) != 1 {
		t.Errorf("expected one target and two sources, got %+v", prompt)
	}
	if s, err := p.run(t.Context(), k, Options{}); !errors.Is(err, conflictsPending) || s != (Summary{}) {
		t.Fatal(s, err)
	}

	// Interleave two groups. A destination may be both occupied and requested twice.
	sample(t, report, []byte("keep"))
	p = prepare(t, scan(t, a, c, b), k, Decrypt, nil)
	prompt = p.conflictPrompt()
	first, second, ok := strings.Cut(prompt.list, "第 2 组")
	if !ok || !strings.Contains(prompt.heading, "2 组") || !strings.Contains(first, "已有文件") ||
		!strings.Contains(first, "同批重名") || strings.Count(first, report) != 1 ||
		!strings.Contains(first, a) || !strings.Contains(first, b) || strings.Contains(first, c) ||
		!strings.Contains(second, "已有文件") || strings.Contains(second, "同批重名") ||
		!strings.Contains(second, note) || !strings.Contains(second, c) {
		t.Errorf("wrong group or reason in %+v", prompt)
	}
	run(t, p, k, Options{SkipConflicts: true}, Summary{Skipped: 3})
	for i, path := range []string{a, b, c} {
		if !bytes.Equal(read(t, path), before[i]) {
			t.Fatal("changed ciphertext", path)
		}
	}
	if len(contents(t, dir)) != 5 || string(read(t, report)) != "keep" || string(read(t, note)) != "existing" {
		t.Fatal("changed occupied target")
	}
}

func TestFoldNameMatchesEqualFold(t *testing.T) {
	// Check every nontrivial transition in the toolchain's Unicode tables.
	for r := rune(0); r <= unicode.MaxRune; r++ {
		next := unicode.SimpleFold(r)
		if next == r {
			continue
		}
		key := foldName(string(r))
		if key != foldName(string(next)) || !strings.EqualFold(string(r), key) {
			t.Fatalf("inconsistent fold for %U and %U", r, next)
		}
	}
	for _, pair := range [][2]string{
		{"Straße", "STRAẞE"}, {"Été", "ÉTÉ"}, {"Σ", "ς"}, {"σ", "ς"}, {"K", "K"},
		{"Straße", "STRASSE"}, {"é", "e\u0301"}, {"I", "ı"}, {"a", "b"},
	} {
		a, b := pair[0], pair[1]
		if (foldName(a) == foldName(b)) != strings.EqualFold(a, b) {
			t.Errorf("unexpected equivalence for %q and %q", a, b)
		}
	}
}

func TestUnicodeShortNames(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	a := sample(t, filepath.Join(dir, strings.Repeat("a", maxFileName+1)), []byte("A"))
	b := sample(t, filepath.Join(dir, strings.Repeat("b", maxFileName+1)), []byte("B"))
	batch := scan(t, a, b)
	for _, pair := range [][2]string{{"Straße", "STRAẞE"}, {"Été", "ÉTÉ"}} {
		t.Run(pair[0], func(t *testing.T) {
			short := map[string]string{a: pair[0], b: pair[1]}
			if _, err := batch.prepare(t.Context(), k, Encrypt, short); err == nil || !strings.Contains(err.Error(), "冲突") {
				t.Fatal("expected short name conflict", short, err)
			}
		})
	}
	if len(contents(t, dir)) != 2 || string(read(t, a)) != "A" || string(read(t, b)) != "B" {
		t.Fatal("preflight changed sources")
	}
	existing := sample(t, filepath.Join(dir, "Straße"), []byte("keep"))
	if _, err := scan(t, a).prepare(t.Context(), k, Encrypt, map[string]string{a: "STRAẞE"}); err == nil || !strings.Contains(err.Error(), "冲突") {
		t.Error("short name conflicts with existing name", err)
	}
	other := t.TempDir()
	c := sample(t, filepath.Join(other, filepath.Base(a)), []byte("C"))
	short := map[string]string{a: "报告.txt", b: "笔记.txt", c: "报告.txt"}
	p := prepare(t, scan(t, a, b, c), k, Encrypt, short)
	files := run(t, p, k, Options{}, Summary{OK: 3})
	p = prepare(t, scan(t, files[0].Target, files[1].Target, files[2].Target), k, Decrypt, nil)
	run(t, p, k, Options{}, Summary{OK: 3})
	if string(read(t, filepath.Join(dir, "报告.txt"))) != "A" || string(read(t, filepath.Join(dir, "笔记.txt"))) != "B" ||
		string(read(t, filepath.Join(other, "报告.txt"))) != "C" || string(read(t, existing)) != "keep" {
		t.Fatal("wrong files restored")
	}
}

func TestUnicodeRecoveryNames(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	first := sample(t, filepath.Join(dir, "Straße"), []byte("first"))
	auto(t, k, first, 1, 0)
	a := only(t, dir)
	second := sample(t, filepath.Join(dir, "STRAẞE"), []byte("second"))
	mixed := prepare(t, scan(t, a, second), k, Encrypt, nil)
	if mixed.recoveryGroups != 1 || len(mixed.Conflicts) != 2 {
		t.Error("missed recovery name conflict", mixed.Conflicts)
	}
	occupied := prepare(t, scan(t, a), k, Decrypt, nil)
	if len(occupied.Conflicts) != 1 || !strings.Contains(occupied.conflictPrompt().list, "已有文件") {
		t.Error("missed existing target", occupied.Conflicts)
	}
	b := run(t, prepare(t, scan(t, second), k, Encrypt, nil), k, Options{}, Summary{OK: 1})[0].Target
	planned := prepare(t, scan(t, a, b), k, Decrypt, nil)
	prompt := planned.conflictPrompt()
	if len(planned.Conflicts) != 2 || !strings.Contains(prompt.heading, "1 组") || !strings.Contains(prompt.list, "同批重名") ||
		!strings.Contains(prompt.list, a) || !strings.Contains(prompt.list, b) || !strings.Contains(prompt.list, "STRAẞE") {
		t.Fatal("missed planned target conflict", prompt)
	}
	run(t, planned, k, Options{SkipConflicts: true}, Summary{Skipped: 2})
}

func TestCaseDistinctParents(t *testing.T) {
	for _, tc := range []struct {
		label   string
		names   [2]string
		shorten bool
	}{
		{"original", [2]string{"Memo", "memo"}, false},
		{"shortened", [2]string{"Note", "note"}, true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			k := newKey()
			root := t.TempDir()
			var sources, restored []string
			short := map[string]string{}
			for i, dir := range []string{"Top", "top"} {
				parent := filepath.Join(root, dir)
				if _, err := os.Stat(parent); err == nil {
					t.Skip("volume does not support distinct case variants")
				}
				name := tc.names[i]
				path := filepath.Join(parent, name)
				if tc.shorten {
					path = filepath.Join(parent, strings.Repeat("x", 156))
					short[path] = name
				}
				sources = append(sources, sample(t, path, []byte(dir)))
				restored = append(restored, filepath.Join(parent, name))
			}
			p := prepare(t, scan(t, sources...), k, Encrypt, short)
			results := run(t, p, k, Options{}, Summary{OK: 2})
			p = prepare(t, scan(t, results[0].Target, results[1].Target), k, Decrypt, nil)
			if len(p.Conflicts) != 0 {
				t.Fatal(p.Conflicts)
			}
			run(t, p, k, Options{}, Summary{OK: 2})
			for _, path := range restored {
				parent := filepath.Dir(path)
				if only(t, parent) != path || string(read(t, path)) != filepath.Base(parent) {
					t.Fatal(path)
				}
			}
		})
	}
}

func TestMixedRecoveryConflicts(t *testing.T) {
	for _, name := range []string{"memo", "Memo"} {
		t.Run(name, func(t *testing.T) {
			k := newKey()
			dir := t.TempDir()
			auto(t, k, sample(t, filepath.Join(dir, "Memo"), []byte("old")), 1, 0)
			cipher := only(t, dir)
			raw := read(t, cipher)
			plain := sample(t, filepath.Join(dir, name), []byte("new"))
			other := sample(t, filepath.Join(dir, "other"), []byte("other"))
			paths := []string{cipher, plain, other}
			if name == "Memo" {
				// The decision must not depend on which direction was scanned first.
				paths[0], paths[1] = paths[1], paths[0]
			}
			b := scan(t, paths[:2]...)
			if _, mixed := b.choice(); !mixed {
				t.Fatal("expected direction prompt")
			}
			p := prepare(t, b, k, Encrypt, nil)
			prompt := p.conflictPrompt()
			if len(p.Conflicts) != 2 || p.recoveryGroups != 1 || !strings.Contains(prompt.list, "第 1 组") ||
				!strings.Contains(prompt.list, "【已有密文】"+cipher) || !strings.Contains(prompt.list, plain) ||
				!strings.Contains(prompt.heading, "相同") || !strings.Contains(prompt.advice, "分开处理") {
				t.Fatal(p.Conflicts, prompt)
			}
			if s, err := p.run(t.Context(), k, Options{}); !errors.Is(err, conflictsPending) || s != (Summary{}) {
				t.Fatal(s, err)
			}
			if len(contents(t, dir)) != 3 || !bytes.Equal(read(t, cipher), raw) ||
				string(read(t, plain)) != "new" || string(read(t, other)) != "other" {
				t.Fatal("preflight touched sources")
			}
			p = prepare(t, scan(t, paths...), k, Encrypt, nil)
			log := run(t, p, k, Options{SkipConflicts: true}, Summary{OK: 1, Skipped: 2})
			for _, r := range log {
				if r.Path == other {
					if r.Status != Success || k.decodeLines(r.Target) != "other" {
						t.Fatal(r)
					}
				} else if r.Status != Skipped || r.Published || !strings.Contains(r.Detail, "第 1 组") ||
					r.Path == cipher && !strings.Contains(r.Detail, "方向不同") {
					t.Fatal(r)
				}
			}
			if !bytes.Equal(read(t, cipher), raw) || string(read(t, plain)) != "new" {
				t.Fatal("conflict group changed")
			}
		})
	}
}

func TestMixedRecoveryScope(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	auto(t, k, sample(t, filepath.Join(dir, "Memo"), []byte("old")), 1, 0)
	cipher := filepath.Join(dir, "moved.bin")
	if err := os.Rename(only(t, dir), cipher); err != nil {
		t.Fatal(err)
	}
	raw := read(t, cipher)
	copyPath := sample(t, filepath.Join(dir, "copy.bin"), raw)
	long := sample(t, filepath.Join(dir, strings.Repeat("a", 156)), []byte("new"))
	short := map[string]string{long: "Memo"}
	other := sample(t, filepath.Join(t.TempDir(), "memo"), []byte("other"))
	// Two existing copies alone should not block an unrelated encryption.
	p := prepare(t, scan(t, cipher, copyPath, other), k, Encrypt, nil)
	if len(p.Conflicts) != 0 {
		t.Fatal(p.Conflicts)
	}
	if p = prepare(t, scan(t, long), k, Encrypt, short); len(p.Conflicts) != 0 {
		t.Fatal("unselected ciphertext", p.Conflicts)
	}
	b := scan(t, cipher, long, copyPath)
	p = prepare(t, b, k, Encrypt, short)
	if p.recoveryGroups != 1 || len(p.Conflicts) != 3 {
		t.Fatal(p.Conflicts)
	}
	otherKey := newKey()
	log := run(t, prepare(t, b, otherKey, Encrypt, short), otherKey, Options{}, Summary{OK: 1, Skipped: 2})
	for _, r := range log {
		if r.Path != long && (r.Status != Skipped || !strings.Contains(r.Detail, "方向不同") || !bytes.Equal(read(t, r.Path), raw)) {
			t.Fatal(r)
		}
	}
}

func TestMixedRecoveryDirectories(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "Memo")
	sample(t, filepath.Join(root, "child"), []byte("old"))
	auto(t, k, root, 2, 0)
	cipher := only(t, dir)
	child := only(t, cipher)
	raw := read(t, child)
	plain := filepath.Join(dir, "memo")
	source := sample(t, filepath.Join(plain, "child"), []byte("new"))
	p := prepare(t, scan(t, plain, cipher), k, Encrypt, nil)
	if p.recoveryGroups != 1 || len(p.Conflicts) != 2 ||
		!slices.Contains(p.Conflicts, plain) || !slices.Contains(p.Conflicts, cipher) {
		t.Fatal(p.Conflicts)
	}
	run(t, p, k, Options{SkipConflicts: true}, Summary{Skipped: 4})
	if string(read(t, source)) != "new" || !bytes.Equal(read(t, child), raw) {
		t.Fatal("changed a child of a conflicting directory")
	}
}

func TestSkippedFolderChildDetails(t *testing.T) {
	k := newKey()
	root := filepath.Join(t.TempDir(), "outer")
	exe := sample(t, filepath.Join(root, "Memo", "YinXia.exe"), []byte("protected"))
	if _, err := os.Stat(filepath.Join(root, "memo")); err == nil {
		t.Skip("volume does not support distinct case variants")
	}
	stage := sample(t, filepath.Join(root, "memo", ".yinxia-tmp-oldfile"), []byte("unknown"))
	b, err := collect(t.Context(), []string{root}, Protection{Exe: exe})
	if err != nil {
		t.Fatal(err)
	}
	p := prepare(t, b, k, Encrypt, nil)
	if len(p.Conflicts) != 2 {
		t.Fatal(p.Conflicts)
	}
	log := run(t, p, k, Options{SkipConflicts: true}, Summary{Skipped: 5})
	want := map[string]string{exe: "拒绝处理", stage: "来源不明请另行核实"}
	for _, r := range log {
		if reason, ok := want[r.Path]; ok {
			if r.Status != Skipped || r.Published || !strings.Contains(r.line(), "所在文件夹重名") ||
				!strings.Contains(r.line(), reason) {
				t.Error(r.line())
			}
			delete(want, r.Path)
		}
	}
	if len(want) != 0 || string(read(t, exe)) != "protected" || string(read(t, stage)) != "unknown" {
		t.Fatal("missing report or changed child", want)
	}
}

func TestRecoveryCaseConflicts(t *testing.T) {
	for _, kind := range []string{"files", "directories", "file-and-directory"} {
		t.Run(kind, func(t *testing.T) {
			k := newKey()
			dir := t.TempDir()
			a, b := filepath.Join(dir, "Memo"), filepath.Join(dir, "memo")
			first, second := a, b
			if kind == "directories" {
				first = filepath.Join(a, "child")
			}
			sample(t, first, []byte("one"))
			if _, err := os.Stat(b); err == nil {
				t.Skip("volume does not support distinct case variants")
			}
			if kind != "files" {
				second = filepath.Join(b, "child")
			}
			sample(t, second, []byte("two"))
			other := sample(t, filepath.Join(dir, "notes"), []byte("keep"))
			plan := prepare(t, scan(t, a, b, other), k, Encrypt, nil)
			if len(plan.Conflicts) != 2 || !slices.Contains(plan.Conflicts, a) || !slices.Contains(plan.Conflicts, b) {
				t.Fatalf("expected just the two original paths, got %v", plan.Conflicts)
			}
			prompt := plan.conflictPrompt()
			if prompt.list != "第 1 组\r\n"+a+"\r\n"+b || !strings.Contains(prompt.heading, "大小写") || !strings.Contains(prompt.advice, "分开处理") {
				t.Fatal(prompt)
			}
			if s, err := plan.run(t.Context(), k, Options{}); !errors.Is(err, conflictsPending) || s != (Summary{}) {
				t.Fatal(s, err)
			}
			if !slices.Equal(contents(t, dir), []string{"Memo", "memo", "notes"}) || string(read(t, other)) != "keep" ||
				string(read(t, first)) != "one" || string(read(t, second)) != "two" {
				t.Fatal("preflight changed a source")
			}
			results := run(t, plan, k, Options{SkipConflicts: true}, Summary{OK: 1, Skipped: len(plan.jobs) - 1})
			for _, r := range results {
				if r.Path == other {
					auto(t, k, r.Target, 1, 0)
				} else if r.Status != Skipped || r.Published || (r.Path == a || r.Path == b) && !strings.Contains(r.Detail, "分开处理") {
					t.Fatal(r)
				}
			}
			if string(read(t, first)) != "one" || string(read(t, second)) != "two" || string(read(t, other)) != "keep" {
				t.Fatal("wrong items converted")
			}
		})
	}
}

func TestRecoveryGroupsInTree(t *testing.T) {
	k := newKey()
	root := filepath.Join(t.TempDir(), "tree")
	names := []string{"MEMO", "Memo", "Note", "memo", "note", "unrelated"}
	for _, name := range names {
		path := filepath.Join(root, name)
		if _, err := os.Stat(path); err == nil {
			t.Skip("volume does not support distinct case variants")
		}
		sample(t, path, []byte(name))
	}
	p := prepare(t, scan(t, root), k, Encrypt, nil)
	want := []string{"第 1 组", "MEMO", "Memo", "memo", "第 2 组", "Note", "note"}
	for i, line := range want {
		if !strings.HasPrefix(line, "第") {
			want[i] = filepath.Join(root, line)
		}
	}
	if prompt := p.conflictPrompt(); len(p.Conflicts) != 5 || prompt.list != strings.Join(want, "\r\n") {
		t.Fatal(p.Conflicts, prompt)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if s, err := p.run(ctx, k, Options{SkipConflicts: true}); !errors.Is(err, context.Canceled) || s != (Summary{Skipped: 7}) {
		t.Fatal(s, err)
	}
	if !slices.Equal(contents(t, root), names) {
		t.Fatal("directory changed on cancel")
	}
	for _, name := range names {
		if string(read(t, filepath.Join(root, name))) != name {
			t.Fatal(name)
		}
	}
	run(t, p, k, Options{SkipConflicts: true}, Summary{OK: 1, Skipped: 6})
}

// Simulate different parent path spellings in individually selected roots.
// This also exercises grouping on volumes that cannot store two case variants.
func TestRecoveryParentIdentity(t *testing.T) {
	dir := t.TempDir()
	parent, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := new(Plan)
	index := nameIndex{}
	for _, tc := range []struct {
		dir, name string
		info      os.FileInfo
		want      int
	}{
		{"Long Folder", "Été", parent, 0},
		{"LONGFO~1", "été", parent, 1},
		{"LONG FOLDER", "ÉTÉ", other, 0},
	} {
		j := &job{Entry: &Entry{Path: filepath.Join(dir, tc.dir, tc.name), parentInfo: tc.info}}
		if first := index.reserve(j, tc.name); first != nil {
			p.groupRecovery(first, j)
		}
		if j.recoveryGroup != tc.want {
			t.Fatal(j.Path, j.recoveryGroup)
		}
	}
}

func TestSeparateCaseVariantsRoundTrip(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	var encrypted []string
	for _, name := range []string{"Memo", "memo"} {
		plain := sample(t, filepath.Join(dir, name), []byte(name))
		log := run(t, prepare(t, scan(t, plain), k, Encrypt, nil), k, Options{}, Summary{OK: 1})
		encrypted = append(encrypted, log[0].Target)
	}
	// Same destination still requires the conservative decryption decision.
	plan := prepare(t, scan(t, encrypted...), k, Decrypt, nil)
	if prompt := plan.conflictPrompt(); len(plan.Conflicts) != 2 || !strings.Contains(prompt.advice, "不会被覆盖") {
		t.Fatal(plan.Conflicts, prompt)
	}
	run(t, plan, k, Options{SkipConflicts: true}, Summary{Skipped: 2})
	for i, path := range encrypted {
		dest := filepath.Join(t.TempDir(), filepath.Base(path))
		if err := os.Rename(path, dest); err != nil {
			t.Fatal(err)
		}
		encrypted[i] = dest
	}
	run(t, prepare(t, scan(t, encrypted...), k, Decrypt, nil), k, Options{}, Summary{OK: 2})
	var originals []string
	for _, path := range encrypted {
		originals = append(originals, only(t, filepath.Dir(path)))
	}
	for i, name := range []string{"Memo", "memo"} {
		if filepath.Base(originals[i]) != name || string(read(t, originals[i])) != name {
			t.Fatal(originals)
		}
	}
	// Different destination directories must not conflict during encryption.
	run(t, prepare(t, scan(t, originals...), k, Encrypt, nil), k, Options{}, Summary{OK: 2})
}

func TestSeparateCaseDirectoriesRoundTrip(t *testing.T) {
	k := newKey()
	var roots []string
	for _, name := range []string{"Memo", "memo"} {
		root := filepath.Join(t.TempDir(), name)
		sample(t, filepath.Join(root, "child"), []byte(name))
		roots = append(roots, root)
	}
	run(t, prepare(t, scan(t, roots...), k, Encrypt, nil), k, Options{}, Summary{OK: 4})
	for _, root := range roots {
		auto(t, k, only(t, filepath.Dir(root)), 2, 0)
		if string(read(t, filepath.Join(root, "child"))) != filepath.Base(root) {
			t.Fatal(root)
		}
	}
}
