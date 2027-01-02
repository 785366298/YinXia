package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKey(t *testing.T) {
	k := newKey()
	defer k.wipe()
	code := k.StringCode()
	other, err := parseKey(" \n" + strings.ToLower(code) + "\t")
	if err != nil || *k != *other || k.fingerprint() != other.fingerprint() {
		t.Fatal("key round trip")
	}
	defer other.wipe()
	for i, c := range code {
		if c == '-' {
			continue
		}
		changed := []byte(code)
		changed[i] = 'A'
		if c == 'A' {
			changed[i] = 'B'
		}
		if _, err := parseKey(string(changed)); err == nil {
			t.Fatal("undetected transcription error", i)
		}
	}
	if _, err := parseKey(code + "!"); err == nil {
		t.Fatal("invalid key")
	}
}

func TestStoredKeyLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := keyPath(dir)
	if path != filepath.Join(dir, "YinXia", "key.dpapi") {
		t.Fatal(path)
	}
	blob := []byte("synthetic protected blob")
	if err := storeBlob(path, blob); err != nil {
		t.Fatal(err)
	}
	if err := storeBlob(path, []byte("another")); err == nil {
		t.Fatal("overwrote key")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, blob) {
		t.Fatal(err)
	}
	k := newKey()
	if err := clearKey(path, k); err != nil || *k != (Key{}) {
		t.Fatal("clear", err)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 0 {
		t.Fatal("residue", files, err)
	}
	if err := clearKey(path, k); err != nil {
		t.Fatal(err)
	}
}

func TestPastedNames(t *testing.T) {
	k := newKey()
	name := "云端 资料.终稿.pdf"
	a, err := k.encodeName(name, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := k.encodeName(name, false)
	d, _ := k.encodeName("旅行照片", true)
	if a == b {
		t.Fatal("nonce reuse")
	}
	input := " \"C:\\网盘\\" + a + "\" \r\n \n /资料/" + strings.TrimSuffix(b, suffix) + " \n " + d + " / "
	if got := k.decodeLines(input); got != name+"\r\n"+name+"\r\n旅行照片" {
		t.Fatal(got)
	}
	if got := k.decodeLines(a[:8] + " " + a[8:]); got != name {
		t.Fatal(got)
	}
	if got := k.decodeLines(strings.TrimPrefix(a, prefix) + "\n" + strings.TrimPrefix(d, prefix)); got != name+"\r\n旅行照片" {
		t.Fatal(got)
	}
	corrupted := []byte(a)
	corrupted[10] ^= 1
	if got := k.decodeLines(a + "\n" + string(corrupted)); got != name+"\r\n【失败】"+badName.Error() {
		t.Fatal(got)
	}
	if got := newKey().decodeLines(a); got != "【失败】"+badName.Error() {
		t.Fatal(got)
	}
	if _, err := k.decodeName(strings.TrimSuffix(a, suffix), true); err == nil {
		t.Fatal("type confusion")
	}
}

func TestPastedRepeatedPrefix(t *testing.T) {
	// Fixed v1 names, synthetic key 00..1f and distinct nonces whose Base64url
	// encodings start with "yx-". The last token authenticates a reserved name.
	const file = "yx-yx-AAAAAAAAAAAAAccey6Dv11qY-G7oMPW6gIHFgm6jHdN3L-8U.yinxia"
	const folder = "yx-yx-AAAAAAAAAAAABLpBQdyuCKP9lTKUISKn_0nfesLrjaw"
	const reserved = "yx-yx-AAAAAAAAAAAACYsgMFP77pdkb5mnliol3Ok9MkA.yinxia"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	shortFile := strings.TrimPrefix(file, prefix)
	shortDir := strings.TrimPrefix(folder, prefix)
	for _, input := range []string{
		file + "\n" + folder,
		shortFile + "\n" + shortDir,
		`C:\下载\` + strings.TrimSuffix(shortFile, suffix) + "\n /网盘/" + shortDir + "/ ",
	} {
		if got := k.decodeLines(input); got != "文档.txt\r\n相册" {
			t.Errorf("%q decoded to %q", input, got)
		}
	}
	wrong := *k
	wrong[0]++
	for _, token := range []string{file, folder, shortFile, shortDir} {
		if got := wrong.decodeLines(token); got != "【失败】"+badName.Error() {
			t.Fatal("wrong key", got)
		}
		if got := k.decodeLines(strings.Replace(token, "AA", "AB", 1)); got != "【失败】"+badName.Error() {
			t.Fatal("transcription error", got)
		}
	}
	for _, token := range []string{reserved, strings.TrimPrefix(reserved, prefix)} {
		if got := k.decodeLines(token); got != "【失败】"+badName.Error() {
			t.Fatal("accepted CON", got)
		}
	}
}

func TestNameLimits(t *testing.T) {
	k := newKey()
	if maxFileName != 155 || maxDirName != 161 {
		t.Fatal(maxFileName, maxDirName)
	}
	for _, dir := range []bool{false, true} {
		name := strings.Repeat("中", limit(dir)/3) + strings.Repeat("a", limit(dir)%3)
		encoded, err := k.encodeName(name, dir)
		if err != nil || len(encoded) > 255 || len(encoded) < 254 {
			t.Fatal(len(encoded), err)
		}
		if got, err := k.decodeName(encoded, dir); err != nil || got != name {
			t.Fatal("boundary", err)
		}
		if _, err := k.encodeName(name+"x", dir); err == nil {
			t.Fatal("over limit")
		}
	}
	for _, name := range []string{"", ".", "..", "X.", "a ", "<a", "a/b", "a\\b", "x?", "x:y", "x\x00", "coN", "COM1.txt", "lpt².txt", "nul.dat", "CONOUT$"} {
		if validateName(name, false) == nil {
			t.Fatal(name)
		}
	}
}
