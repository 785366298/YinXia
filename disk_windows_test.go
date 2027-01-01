//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestDPAPI(t *testing.T) {
	k := newKey()
	path := keyPath(t.TempDir())
	if err := remember(path, k); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadKey(path)
	if err != nil || *k != *loaded {
		t.Fatal("DPAPI round trip", err)
	}
	loaded.wipe()
	if err := clearKey(path, k); err != nil || *k != (Key{}) {
		t.Fatal("clear failed", err)
	}
	if _, err = loadKey(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
func TestWin32Layouts(t *testing.T) {
	if unsafe.Sizeof(message{}) != 48 || unsafe.Sizeof(windowClass{}) != 80 || unsafe.Sizeof(openFileName{}) != 152 || unsafe.Sizeof(browseInfo{}) != 64 || unsafe.Sizeof(dataBlob{}) != 16 {
		t.Fatal("unexpected amd64 ABI")
	}
}
func TestWindowsStageClosed(t *testing.T) {
	dir := t.TempDir()
	f, err := createStage(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte("discard")); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if len(contents(t, dir)) != 0 {
		t.Fatal("stage was not automatically discarded")
	}
}
func TestWindowsStreamRefused(t *testing.T) {
	dir := t.TempDir()
	a := sample(t, filepath.Join(dir, "document"), []byte("main"))
	if err := os.WriteFile(a+":extra", []byte("extra"), 0600); err != nil {
		t.Skip("test volume does not support streams")
	}
	k := newKey()
	run(t, prepare(t, scan(t, a), k, Encrypt, nil), k, Options{}, Summary{Failed: 1})
	if only(t, dir) != a || string(read(t, a+":extra")) != "extra" {
		t.Fatal("stream lost")
	}
}

func TestWindowsSelectionAliases(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Long Folder Name")
	file := sample(t, filepath.Join(root, "Document Name.txt"), []byte("sample"))
	alias := filepath.Join(filepath.Dir(root), "LONG FOLDER NAME", "document name.TXT")
	if _, err := os.Stat(alias); err != nil {
		t.Skip("case-sensitive directory")
	}
	if b := scan(t, alias, file); b.Plain != 1 || len(b.entries) != 1 || filepath.Base(b.entries[0].Path) != "Document Name.txt" {
		t.Fatal(b)
	}
	if b := scan(t, alias, root, filepath.Dir(alias), file); b.PlainDirs != 1 || b.Plain != 1 || len(b.entries) != 2 || len(b.entries[1].children) != 1 {
		t.Fatal(b)
	}
}
