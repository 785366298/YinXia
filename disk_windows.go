//go:build windows

package main

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel      = syscall.NewLazyDLL("kernel32.dll")
	moveFileEx  = kernel.NewProc("MoveFileExW")
	setFileInfo = kernel.NewProc("SetFileInformationByHandle")
	firstStream = kernel.NewProc("FindFirstStreamW")
	nextStream  = kernel.NewProc("FindNextStreamW")
)

func reparse(st os.FileInfo) bool {
	attr, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return !ok || attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
func safeRoot(path string) bool {
	return len(path) > 3 && path[1] == ':' && path[2] == '\\' && !strings.Contains(path[2:], ":")
}

// FindFirstFile returns the stored long name, even for a case or 8.3 alias.
func selectedName(path string) (string, error) {
	p, err := winPath(path)
	if err != nil {
		return "", err
	}
	var data syscall.Win32finddata
	h, err := syscall.FindFirstFile(p, &data)
	if err != nil {
		return "", err
	}
	defer syscall.FindClose(h)
	return syscall.UTF16ToString(data.FileName[:]), nil
}

func winPath(path string) (*uint16, error) {
	if strings.HasPrefix(path, `\\`) {
		if !strings.HasPrefix(path, `\\?\`) {
			path = `\\?\UNC\` + path[2:]
		}
	} else {
		path = `\\?\` + path
	}
	return syscall.UTF16PtrFromString(path)
}
func moveNew(src, dst string, dir bool) error {
	from, err := winPath(src)
	if err != nil {
		return err
	}
	to, err := winPath(dst)
	if err != nil {
		return err
	}
	// MOVEFILE_WRITE_THROUGH, deliberately omit MOVEFILE_REPLACE_EXISTING.
	if ok, _, e := moveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 8); ok == 0 {
		return e
	}
	return nil
}
func syncParent(path string) error { return nil } // MoveFileExW requests write-through.

func checkStreams(p *uint16) error {
	var stream struct {
		Size int64
		Name [296]uint16
	}
	h, _, err := firstStream.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&stream)), 0)
	if h == ^uintptr(0) {
		if err == syscall.ERROR_HANDLE_EOF || err == syscall.Errno(1) || err == syscall.Errno(50) {
			return nil
		}
		return err
	}
	defer syscall.FindClose(syscall.Handle(h))
	for {
		if syscall.UTF16ToString(stream.Name[:]) != "::$DATA" {
			return errors.New("含附加数据流，无法完整转换，已保留源文件")
		}
		ok, _, e := nextStream.Call(h, uintptr(unsafe.Pointer(&stream)))
		if ok == 0 {
			if e == syscall.ERROR_HANDLE_EOF {
				return nil
			}
			return e
		}
	}
}

func openSource(path string) (*os.File, error) {
	p, err := winPath(path)
	if err != nil {
		return nil, err
	}
	// Keep the same object open without sharing write/delete access until commit.
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|0x10000, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	var info syscall.ByHandleFileInformation
	if err = syscall.GetFileInformationByHandle(h, &info); err == nil {
		if info.NumberOfLinks != 1 || info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			err = errors.New("不处理重解析点或多重硬链接")
		} else {
			err = checkStreams(p)
		}
	}
	if err != nil {
		syscall.CloseHandle(h)
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

func dispose(f *os.File) error {
	// FileDispositionInfo deletes precisely the handle we read, even if a path changes.
	return deletePending(f, 1)
}

func deletePending(f *os.File, flag byte) error {
	ok, _, err := setFileInfo.Call(f.Fd(), 4, uintptr(unsafe.Pointer(&flag)), unsafe.Sizeof(flag))
	if ok == 0 {
		return err
	}
	return nil
}

func openResult(path string) (*os.File, error) {
	p, err := winPath(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|0x10000, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// Mark the open stage for deletion by Windows if the process is interrupted.
// A verified file is released from delete-pending only just before publication.
func createStage(parent string) (*stageFile, error) {
	for attempts := 0; attempts < 10; attempts++ {
		path := filepath.Join(parent, ".yinxia-tmp-"+rand.Text())
		p, err := winPath(path)
		if err != nil {
			return nil, err
		}
		h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE|0x10000, 0, nil, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		f, err := trackStage(os.NewFile(uintptr(h), path), nil)
		if err != nil {
			return nil, err
		}
		if err = deletePending(f.File, 1); err != nil {
			f.cleanup(&err)
			return nil, err
		}
		return f, nil
	}
	return nil, os.ErrExist
}
func readyStage(f *os.File) error { return deletePending(f, 0) }
