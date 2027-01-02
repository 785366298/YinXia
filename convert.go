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

const keptDirectory = "按设置保留文件夹名，只处理其中的文件"

type Summary struct{ OK, Failed, Skipped int }

func (s Summary) String() string {
	return fmt.Sprintf("成功 %d 项　失败 %d 项　跳过 %d 项", s.OK, s.Failed, s.Skipped)
}

type Options struct {
	Chunk         int
	SkipConflicts bool
	StartFile     func(string)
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
	restore := p.desktopRestores()
	report := func(r Result) {
		switch r.Status {
		case Failure:
			totals.Failed++
		case Skipped:
			totals.Skipped++
		default:
			totals.OK++
			r.Status = Success
		}
		if opt.Report != nil {
			opt.Report(r)
		}
	}
	process := func(j *job) {
		r := Result{Path: j.Path, Plaintext: !j.Dir && j.Action == Decrypt, Verification: Unverified, Withdrawal: NoWithdrawal}
		var err error
		switch {
		case ctx.Err() != nil:
			r.NotStarted = true
			r.Status, r.Detail = Skipped, "已取消"
		case j.parentConflict:
			r.Status, r.Detail = Skipped, "所在文件夹重名，保留全部内容"
			if j.problem != nil {
				r.Err = j.problem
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
		case j.Dir && p.keepDirs:
			r.Status, r.Detail = Skipped, keptDirectory
		case j.Action != p.action:
			r.Status, r.Detail = Skipped, "与本次转换方向不同"
		case j.Dir:
			d := restore.dirs[j.Entry]
			var target string
			target, err = d.target(j)
			if err == nil {
				err = j.moveDirectory(ctx, target, renamed, restore.files)
				if d != nil && d.name != "" && errors.Is(err, os.ErrExist) {
					// The display name was taken after the final lookup.
					d.reject("同名冲突，未覆盖")
					target = j.target
					err = j.moveDirectory(ctx, target, renamed, restore.files)
				}
			}
			if err == nil {
				r.Published, r.Target = true, target
				r.RestoredDir = j.Action == Decrypt
			} else if d != nil {
				err = fmt.Errorf("文件夹改名失败，保留源密文和已恢复内容：%w", err)
			}
		default:
			hold := restore.files[j.Entry]
			if opt.StartFile != nil {
				opt.StartFile(j.Path)
			}
			err = j.convert(ctx, k, opt, &r, hold)
			if err == nil && hold != nil {
				renamed[j.Entry] = r.Target
				hold.result = r
				return
			}
		}
		if canceledOnly(err) {
			r.Status, r.Detail = Skipped, "已取消，源文件保留"
		} else if err != nil {
			r.Status, r.Detail, r.Err = Failure, err.Error(), err
		}
		if r.Status == Failure || j.problem != nil || j.hasConflict() || blocked[j.Entry] {
			blocked[j.parent] = true
		}
		if r.Published && err == nil {
			renamed[j.Entry] = r.Target
			if j.Dir && restore.dirs[j.Entry] != nil {
				return // Report the actual cleanup outcome with this directory.
			}
		}
		report(r)
	}
	for _, j := range p.jobs {
		if !j.Dir {
			process(j)
		}
	}
	if ctx.Err() == nil {
		restore.planNames(p, blocked)
	}
	for _, j := range p.jobs {
		if j.Dir {
			process(j)
		}
	}
	if len(restore.files) != 0 {
		for _, j := range p.jobs {
			hold := restore.files[j.Entry]
			if hold == nil || !hold.result.Published {
				continue
			}
			r := hold.finish(ctx, k, j, renamed)
			report(r)
			if d := hold.desktop; d != nil && renamed[j.parent] != "" {
				report(Result{Path: j.parent.Path, Target: filepath.Dir(r.Target),
					Published: true, RestoredDir: true, Detail: d.detail(r.Withdrawal == Withdrawn),
					Verification: Unverified, Withdrawal: NoWithdrawal})
			}
		}
	}
	return totals, ctx.Err()
}

func unchanged(path string, st os.FileInfo) bool {
	now, err := os.Lstat(path)
	return err == nil && !reparse(now) && os.SameFile(st, now) && (st.IsDir() || now.Size() == st.Size() && now.ModTime().Equal(st.ModTime()))
}

func (j *job) moveDirectory(ctx context.Context, target string, renamed map[*Entry]string, pending map[*Entry]*pendingRestore) error {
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
	expected := map[string]bool{}
	count := len(j.children)
	for _, child := range j.children {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := child.Path
		if renamed[child] != "" {
			if hold := pending[child]; hold != nil {
				if !unchanged(path, child.info) || !unchanged(renamed[child], hold.info) {
					return changed
				}
				expected[filepath.Base(path)] = true // ciphertext awaiting final verification
				count++
			}
			path = renamed[child]
		}
		expected[filepath.Base(path)] = true
	}
	if len(list) != count || len(expected) != count {
		return changed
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
	return moveNew(j.Path, target, true)
}

func openCheckedSource(path string, info os.FileInfo) (*os.File, error) {
	if err := checkPath(path); err != nil {
		return nil, err
	}
	if !unchanged(path, info) {
		return nil, changed
	}
	in, err := openSource(path)
	if err != nil {
		return nil, fmt.Errorf("无法安全打开源文件（可能只读或占用），已保留：%w", err)
	}
	st, err := in.Stat()
	if err != nil || !os.SameFile(st, info) || reparse(st) || st.Size() != info.Size() || !st.ModTime().Equal(info.ModTime()) {
		in.Close()
		return nil, changed
	}
	return in, nil
}

func (j *job) convert(ctx context.Context, k *Key, opt Options, r *Result, hold *pendingRestore) (ret error) {
	in, err := openCheckedSource(j.Path, j.info)
	if err != nil {
		return err
	}
	defer in.Close()
	enc := j.Action == Encrypt
	var h header
	if enc {
		h, err = makeHeader(j.info.Size(), opt.Chunk, filepath.Base(j.target))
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
	if hold != nil && hold.desktop != nil {
		// Classify the verified bytes while we still hold the exclusive stage.
		if err := hold.desktop.inspect(ctx, io.NewSectionReader(tmp.File, 0, staged.Size())); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = readyStage(tmp.File); err != nil {
		return err
	}
	if hold != nil && hold.desktop.isConfig() {
		// Avoid a visible INI even between publication and directory commit.
		// On cleanup failure we retry and confirm the attributes by handle.
		_ = hideDesktop(tmp.File)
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
	if hold != nil {
		// Windows can finalize the last-write time when the stage handle closes.
		hold.info, err = result.Stat()
		return err
	}
	return removeSource(in, j.Path)
}

func removeSource(in *os.File, path string) error {
	// This is the per-file commit point. Do not interrupt removal mid-operation.
	if err := dispose(in); err != nil {
		return fmt.Errorf("未能删除源文件（可能只读），请核对后手动删除：%w", err)
	}
	if err := in.Close(); err != nil {
		return fmt.Errorf("结果已生成，关闭源文件失败，请核实：%w", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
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
