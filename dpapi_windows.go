//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var crypt32 = systemDLL("crypt32.dll")

type dataBlob struct {
	Size uint32
	Data *byte
}

func dpapi(src []byte, protect bool) ([]byte, error) {
	if len(src) == 0 {
		return nil, errors.New("密钥数据为空")
	}
	in := dataBlob{uint32(len(src)), &src[0]}
	var out dataBlob
	fn := "CryptUnprotectData"
	if protect {
		fn = "CryptProtectData"
	}
	// CRYPTPROTECT_UI_FORBIDDEN. No LOCAL_MACHINE flag, scope is current user.
	ok, _, e := crypt32.NewProc(fn).Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(src)
	if ok == 0 {
		return nil, fmt.Errorf("Windows 密钥保护失败：%w", e)
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.Data)))
	b := unsafe.Slice(out.Data, int(out.Size))
	defer clear(b)
	return bytes.Clone(b), nil
}

func loadKey(path string) (*Key, error) {
	if err := checkPath(path); err != nil {
		return nil, err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > 1<<20 || !st.Mode().IsRegular() {
		return nil, errors.New("密钥文件异常")
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw, err := dpapi(blob, false)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	if len(raw) != 32 {
		return nil, errors.New("密钥长度异常")
	}
	k := new(Key)
	copy(k[:], raw)
	return k, nil
}

func remember(path string, k *Key) error {
	blob, err := dpapi(k[:], true)
	if err != nil {
		return err
	}
	test, err := dpapi(blob, false)
	if err != nil {
		return err
	}
	defer clear(test)
	if !bytes.Equal(test, k[:]) {
		return errors.New("密钥保护回读不一致")
	}
	if err = storeBlob(path, blob); err != nil {
		return fmt.Errorf("未能保存密钥，请检查 %s 或已有的密钥文件：%w", filepath.Dir(path), err)
	}
	return nil
}
