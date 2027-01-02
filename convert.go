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

func (j *job) conflictDetail() string {
	if j.recoveryGroup != 0 {
		detail := fmt.Sprintf("恢复名冲突（第 %d 组），请分开处理", j.recoveryGroup)
		if j.Action == Decrypt {
			return "已有密文，与本次转换方向不同。" + detail
		}
		return detail
	}
	return "目标重名，未覆盖：" + j.target
}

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
		r := Result{Path: j.Path, Plaintext: !j.Dir && j.Action == Decrypt, Verification: Unverified, Withdrawal: NoWithdrawal}
		var err error
		switch {
		case ctx.Err() != nil:
			r.Status, r.Detail = Skipped, "已取消"
		case j.parentConflict:
			r.Status, r.Detail = Skipped, "所在文件夹重名，保留全部内容"
			if j.problem != nil {
				r.Detail += "。" + j.problem.Error()
			} else if j.hasConflict() {
				r.Detail += "。" + j.conflictDetail()
			}
		case j.problem == errStageName || j.problem == errCipherLikeName || j.problem == errShortMagic:
			r.Status, r.Detail = Skipped, j.problem.Error()
		case j.problem != nil:
			err = j.problem
		case j.hasConflict():
			r.Status, r.Detail = Skipped, j.conflictDetail()
		case blocked[j.Entry]:
			r.Status, r.Detail = Skipped, "内部有失败、冲突或待核实的项目，保留文件夹原名"
		case j.Action != p.action:
			r.Status, r.Detail = Skipped, "与本次转换方向不同"
		case j.Dir:
			err = j.moveDirectory(ctx, renamed)
			if err == nil {
				r.Published, r.Target = true, j.target
				r.RestoredDir = j.Action == Decrypt
			}
		default:
			err = j.convert(ctx, k, opt, &r)
		}
		if canceledOnly(err) {
			r.Status, r.Detail = Skipped, "已取消，源文件保留"
		} else if err != nil {
			r.Status, r.Detail, r.Err = Failure, err.Error(), err
		}
		if r.Status == Failure || j.problem != nil || j.hasConflict() || blocked[j.Entry] {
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

func (j *job) convert(ctx context.Context, k *Key, opt Options, r *Result) (ret error) {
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
		h, err = readMatchingHeader(in, j.head)
		if err != nil {
			return fmt.Errorf("解密前复查密文头失败：%w", err)
		}
	}
	parent := filepath.Dir(j.Path)
	tmp, err := createStage(parent)
	if err != nil {
		return err
	}
	defer tmp.cleanup(&ret)
	digest := sha256.New()
	if err = h.blocks(ctx, k, enc, in, io.MultiWriter(tmp, digest), opt.Progress); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	encrypted, plain := in, tmp.File
	if enc {
		encrypted, plain = tmp.File, in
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
	if err = readyStage(tmp.File); err != nil {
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
	if err = tmp.publish(j.target); err != nil {
		return fmt.Errorf("结果改名失败，未覆盖目标：%w", err)
	}
	result, err := r.verifyOutput(ctx, j.target, staged, digest.Sum(nil))
	if err != nil {
		return err
	}
	defer result.Close()
	// This is the per-file commit point. Do not interrupt removal mid-operation.
	if err = dispose(in); err != nil {
		return fmt.Errorf("未能删除源文件（可能只读），请核对后手动删除：%w", err)
	}
	if err = in.Close(); err != nil {
		return fmt.Errorf("结果已生成，关闭源文件失败，请核实：%w", err)
	}
	if _, err = os.Lstat(j.Path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("结果已生成，未确认源文件已删除，请核实是否只读或占用")
	}
	return nil
}

// On success the caller keeps the verified output locked while deleting the
// source. Without a confirmed identity we never try to withdraw an output.
func (r *Result) verifyOutput(ctx context.Context, target string, staged os.FileInfo, digest []byte) (*os.File, error) {
	r.Published, r.Target = true, target
	if err := syncParent(filepath.Dir(r.Target)); err != nil {
		return nil, fmt.Errorf("目录同步失败，源文件保留：%w", err)
	}
	r.Verification = UnknownIdentity
	result, err := openResult(r.Target)
	if err != nil {
		return nil, fmt.Errorf("无法重开已发布结果，源文件保留：%w", err)
	}
	final, err := result.Stat()
	if err != nil || !os.SameFile(final, staged) || reparse(final) {
		if err == nil {
			err = changed
		}
		return nil, errors.Join(fmt.Errorf("无法确认已发布结果身份，源文件保留：%w", err), result.Close())
	}
	if err = checkPublished(ctx, result, staged.Size(), digest); err == nil {
		r.Verification = Verified
		return result, nil
	}
	r.Verification = VerifyFailed
	if errors.Is(err, context.Canceled) {
		r.Verification = VerifyCanceled
	}
	if cleanup := dispose(result); cleanup != nil {
		r.Withdrawal = WithdrawFailed
		return nil, errors.Join(err, fmt.Errorf("源文件保留，无法撤回结果：%w", cleanup), result.Close())
	}
	r.Withdrawal = WithdrawUnconfirmed
	if closeErr := result.Close(); closeErr != nil {
		return nil, errors.Join(err, fmt.Errorf("源文件保留，关闭结果失败：%w", closeErr))
	}
	if _, e := os.Lstat(r.Target); !errors.Is(e, os.ErrNotExist) {
		if e == nil {
			e = errors.New("结果路径仍存在")
		}
		return nil, errors.Join(err, fmt.Errorf("源文件保留，无法确认撤回：%w", e))
	}
	r.Withdrawal = Withdrawn
	return nil, err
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
		if err := readFull(result, chunk); err != nil {
			return fmt.Errorf("发布后复核失败，已保留源文件：%w", readFailure("读取结果", err))
		}
		hash.Write(chunk)
		size -= int64(len(chunk))
	}
	if err := exactEnd(result); err != nil {
		return fmt.Errorf("发布后复核失败，已保留源文件：%w", err)
	}
	if !bytes.Equal(hash.Sum(nil), expected) {
		return errors.New("发布后复核发现结果摘要不一致，已保留源文件")
	}
	return ctx.Err()
}
