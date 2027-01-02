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
	magicID       = "YINXIA"
	magic         = magicID + "\r\n"
	formatVersion = 1
	headerSize    = 38 // magic, version, 16-byte salt, chunk size, length, name size
	defaultChunk  = 1 << 20
	maxSize       = 10 << 30
)

var malformed = errors.New("密文格式无效，文件可能已损坏或版本不受支持")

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

// io.ReadFull discards an error returned together with the last requested
// bytes. A storage error must stop verification even when the buffer is full.
func readFull(r io.Reader, buf []byte) error {
	n := 0
	for n < len(buf) {
		m, err := r.Read(buf[n:])
		n += m
		if err == io.EOF && n == len(buf) {
			return nil
		}
		if err == io.EOF && n > 0 {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if m == 0 {
			return io.ErrNoProgress
		}
	}
	return nil
}

func readFailure(stage string, err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%s失败，文件可能已截断：%w", stage, err)
	}
	return fmt.Errorf("%s失败，请排查存储设备和连接：%w", stage, err)
}

func readHeader(r io.Reader) (header, error) {
	b := make([]byte, headerSize+255)
	if err := readFull(r, b[:headerSize]); err != nil {
		return header{}, readFailure("读取固定头", err)
	}
	if string(b[:8]) != magic || b[8] != formatVersion || b[37] == 0 {
		return header{}, malformed
	}
	chunk := int(binary.BigEndian.Uint32(b[25:29]))
	size := int64(binary.BigEndian.Uint64(b[29:37]))
	if size < 0 || size > maxSize || chunk < 1 || chunk > defaultChunk {
		return header{}, malformed
	}
	b = b[:headerSize+int(b[37])]
	if err := readFull(r, b[headerSize:]); err != nil {
		return header{}, readFailure("读取加密名", err)
	}
	return header{b, size, chunk, string(b[headerSize:])}, nil
}

func readMatchingHeader(r io.Reader, expected header) (header, error) {
	h, err := readHeader(r)
	if err != nil {
		return header{}, err
	}
	if !bytes.Equal(h.raw, expected.raw) {
		return header{}, errors.New("密文头与预期不一致")
	}
	return h, nil
}

func (h header) diskSize() int64 {
	blocks := max(1, (h.size+int64(h.chunk)-1)/int64(h.chunk))
	return int64(len(h.raw)) + h.size + blocks*tagSize
}

func exactEnd(r io.Reader) error {
	var extra [1]byte
	err := readFull(r, extra[:])
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return readFailure("检查文件尾", err)
	}
	return errors.New("文件尾有多余数据，长度不符")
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
		if err = readFull(src, buf[:inLen]); err != nil {
			return readFailure("读取分块", err)
		}
		var out []byte
		if encrypt {
			out = a.Seal(buf[:0], nonce[:], buf[:n], aad)
		} else {
			out, err = a.Open(buf[:0], nonce[:], buf[:inLen], aad)
			if err != nil {
				return errors.New("密文完整性校验失败，请核对密钥指纹并检查文件是否被改动")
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
	if err := readFull(w.r, b); err != nil {
		return 0, readFailure("逐字节比对时读取明文", err)
	}
	if !bytes.Equal(p, b) {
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
	h, err := readMatchingHeader(encrypted, expected)
	if err != nil {
		return err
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
