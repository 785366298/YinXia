package main

import (
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
)

// Captured from v1.0.0 before updating the code. The synthetic key contains
// bytes 00..1f. The 20-byte file was encrypted in three 8/8/4-byte chunks.
func TestV100Compatibility(t *testing.T) {
	const folder = "yx-tuCJsRqo47YtydwykrTSi2Rc1CGPqAErvixXkbYlxmZBhes3Cg"
	const file = "yx-45UKG8eHtrvBpXHhgPRqweWD7DkfgDKmnuleCgr5V5rXeS41OQ4.yinxia"
	const data = "WUlOWElBDQoBc4djXK0+FHzZqVdRrH7YXwAAAAgAAAAAAAAAFD15eC00NVVLRzhlSHRydkJwWEhoZ1BScXdlV0Q3RGtmZ0RLbW51bGVDZ3I1VjVyWGVTNDFPUTQueWlueGlhvKprG1PvoOHp7kh/np1dvglN56viovAvpLigs3EoBx18SsSFTKYV6MrrnBb+eGuIFdGmeaUt0iz39ELyS91bH4JTFSk="
	const legacyShort = "yx-7R3zDuLNiFb11I-JcVspDKP2Hz_GQjACdP55cK7ej6BHfRwNU-lzcjbllXuKmyRdR0sLUOz4lzaPkrAZthkqrLM2I3rM84f366Q9iuo"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file + "\n" + legacyShort); got != "旧相册\r\n合成.txt\r\nyx-"+strings.Repeat("z", 46) {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	for i := 0; i < 2; i++ {
		if i != 0 {
			auto(t, k, only(t, dir), 2, 0)
		}
		auto(t, k, only(t, dir), 2, 0)
		path := only(t, only(t, dir))
		if path != filepath.Join(dir, "旧相册", "合成.txt") || string(read(t, path)) != "YinXia\x00兼容样本\n" {
			t.Fatal(path)
		}
	}
}

func TestReservedShortName(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, strings.Repeat("长", 54))
	source := sample(t, filepath.Join(root, "照片"), []byte("photo"))
	b := scan(t, root)
	if len(b.longNames()) != 1 || b.PlainDirs != 1 {
		t.Fatal(b)
	}
	for _, s := range []string{"yx-" + strings.Repeat("x", 46), "yx-" + strings.Repeat("文", 13), ".yinxia-tmp-x"} {
		if _, err := b.prepare(t.Context(), k, Encrypt, map[string]string{root: s}); err == nil || !strings.Contains(err.Error(), "换一个") {
			t.Fatal(s, err)
		}
	}
	if validateShortName("yx-"+strings.Repeat("a", 38), true) != nil ||
		validateShortName("yx-"+strings.Repeat("a", 39), false) != nil ||
		validateShortName("yx-"+strings.Repeat("a", 39)+".YINXIA", false) == nil {
		t.Fatal("incorrect reserved name boundary")
	}
	if only(t, root) != source || string(read(t, source)) != "photo" {
		t.Fatal("preflight touched source")
	}
	for i := 0; i < 2; i++ {
		if b.Plain != 1 || b.PlainDirs != 1 || b.CipherDirs != 0 {
			t.Fatal(b)
		}
		run(t, prepare(t, b, k, Encrypt, map[string]string{root: "相册"}), k, Options{}, Summary{OK: 2})
		enc := only(t, dir)
		if !looksEncoded(filepath.Base(enc)) || k.decodeLines(enc) != "相册" || k.decodeLines(only(t, enc)) != "照片" {
			t.Fatal(enc)
		}
		auto(t, k, enc, 2, 0)
		plain := only(t, dir)
		if filepath.Base(plain) != "相册" || filepath.Base(only(t, plain)) != "照片" || string(read(t, only(t, plain))) != "photo" {
			t.Fatal(plain)
		}
		b = scan(t, plain)
	}
}
