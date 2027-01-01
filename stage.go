package main

import (
	"errors"
	"fmt"
	"os"
)

// Keep the identity from the original open handle, including across Close
// and an unsuccessful move. A successful move releases the temporary name.
type stageFile struct {
	*os.File
	original          os.FileInfo
	closed, published bool
}

func trackStage(f *os.File, err error) (*stageFile, error) {
	if err != nil {
		return nil, err
	}
	s := &stageFile{File: f}
	s.original, err = f.Stat()
	if err != nil {
		s.cleanup(&err)
		return nil, err
	}
	return s, nil
}

func (s *stageFile) Close() error {
	s.closed = true
	if err := s.File.Close(); err != nil {
		return fmt.Errorf("关闭暂存文件 %s 失败：%w", s.Name(), err)
	}
	return nil
}

func (s *stageFile) publish(target string) error {
	if err := moveNew(s.Name(), target, false); err != nil {
		return err
	}
	s.published = true
	return nil
}

func (s *stageFile) cleanup(primary *error) {
	if s.published {
		return
	}
	if !s.closed {
		if err := s.Close(); err != nil {
			*primary = errors.Join(*primary, err)
		}
	}
	if err := removeStage(s.Name(), s.original); err != nil {
		*primary = errors.Join(*primary, fmt.Errorf("无法清理暂存文件 %s，请核实：%w", s.Name(), err))
	}
}

func removeStage(path string, original os.FileInfo) (err error) {
	entry, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if original == nil || !entry.Mode().IsRegular() || reparse(entry) || !os.SameFile(original, entry) {
		return changed
	}
	// On Windows this opens the entry itself, denying writes and renames.
	// Delete through that same handle only after verifying its identity.
	f, err := openResult(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	now, err := f.Stat()
	if err != nil {
		return err
	}
	if !now.Mode().IsRegular() || reparse(now) || !os.SameFile(original, now) {
		return changed
	}
	if err = dispose(f); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
