package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

const version = "1.0.10"

type Key [32]byte

func newKey() *Key {
	k := new(Key)
	rand.Read(k[:])
	return k
}

func (k *Key) wipe() {
	if k != nil {
		clear(k[:])
		runtime.KeepAlive(k)
	}
}

var keyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func (k *Key) StringCode() string {
	var data [36]byte
	defer clear(data[:])
	copy(data[:], k[:])
	binary.BigEndian.PutUint32(data[32:], crc32.ChecksumIEEE(k[:]))
	code := keyEncoding.EncodeToString(data[:])
	var parts []string
	for len(code) > 6 {
		parts = append(parts, code[:6])
		code = code[6:]
	}
	return strings.Join(append(parts, code), "-")
}

func parseKey(input string) (*Key, error) {
	input = strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		if r >= 'a' && r <= 'z' {
			return r - 'a' + 'A'
		}
		return r
	}, input)
	data, err := keyEncoding.DecodeString(input)
	defer clear(data)
	if err != nil || len(data) != 36 || keyEncoding.EncodeToString(data) != input || binary.BigEndian.Uint32(data[32:]) != crc32.ChecksumIEEE(data[:32]) {
		return nil, errors.New("密钥格式或校验码不正确，请对照备份重新输入")
	}
	k := new(Key)
	copy(k[:], data)
	return k, nil
}

func (k *Key) fingerprint() string {
	d := sha256.Sum256(k[:])
	return fmt.Sprintf("%X-%X-%X", d[:2], d[2:4], d[4:6])
}

func (k *Key) aead(salt []byte, purpose string) (cipher.AEAD, error) {
	sub, err := hkdf.Key(sha256.New, k[:], salt, "YinXia/v1/"+purpose, 32)
	if err != nil {
		return nil, err
	}
	defer clear(sub)
	block, err := aes.NewCipher(sub)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func keyPath(appData string) string { return filepath.Join(appData, "YinXia", "key.dpapi") }

// Store only the DPAPI ciphertext. A second instance cannot replace an existing key.
func storeBlob(path string, blob []byte) (err error) {
	if len(blob) == 0 {
		return errors.New("密钥保护失败")
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err = checkPath(dir); err != nil {
		return err
	}
	f, err := trackStage(os.CreateTemp(dir, ".yinxia-tmp-key-*"))
	if err != nil {
		return err
	}
	return writeKeyStage(f, path, blob)
}

func writeKeyStage(f *stageFile, path string, blob []byte) (err error) {
	defer f.cleanup(&err)
	if _, err = f.Write(blob); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return f.publish(path)
}

func clearKey(path string, k *Key) error {
	defer k.wipe()
	if err := checkPath(filepath.Dir(path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || reparse(st) {
		return errors.New("密钥存放位置异常，未删除")
	}
	return os.Remove(path)
}
