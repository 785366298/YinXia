package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSelectionIdentity(t *testing.T) {
	dir := t.TempDir()
	path := sample(t, filepath.Join(dir, "Original.txt"), []byte("a"))
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	index := selectionIndex{}
	// Model the actual long name returned by Windows for each input spelling.
	for i, alias := range []string{"ORIGINAL.TXT", "Original.txt", "orIginal.Txt", "ORIGIN~1.TXT"} {
		e := &Entry{Path: filepath.Join(dir, alias), info: info}
		if (index.match(e, "Original.txt", parent) != nil) != (i > 0) {
			t.Fatal(alias)
		}
	}
	if len(index.all["Original.txt"]) != 1 {
		t.Fatal(index)
	}
	viaParent := &Entry{Path: path, info: info, parent: &Entry{Path: dir, info: parent}}
	if prior := index.match(viaParent, "Original.txt", parent); prior == nil || prior.parent != nil {
		t.Fatal("missed an earlier root through an alias")
	}
	other := sample(t, filepath.Join(dir, "different"), []byte("b"))
	st, err := os.Lstat(other)
	if err != nil {
		t.Fatal(err)
	}
	if index.match(&Entry{Path: path, info: st}, "Original.txt", parent) != nil {
		t.Fatal("merged different identities")
	}
}

func TestDistinctDirectoryEntries(t *testing.T) {
	dir := t.TempDir()
	a := sample(t, filepath.Join(dir, "same"), []byte("a"))
	b := filepath.Join(dir, "link")
	c := filepath.Join(dir, "sub", "same")
	if err := os.Mkdir(filepath.Dir(c), 0700); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{b, c} {
		if err := os.Link(a, link); err != nil {
			t.Fatal(err)
		}
	}
	batch := scan(t, a, b, c, a, c)
	if batch.Plain != 3 || len(batch.entries) != 3 {
		t.Fatal(batch)
	}
}

func TestCaseSensitiveEntries(t *testing.T) {
	dir := t.TempDir()
	a := sample(t, filepath.Join(dir, "File"), []byte("a"))
	b := filepath.Join(dir, "file")
	if _, err := os.Stat(b); err == nil {
		if batch := scan(t, a, b); batch.Plain != 1 || len(batch.entries) != 1 {
			t.Fatal(batch)
		}
		return
	}
	sample(t, b, []byte("b"))
	if batch := scan(t, a, b); batch.Plain != 2 || len(batch.entries) != 2 {
		t.Fatal(batch)
	}
}
