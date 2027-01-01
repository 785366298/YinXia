package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKeyStageWriteAndCleanupFailures(t *testing.T) {
	dir := t.TempDir()
	f, err := trackStage(os.CreateTemp(dir, ".yinxia-tmp-key-*"))
	if err != nil {
		t.Fatal(err)
	}
	// Break both write and close, then supply an unrelated directory entry.
	if err = f.File.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(f.Name(), f.Name()+".old"); err != nil {
		t.Fatal(err)
	}
	sample(t, f.Name(), []byte("replacement"))
	err = writeKeyStage(f, filepath.Join(dir, "key.dpapi"), []byte("synthetic"))
	if !errors.Is(err, os.ErrClosed) || !errors.Is(err, changed) || string(read(t, f.Name())) != "replacement" {
		t.Fatal(err)
	}
	for _, part := range []string{"write", "关闭暂存文件", "无法清理暂存文件", f.Name()} {
		if !strings.Contains(err.Error(), part) {
			t.Fatal(part, err)
		}
	}
}

func TestStageCleanupOwnership(t *testing.T) {
	for _, mode := range []string{"owned", "missing", "published", "replaced", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			f, err := trackStage(os.CreateTemp(dir, ".yinxia-tmp-*"))
			if err != nil {
				t.Fatal(err)
			}
			if mode != "owned" {
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "missing":
				if err = os.Remove(f.Name()); err != nil {
					t.Fatal(err)
				}
			case "published":
				if err = f.publish(filepath.Join(dir, "result")); err != nil {
					t.Fatal(err)
				}
				sample(t, f.Name(), []byte("replacement"))
			case "replaced":
				if err = os.Rename(f.Name(), f.Name()+".old"); err != nil {
					t.Fatal(err)
				}
				sample(t, f.Name(), []byte("replacement"))
			case "unknown":
				f.original = nil
			}
			mainErr := errors.New("stage initialization failed")
			err = mainErr
			f.cleanup(&err)
			if !errors.Is(err, mainErr) {
				t.Fatal(err)
			}
			if mode == "replaced" || mode == "unknown" {
				if !errors.Is(err, changed) || !strings.Contains(err.Error(), f.Name()) {
					t.Fatal(err)
				}
				if _, e := os.Lstat(f.Name()); e != nil {
					t.Fatal(e)
				}
			} else if err != mainErr {
				t.Fatal(err)
			}
			if mode == "published" || mode == "replaced" {
				if string(read(t, f.Name())) != "replacement" {
					t.Fatal("lost replacement")
				}
			}
			if (mode == "owned" || mode == "missing") && len(contents(t, dir)) != 0 {
				t.Fatal("residue")
			}
		})
	}
}

func TestCancelAndStageCleanupFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows locks the staging handle")
	}
	dir := t.TempDir()
	src := sample(t, filepath.Join(dir, "file"), []byte("data"))
	k := newKey()
	p := prepare(t, scan(t, src), k, Encrypt, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var r Result
	var path string
	s, err := p.run(ctx, k, Options{Progress: func(_, _ int64) {
		files, e := filepath.Glob(filepath.Join(dir, ".yinxia-tmp-*"))
		if e != nil || len(files) != 1 {
			t.Fatal(files, e)
		}
		path = files[0]
		if e = os.Rename(path, path+".old"); e != nil {
			t.Fatal(e)
		}
		sample(t, path, []byte("replacement"))
		cancel()
	}, Report: func(row Result) { r = row }})
	if !errors.Is(err, context.Canceled) || s != (Summary{Failed: 1}) || r.Status != Failure || !strings.Contains(r.line(), path) || !strings.Contains(r.line(), "无法清理") || string(read(t, src)) != "data" || string(read(t, path)) != "replacement" {
		t.Fatal(s, r, err)
	}
}

func TestStageRemovalFailureIsReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses the non-Windows read-only disposal check")
	}
	f, err := trackStage(os.CreateTemp(t.TempDir(), ".yinxia-tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Chmod(0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(f.Name(), 0600)
	primary := errors.New("initialization failed")
	err = primary
	f.cleanup(&err)
	if !errors.Is(err, primary) || !strings.Contains(err.Error(), "只读") || !strings.Contains(err.Error(), f.Name()) || !f.closed {
		t.Fatal(err)
	}
}
