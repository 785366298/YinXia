package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type Status string

const (
	Success Status = "成功"
	Failure Status = "失败"
	Skipped Status = "跳过"
)

type Result struct {
	Status               Status
	Path, Target, Detail string
}
type Summary struct{ OK, Failed, Skipped int }

func (s Summary) String() string {
	return fmt.Sprintf("成功 %d 项　失败 %d 项　跳过 %d 项", s.OK, s.Failed, s.Skipped)
}

type Options struct {
	Chunk         int
	SkipConflicts bool
	Progress      progressFunc
	Report        func(Result)
}

var conflictsPending = errors.New("检测到同名目标，请选择跳过冲突或取消整批")

func (p *Plan) run(ctx context.Context, k *Key, opt Options) (Summary, error) {
	var totals Summary
	if k == nil || p.key != k || k.fingerprint() != p.fingerprint {
		return totals, errors.New("密钥已更改，请重新选择文件")
	}
	if len(p.Conflicts) > 0 && !opt.SkipConflicts {
		return totals, conflictsPending
	}
	if opt.Chunk == 0 {
		opt.Chunk = defaultChunk
	}
	blocked := map[*Entry]bool{}
	renamed := map[*Entry]string{}
	process := func(j *job) {
		r := Result{Path: j.Path, Target: j.target}
		var err error
		switch {
		case ctx.Err() != nil:
			r.Status, r.Detail = Skipped, "已取消"
		case j.parentConflict:
			r.Status, r.Detail = Skipped, "所在文件夹重名，保留全部内容"
		case j.problem != nil:
			err = j.problem
		case j.conflict:
			r.Status, r.Detail = Skipped, "目标重名，未覆盖："+j.target
		case blocked[j.Entry]:
			r.Status, r.Detail = Skipped, "内部有失败或冲突，保留文件夹原名"
		case j.Action != p.action:
			r.Status, r.Detail = Skipped, "与本次转换方向不同"
		case j.Dir:
			err = j.moveDirectory(ctx, renamed)
		default:
			err = j.convert(ctx, k, opt)
		}
		if errors.Is(err, context.Canceled) {
			r.Status, r.Detail = Skipped, "已取消，源文件保留"
		} else if err != nil {
			r.Status, r.Detail = Failure, err.Error()
		}
		if r.Status == Failure || j.conflict || blocked[j.Entry] {
			blocked[j.parent] = true
		}
		switch r.Status {
		case Failure:
			totals.Failed++
		case Skipped:
			totals.Skipped++
		default:
			totals.OK++
			r.Status = Success
			renamed[j.Entry] = j.target
		}
		if opt.Report != nil {
			opt.Report(r)
		}
	}
	for _, dir := range []bool{false, true} {
		for _, j := range p.jobs {
			if j.Dir == dir {
				process(j)
			}
		}
	}
	return totals, ctx.Err()
}

func unchanged(path string, st os.FileInfo) bool {
	now, err := os.Lstat(path)
	return err == nil && !reparse(now) && os.SameFile(st, now) && (st.IsDir() || now.Size() == st.Size() && now.ModTime().Equal(st.ModTime()))
}

func (j *job) moveDirectory(ctx context.Context, renamed map[*Entry]string) error {
	if err := checkPath(j.Path); err != nil {
		return err
	}
	if !unchanged(j.Path, j.info) {
		return changed
	}
	list, err := os.ReadDir(j.Path)
	if err != nil {
		return err
	}
	if len(list) != len(j.children) {
		return changed
	}
	expected := map[string]bool{}
	for _, child := range j.children {
		path := child.Path
		if renamed[child] != "" {
			path = renamed[child]
		}
		expected[filepath.Base(path)] = true
	}
	for _, item := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !expected[item.Name()] {
			return changed
		}
		st, err := item.Info()
		if err != nil || reparse(st) {
			return changed
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return moveNew(j.Path, j.target, true)
}

func (j *job) convert(ctx context.Context, k *Key, opt Options) (ret error) {
	if err := checkPath(j.Path); err != nil {
		return err
	}
	if !unchanged(j.Path, j.info) {
		return changed
	}
	in, err := openSource(j.Path)
	if err != nil {
		return fmt.Errorf("无法安全打开源文件（可能只读或占用），已保留：%w", err)
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil || !os.SameFile(st, j.info) || reparse(st) || st.Size() != j.info.Size() || !st.ModTime().Equal(j.info.ModTime()) {
		return changed
	}
	enc := j.Action == Encrypt
	var h header
	if enc {
		h, err = makeHeader(st.Size(), opt.Chunk, filepath.Base(j.target))
		if err != nil {
			return err
		}
	} else {
		h, err = readHeader(in)
		if err != nil || !bytes.Equal(j.head.raw, h.raw) {
			return malformed
		}
	}
	parent := filepath.Dir(j.Path)
	tmp, err := createStage(parent)
	if err != nil {
		return err
	}
	published := false
	initial, err := tmp.Stat()
	defer func() {
		tmp.Close()
		if published {
			return
		}
		// Never unlink another program's replacement at the temporary path.
		now, er := os.Lstat(tmp.Name())
		if errors.Is(er, os.ErrNotExist) {
			return
		}
		if er == nil {
			if initial == nil || !os.SameFile(initial, now) || reparse(now) {
				er = changed
			} else {
				er = os.Remove(tmp.Name())
			}
		}
		if er != nil {
			ret = fmt.Errorf("%v。无法清理暂存文件 %s：%w", ret, tmp.Name(), er)
		}
	}()
	if err != nil {
		return err
	}
	digest := sha256.New()
	if err = h.blocks(ctx, k, enc, in, io.MultiWriter(tmp, digest), opt.Progress); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	encrypted, plain := in, tmp
	if enc {
		encrypted, plain = tmp, in
	}
	if err = verifyPair(ctx, k, encrypted, plain, h); err != nil {
		return fmt.Errorf("落盘校验失败：%w", err)
	}
	staged, err := tmp.Stat()
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = readyStage(tmp); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Publish without replacement. Keep the original until the final name
	// has also been locked, checked for identity, and read back successfully.
	if err = moveNew(tmp.Name(), j.target, false); err != nil {
		return fmt.Errorf("结果改名失败，未覆盖目标：%w", err)
	}
	published = true
	if err = syncParent(parent); err != nil {
		return fmt.Errorf("目录同步失败，源文件和结果均保留：%w", err)
	}
	result, err := openResult(j.target)
	if err != nil {
		return fmt.Errorf("无法复核结果，保留源文件：%w", err)
	}
	defer result.Close()
	final, err := result.Stat()
	if err != nil || !os.SameFile(final, staged) || reparse(final) {
		return errors.New("结果文件已变化，保留源文件")
	}
	if err = checkPublished(ctx, result, staged.Size(), digest.Sum(nil)); err != nil {
		if cleanup := dispose(result); cleanup != nil {
			return fmt.Errorf("%v。源文件保留，无法撤回结果 %s：%w", err, j.target, cleanup)
		}
		if closeErr := result.Close(); closeErr != nil {
			return fmt.Errorf("%v。源文件保留，请核实结果 %s：%w", err, j.target, closeErr)
		}
		return err
	}
	// This is the per-file commit point. Do not interrupt removal mid-operation.
	if err = dispose(in); err != nil {
		return fmt.Errorf("已写入并核验 %s，但未能删除源文件（可能只读），请核对后手动删除：%w", j.target, err)
	}
	if err = in.Close(); err != nil {
		return fmt.Errorf("结果已生成，关闭源文件失败，请核实：%w", err)
	}
	if _, err = os.Lstat(j.Path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("结果已生成，未确认源文件已删除，请核实是否只读或占用")
	}
	return nil
}

func checkPublished(ctx context.Context, result io.Reader, size int64, expected []byte) error {
	hash := sha256.New()
	buf := make([]byte, min(size, defaultChunk))
	defer clear(buf)
	for size > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := buf[:min(size, int64(len(buf)))]
		if _, err := io.ReadFull(result, chunk); err != nil {
			return fmt.Errorf("复核结果失败，保留源文件：%w", err)
		}
		hash.Write(chunk)
		size -= int64(len(chunk))
	}
	if exactEnd(result) != nil || !bytes.Equal(hash.Sum(nil), expected) {
		return errors.New("最终结果校验异常，已保留源文件")
	}
	return ctx.Err()
}
