//go:build !windows

package main

import (
	"errors"
	"os"
	"path/filepath"
)

func reparse(st os.FileInfo) bool              { return st.Mode()&os.ModeSymlink != 0 }
func safeRoot(string) bool                     { return true }
func selectedName(path string) (string, error) { return filepath.Base(path), nil }

func openSource(path string) (*os.File, error) { return os.Open(path) }
func dispose(f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Mode().Perm()&0222 == 0 {
		return errors.New("源文件为只读")
	}
	if !unchanged(f.Name(), st) {
		return changed
	}
	return os.Remove(f.Name())
}
func moveNew(src, dst string, dir bool) error {
	if dir {
		return moveDirNew(src, dst)
	}
	if err := os.Link(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}
func syncParent(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func openResult(path string) (*os.File, error) { return os.Open(path) }

func createStage(parent string) (*stageFile, error) {
	return trackStage(os.CreateTemp(parent, ".yinxia-tmp-*"))
}
func readyStage(f *os.File) error { return nil }
