package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

// Return a storage error where a normal reader would report EOF.
type failingReadSeeker struct {
	*bytes.Reader
	err error
}

func (r failingReadSeeker) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		return n, r.err
	}
	return n, err
}

func TestReadFailureStages(t *testing.T) {
	k := newKey()
	plain := []byte("synthetic")
	token, err := k.encodeName("样本.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	h, err := makeHeader(int64(len(plain)), 8, token)
	if err != nil {
		t.Fatal(err)
	}
	var encrypted bytes.Buffer
	if err := h.blocks(t.Context(), k, true, bytes.NewReader(plain), &encrypted, nil); err != nil {
		t.Fatal(err)
	}
	raw := encrypted.Bytes()
	digest := sha256.Sum256(plain)
	cause := errors.New("synthetic disk error")
	fault := &os.PathError{Op: "read", Path: "sample", Err: cause}
	failAfter := func(data []byte) io.ReadSeeker {
		return failingReadSeeker{bytes.NewReader(data), fault}
	}
	for _, tc := range []struct {
		stage string
		check func() error
	}{
		{"读取固定头", func() error {
			return verifyPair(t.Context(), k, failAfter(raw[:10]), bytes.NewReader(plain), h)
		}},
		{"读取加密名", func() error {
			return verifyPair(t.Context(), k, failAfter(raw[:headerSize+1]), bytes.NewReader(plain), h)
		}},
		{"检查文件尾", func() error {
			return verifyPair(t.Context(), k, failAfter(raw), bytes.NewReader(plain), h)
		}},
		{"逐字节比对", func() error {
			return verifyPair(t.Context(), k, bytes.NewReader(raw), failAfter(plain[:3]), h)
		}},
		{"发布后复核", func() error {
			return checkPublished(t.Context(), failAfter(plain), h.size, digest[:])
		}},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			err := tc.check()
			if !errors.Is(err, fault) || !errors.Is(err, cause) {
				t.Fatalf("lost read error: %v", err)
			}
			for _, want := range []string{tc.stage, "排查存储", fault.Error()} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("missing %q in %v", want, err)
				}
			}
			if tc.stage == "发布后复核" && !strings.Contains(err.Error(), "文件尾") {
				t.Error(err)
			}
			for _, misleading := range []string{"密钥", "损坏", "截断", "不一致", "多余"} {
				if strings.Contains(err.Error(), misleading) {
					t.Error(err)
				}
			}
		})
	}
}

func TestTruncationAndMismatch(t *testing.T) {
	h, err := makeHeader(1, 1, "token")
	if err != nil {
		t.Fatal(err)
	}
	check := func(err error, hint string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), hint) || strings.Contains(err.Error(), "排查存储") {
			t.Fatalf("expected %q, got %v", hint, err)
		}
	}
	for _, n := range []int{0, 8, headerSize, headerSize + 1} {
		_, err := readHeader(bytes.NewReader(h.raw[:n]))
		check(err, "截断")
	}
	changed := bytes.Clone(h.raw)
	changed[9] ^= 1
	_, err = readMatchingHeader(bytes.NewReader(changed), h)
	check(err, "密文头与预期不一致")
	if err := exactEnd(strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	check(exactEnd(strings.NewReader("x")), "多余")
	w := &compareWriter{r: strings.NewReader("a"), buf: make([]byte, 2)}
	_, err = w.Write([]byte("ab"))
	check(err, "截断")
	w.r = strings.NewReader("ax")
	_, err = w.Write([]byte("ab"))
	check(err, "不一致")
	digest := sha256.Sum256([]byte("ab"))
	for input, hint := range map[string]string{"a": "截断", "abc": "多余", "ax": "摘要不一致"} {
		check(checkPublished(t.Context(), strings.NewReader(input), 2, digest[:]), hint)
	}
}

func TestReadErrorWithLastBytes(t *testing.T) {
	h, err := makeHeader(1, 1, "token")
	if err != nil {
		t.Fatal(err)
	}
	// A reader may return the last bytes and EOF in the same call.
	if _, err := readHeader(iotest.DataErrReader(bytes.NewReader(h.raw))); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("synthetic disk error")
	r := iotest.DataErrReader(failingReadSeeker{bytes.NewReader(h.raw), cause})
	if _, err := readHeader(r); !errors.Is(err, cause) || !strings.Contains(err.Error(), "读取加密名") {
		t.Fatal(err)
	}
}
