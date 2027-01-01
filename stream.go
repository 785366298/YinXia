package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	magic         = "YINXIA\r\n"
	formatVersion = 1
	headerSize    = 38 // magic, version, 16-byte salt, chunk size, length, name size
	defaultChunk  = 1 << 20
	maxSize       = 10 << 30
)

var malformed = errors.New("密文格式或完整性校验失败，文件可能已损坏，或密钥不匹配")

type progressFunc func(done, total int64)
type header struct {
	raw   []byte
	size  int64
	chunk int
	token string
}

func makeHeader(size int64, chunk int, token string) (header, error) {
	if size < 0 || size > maxSize || chunk < 1 || chunk > defaultChunk || len(token) > 255 || len(token) == 0 {
		return header{}, errors.New("文件超过 10 GiB 或分块、名称无效")
	}
	b := make([]byte, headerSize+len(token))
	copy(b, magic)
	b[8] = formatVersion
	rand.Read(b[9:25])
	binary.BigEndian.PutUint32(b[25:29], uint32(chunk))
	binary.BigEndian.PutUint64(b[29:37], uint64(size))
	b[37] = byte(len(token))
	copy(b[headerSize:], token)
	return header{b, size, chunk, token}, nil
}

func readHeader(r io.Reader) (header, error) {
	b := make([]byte, headerSize+255)
	if _, err := io.ReadFull(r, b[:headerSize]); err != nil || string(b[:8]) != magic || b[8] != formatVersion || b[37] == 0 {
		return header{}, malformed
	}
	chunk := int(binary.BigEndian.Uint32(b[25:29]))
	size := int64(binary.BigEndian.Uint64(b[29:37]))
	if size < 0 || size > maxSize || chunk < 1 || chunk > defaultChunk {
		return header{}, malformed
	}
	b = b[:headerSize+int(b[37])]
	if _, err := io.ReadFull(r, b[headerSize:]); err != nil {
		return header{}, malformed
	}
	return header{b, size, chunk, string(b[headerSize:])}, nil
}

func (h header) diskSize() int64 {
	blocks := max(1, (h.size+int64(h.chunk)-1)/int64(h.chunk))
	return int64(len(h.raw)) + h.size + blocks*tagSize
}

func exactEnd(r io.Reader) error {
	var extra [1]byte
	if n, err := io.ReadFull(r, extra[:]); n != 0 || err != io.EOF {
		return errors.New("长度不符或有多余数据")
	}
	return nil
}

// The reader is positioned just after the header when opening a ciphertext.
// Even the empty file has one authenticated final block.
func (h header) blocks(ctx context.Context, k *Key, encrypt bool, src io.Reader, dst io.Writer, progress progressFunc) error {
	a, err := k.aead(h.raw[9:25], "content")
	if err != nil {
		return err
	}
	if encrypt {
		if _, err = dst.Write(h.raw); err != nil {
			return err
		}
	}
	buf := make([]byte, min(int64(h.chunk), h.size)+tagSize)
	defer clear(buf)
	var nonce [nonceSize]byte
	aad := make([]byte, len(h.raw)+13)
	copy(aad, h.raw)
	tail := aad[len(h.raw):]
	var done int64
	for i := uint64(0); ; i++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		n := int(min(h.size-done, int64(h.chunk)))
		final := done+int64(n) == h.size
		binary.BigEndian.PutUint64(nonce[4:], i)
		binary.BigEndian.PutUint64(tail[:8], i)
		if final {
			tail[8] = 1
		}
		binary.BigEndian.PutUint32(tail[9:], uint32(n))
		inLen := n
		if !encrypt {
			inLen += tagSize
		}
		if _, err = io.ReadFull(src, buf[:inLen]); err != nil {
			return fmt.Errorf("读取分块失败，文件可能已截断：%w", err)
		}
		var out []byte
		if encrypt {
			out = a.Seal(buf[:0], nonce[:], buf[:n], aad)
		} else {
			out, err = a.Open(buf[:0], nonce[:], buf[:inLen], aad)
			if err != nil {
				return malformed
			}
		}
		if m, e := dst.Write(out); e != nil {
			return e
		} else if m != len(out) {
			return io.ErrShortWrite
		}
		done += int64(n)
		if progress != nil {
			progress(done, h.size)
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if final {
			return exactEnd(src)
		}
	}
}

type compareWriter struct {
	r   io.Reader
	buf []byte
}

func (w *compareWriter) Write(p []byte) (int, error) {
	b := w.buf[:len(p)]
	if _, err := io.ReadFull(w.r, b); err != nil || !bytes.Equal(p, b) {
		return 0, errors.New("落盘内容与原文不一致")
	}
	return len(p), nil
}

// Reopen the authenticated stream logically after Sync, comparing every byte
// to the other file. Neither verification path writes a second plaintext file.
func verifyPair(ctx context.Context, k *Key, encrypted, plain io.ReadSeeker, expected header) error {
	if _, err := encrypted.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := plain.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h, err := readHeader(encrypted)
	if err != nil || !bytes.Equal(h.raw, expected.raw) {
		return malformed
	}
	w := &compareWriter{plain, make([]byte, min(h.size, int64(h.chunk)))}
	defer clear(w.buf)
	if err = h.blocks(ctx, k, false, encrypted, w, nil); err != nil {
		return err
	}
	return exactEnd(plain)
}

func almostMagic(b [len(magic)]byte) bool {
	diff := 0
	for i, c := range b {
		if c != magic[i] {
			diff++
		}
	}
	return diff == 1
}
