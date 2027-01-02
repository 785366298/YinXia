package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCipherLikeFileDocumentation(t *testing.T) {
	for _, file := range []string{"README.md", "使用说明.md"} {
		doc := string(read(t, file))
		// The directory rule also mentions 42 bytes, so check the file rule itself.
		found := false
		for line := range strings.SplitSeq(doc, "\n") {
			if strings.Contains(line, "未识别到密文头") && strings.Contains(line, "完整文件名") &&
				strings.Contains(line, "至少 42 个 UTF-8 字节") && strings.Contains(line, "yx-") &&
				strings.Contains(line, ".yinxia") && strings.Contains(line, "不区分大小写") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: missing conditions for skipping a cipher-like file name", file)
		}
	}
}

func TestReleaseDocumentationAndManifest(t *testing.T) {
	const platform = "Windows 10 1607 及以上版本或 Windows 11，amd64"
	if version != "1.0.10" {
		t.Fatal("application version", version)
	}
	for _, file := range []string{"README.md", "使用说明.md", "DELIVERY.md"} {
		doc := string(read(t, file))
		title, _, _ := strings.Cut(doc, "\n")
		if !strings.Contains(title, "v"+version) {
			t.Fatal(file, title)
		}
		if file != "DELIVERY.md" && !strings.Contains(doc, platform) {
			t.Fatal(file, "minimum Windows release or architecture missing")
		}
	}
	manifest := read(t, "YinXia.exe.manifest")
	if !bytes.Contains(manifest, []byte(`assemblyIdentity version="`+version+`.0" name="YinXia"`)) || !bytes.Contains(read(t, "rsrc_windows_amd64.syso"), manifest) {
		t.Fatal("resource manifest version mismatch")
	}
}
