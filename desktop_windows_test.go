//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func testAttributes(t *testing.T, path string) uint32 {
	t.Helper()
	p, err := winPath(path)
	if err != nil {
		t.Fatal(err)
	}
	attr, err := syscall.GetFileAttributes(p)
	if err != nil {
		t.Fatal(err)
	}
	return attr
}

func setTestAttributes(t *testing.T, path string, flags uint32) {
	t.Helper()
	p, err := winPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(p, flags); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsDesktopAttributes(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "Disk")
	ini := sample(t, filepath.Join(root, desktopFile), wideINI(desktopSection+"Pictures"))
	file := sample(t, filepath.Join(root, "普通文件.txt"), []byte("file"))
	const hidden = syscall.FILE_ATTRIBUTE_HIDDEN | syscall.FILE_ATTRIBUTE_SYSTEM
	const folder = hidden | syscall.FILE_ATTRIBUTE_READONLY
	setTestAttributes(t, ini, hidden)
	setTestAttributes(t, file, hidden)
	setTestAttributes(t, root, folder)
	auto(t, k, root, 3, 0)
	enc := only(t, dir)
	if testAttributes(t, enc)&folder != folder {
		t.Fatal("folder attributes lost on encryption")
	}
	for _, name := range contents(t, enc) {
		if testAttributes(t, filepath.Join(enc, name))&hidden != 0 {
			t.Fatal("invisible ciphertext", name)
		}
	}
	auto(t, k, enc, 3, 0)
	got := only(t, dir)
	if filepath.Base(got) != "Pictures" || testAttributes(t, got)&folder != folder || filepath.Base(only(t, got)) != "普通文件.txt" {
		t.Fatal("directory attributes, display name or INI cleanup", got)
	}
	setTestAttributes(t, got, syscall.FILE_ATTRIBUTE_NORMAL)
}

func TestWindowsDesktopOrdinaryVisible(t *testing.T) {
	for _, data := range []string{"ordinary file", desktopSection + "中文名\r\n[笔记]\r\n说明=草稿"} {
		dir := t.TempDir()
		k := newKey()
		root := filepath.Join(dir, "Disk")
		path := sample(t, filepath.Join(root, "Desktop.INI"), []byte(data))
		auto(t, k, root, 2, 0)
		auto(t, k, only(t, dir), 2, 0)
		if testAttributes(t, path)&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0 ||
			string(read(t, path)) != data {
			t.Fatal("ordinary Desktop.INI was hidden or modified")
		}
	}
}

func TestWindowsDesktopFallback(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, desktopFile)
	sample(t, name, []byte("test"))
	setTestAttributes(t, name, syscall.FILE_ATTRIBUTE_READONLY)
	defer os.Chmod(name, 0600)
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err = ensureDesktopHidden(name, info); err != nil {
		t.Fatal(err)
	}
	const want = syscall.FILE_ATTRIBUTE_READONLY | syscall.FILE_ATTRIBUTE_SYSTEM | syscall.FILE_ATTRIBUTE_HIDDEN
	if got := testAttributes(t, name); got&want != want {
		t.Fatalf("got attributes %#x", got)
	}
}

func TestWindowsDesktopResource(t *testing.T) {
	const ref = `@%SystemRoot%\system32\shell32.dll,-21770`
	name := resolveDesktopResource(ref)
	if name == "" || strings.HasPrefix(name, "@") || name != resolveDesktopResource("@shell32.dll,-21770") {
		t.Fatalf("system resource did not resolve consistently: %q", name)
	}
	dir := t.TempDir()
	k := newKey()
	root := filepath.Join(dir, "Disk")
	sample(t, filepath.Join(root, desktopFile), wideINI(desktopSection+ref))
	auto(t, k, root, 2, 0)
	auto(t, k, only(t, dir), 2, 0)
	if got := only(t, dir); filepath.Base(got) != name || len(contents(t, got)) != 0 {
		t.Fatal(got, name)
	}
}

func TestWindowsDesktopANSI(t *testing.T) {
	cp, _, _ := kernel.NewProc("GetACP").Call()
	var data, want string
	switch cp {
	case 936:
		data, want = "\xd6\xd0\xce\xc4", "中文"
	case 1252:
		data, want = "Caf\xe9", "Café"
	default:
		t.Skipf("no synthetic fixture for code page %d", cp)
	}
	got, err := readDesktopName(t.Context(), strings.NewReader(desktopSection+data))
	if err != nil || got != want {
		t.Fatal(got, err)
	}
}
