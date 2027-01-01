package main

import (
	"syscall"
	"unsafe"
)

func moveDirNew(src, dst string) error {
	oldp, err := syscall.BytePtrFromString(src)
	if err != nil {
		return err
	}
	newp, err := syscall.BytePtrFromString(dst)
	if err != nil {
		return err
	}
	// Linux x86-64 renameat2(AT_FDCWD, ..., AT_FDCWD, ..., RENAME_NOREPLACE)
	const atCWD = ^uintptr(99)
	_, _, n := syscall.Syscall6(316, atCWD, uintptr(unsafe.Pointer(oldp)), atCWD, uintptr(unsafe.Pointer(newp)), 1, 0)
	if n != 0 {
		return n
	}
	return nil
}
