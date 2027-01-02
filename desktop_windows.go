//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	multiByteToWideChar = kernel.NewProc("MultiByteToWideChar")
	expandStrings       = kernel.NewProc("ExpandEnvironmentStringsW")
	driveType           = kernel.NewProc("GetDriveTypeW")
	shlwapi             = systemDLL("shlwapi.dll")
	loadIndirectString  = shlwapi.NewProc("SHLoadIndirectString")
)

func decodeANSI(line []byte) (string, error) {
	if len(line) == 0 {
		return "", nil
	}
	buf := make([]uint16, len(line))
	// CP_ACP, MB_ERR_INVALID_CHARS. Refuse lossy conversions.
	n, _, _ := multiByteToWideChar.Call(0, 8, uintptr(unsafe.Pointer(&line[0])), uintptr(len(line)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "", errDesktopEncoding
	}
	for _, ch := range buf[:n] {
		if ch == 0 {
			return "", errDesktopEncoding
		}
	}
	return syscall.UTF16ToString(buf[:n]), nil
}

func resolveDesktopResource(ref string) string {
	// Resolve local resource files only. Never let an INI send the shell to
	// a network share or search the working directory for an unqualified DLL.
	module, id, ok := strings.Cut(strings.TrimPrefix(ref, "@"), ",")
	if !ok || module == "" || id == "" || strings.ContainsAny(id, "%/\\,") {
		return ""
	}
	p, err := syscall.UTF16PtrFromString(strings.Trim(module, `"`))
	if err != nil {
		return ""
	}
	var buf [32768]uint16
	n, _, _ := expandStrings.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n > uintptr(len(buf)) {
		return ""
	}
	module = syscall.UTF16ToString(buf[:n])
	if module == filepath.Base(module) {
		module = filepath.Join(filepath.Dir(shlwapi.Name), module)
	}
	if !safeRoot(module) || strings.ContainsAny(module, "%,") || filepath.Clean(module) != module {
		return ""
	}
	root, err := syscall.UTF16PtrFromString(module[:3])
	if err != nil {
		return ""
	}
	kind, _, _ := driveType.Call(uintptr(unsafe.Pointer(root)))
	if (kind != 3 && kind != 2) || checkPath(module) != nil { // fixed or removable
		return ""
	}
	p, err = syscall.UTF16PtrFromString("@" + module + "," + id)
	if err != nil || loadIndirectString.Find() != nil {
		return ""
	}
	clear(buf[:])
	hr, _, _ := loadIndirectString.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	if int32(hr) < 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

// FileBasicInfo on the verified handle, never by name. The four zero times
// leave timestamps untouched. NORMAL is valid only when used alone.
func hideDesktop(f *os.File) error {
	var info syscall.ByHandleFileInformation
	h := syscall.Handle(f.Fd())
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 || info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return changed
	}
	const flags = syscall.FILE_ATTRIBUTE_HIDDEN | syscall.FILE_ATTRIBUTE_SYSTEM
	if info.FileAttributes&flags == flags {
		return nil
	}
	var basic struct {
		Times      [4]int64
		Attributes uint32
	}
	basic.Attributes = info.FileAttributes&^syscall.FILE_ATTRIBUTE_NORMAL | flags
	ok, _, err := setFileInfo.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&basic)), unsafe.Sizeof(basic))
	if ok == 0 {
		return err
	}
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&flags != flags {
		return errors.New("文件系统未保留隐藏和系统属性")
	}
	return nil
}

func ensureDesktopHidden(path string, original os.FileInfo) error {
	if err := checkPath(path); err != nil {
		return err
	}
	p, err := winPath(path)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.FILE_WRITE_ATTRIBUTES, syscall.FILE_SHARE_READ, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	now, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(now, original) || reparse(now) || !now.Mode().IsRegular() ||
		now.Size() != original.Size() || !now.ModTime().Equal(original.ModTime()) {
		return changed
	}
	return hideDesktop(f)
}
