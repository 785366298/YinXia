package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
	index := recoveryIndex{}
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
		index.add(p, j, tc.name)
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
