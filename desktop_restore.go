package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Only names from this decryption plan qualify. Never probe for an existing
// desktop.ini in a directory, or rename the parent of a selected single file.
type desktopRestore struct {
	dirs  map[*Entry]*desktopName
	files map[*Entry]*pendingRestore
}

// When an ancestor needs a display name, both the verified output and the
// ciphertext must survive until all enclosing directories have moved.
type pendingRestore struct {
	desktop *desktopName // only on the restored INI itself
	info    os.FileInfo
	result  Result
}

func (p *Plan) desktopRestores() desktopRestore {
	var restore desktopRestore
	if p.action != Decrypt {
		return restore
	}
	eligible := func(j *job) bool {
		return j.Action == Decrypt && j.problem == nil && !j.hasConflict() && !j.parentConflict
	}
	restore.dirs = make(map[*Entry]*desktopName)
	ini := make(map[*Entry]*desktopName)
	for _, j := range p.jobs {
		if eligible(j) && !j.Dir && j.parent != nil && j.parent.Action == Decrypt && strings.EqualFold(filepath.Base(j.target), desktopFile) {
			d := new(desktopName)
			ini[j.Entry], restore.dirs[j.parent] = d, d
		}
	}
	if len(ini) == 0 {
		return restore
	}
	restore.files = make(map[*Entry]*pendingRestore)
	affected := map[*Entry]bool{}
	for i := len(p.jobs) - 1; i >= 0; i-- {
		j := p.jobs[i]
		if j.Dir {
			affected[j.Entry] = affected[j.parent] || restore.dirs[j.Entry] != nil
		} else if affected[j.parent] && eligible(j) {
			restore.files[j.Entry] = &pendingRestore{desktop: ini[j.Entry]}
		}
	}
	return restore
}

// Reserve every original recovery target first, including siblings not yet
// moved. If several proposed display names collide, reject the entire group.
func (restore desktopRestore) planNames(p *Plan, blocked map[*Entry]bool) {
	if len(restore.files) == 0 {
		return
	}
	original, proposed := nameIndex{}, nameIndex{}
	for _, j := range p.jobs {
		if j.target != "" {
			original.reserve(j, filepath.Base(j.target))
		}
	}
	for _, j := range p.jobs {
		d := restore.dirs[j.Entry]
		if d == nil || j.problem != nil || blocked[j.Entry] {
			continue
		}
		d.propose(filepath.Base(j.target), resolveDesktopResource)
		if d.name == "" {
			continue
		}
		if other := original.lookup(j, j.nameKey(d.name)); other != nil && other != j {
			d.reject("与同批恢复名冲突")
		} else if first := proposed.reserve(j, d.name); first != nil {
			d.reject("同批显示名冲突")
			restore.dirs[first.Entry].reject("同批显示名冲突")
		}
	}
}

func (d *desktopName) target(j *job) (string, error) {
	if d == nil || d.name == "" {
		return j.target, nil
	}
	path := sibling(j.Path, d.name)
	// Re-read the directory at commit, including case variants and 8.3 aliases.
	existing, err := (directoryIndex{}).lookup(path)
	if err != nil {
		return "", fmt.Errorf("无法检查显示名冲突：%w", err)
	}
	if existing != 0 {
		d.reject("与已有文件或文件夹同名冲突，未覆盖")
		return j.target, nil
	}
	return path, nil
}

func (f *pendingRestore) remember(ctx context.Context, out *os.File) error {
	// Windows can finalize the last-write time when the stage handle closes.
	info, err := out.Stat()
	if err != nil {
		return err
	}
	f.info = info
	if f.desktop == nil {
		return nil
	}
	name, err := readDesktopName(ctx, io.NewSectionReader(out, 0, info.Size()))
	if errors.Is(err, errDesktopEncoding) || errors.Is(err, errDesktopLine) || errors.Is(err, errDesktopEmpty) {
		f.desktop.reject(err.Error())
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取 desktop.ini 失败，已保留源密文：%w", err)
	}
	f.desktop.name = name
	return nil
}

// Rebuild paths from the leaf spellings that actually moved, including a
// mixture of restored children and unchanged ancestors after a failure.
func restoredPath(e *Entry, renamed map[*Entry]string) (string, bool) {
	var parts []string
	complete := true
	for ; e != nil; e = e.parent {
		path := renamed[e]
		if path == "" {
			path = e.Path
			if e.Action == Decrypt {
				complete = false
			}
		}
		if e.parent != nil {
			path = filepath.Base(path)
		}
		parts = append(parts, path)
	}
	slices.Reverse(parts)
	return filepath.Join(parts...), complete
}

func (f *pendingRestore) finish(ctx context.Context, k *Key, j *job, renamed map[*Entry]string) Result {
	r := f.result
	dir, complete := restoredPath(j.parent, renamed)
	src := filepath.Join(dir, filepath.Base(j.Path))
	r.Target = filepath.Join(dir, filepath.Base(j.target))
	var err error
	if !complete {
		err = errors.New("文件夹未能完成改名，已保留源密文和已恢复内容")
	} else {
		err = f.commit(ctx, k, j, dir, src, &r)
	}
	if err != nil {
		r.Status, r.Err = Failure, err
		if r.Withdrawal == NoWithdrawal && r.Verification == Verified && !unchanged(r.Target, f.info) {
			r.Verification = UnknownIdentity
		}
		if ctx.Err() != nil && (canceledOnly(err) || !complete) {
			r.Status = Skipped
			r.Detail = "已取消，源密文保留。"
		}
		if !canceledOnly(err) {
			r.Detail += err.Error() + "。"
		}
		r.Detail += "请核对源密文路径 " + src
		if f.desktop != nil && r.Withdrawal != Withdrawn {
			if hideErr := ensureDesktopHidden(r.Target, f.info); hideErr != nil {
				r.Detail += "。desktop.ini 未确认删除，无法确认隐藏和系统属性：" + hideErr.Error()
			} else {
				r.Detail += "。desktop.ini 未删除，已设置隐藏和系统属性"
			}
		}
	} else if f.desktop != nil {
		r.Detail = "已删除整个 desktop.ini"
	}
	return r
}

// No file handles remain open while moving directories. Lock both files again,
// check their identities, and re-authenticate against the relocated plaintext
// before deleting either. Never remove a replacement by its path.
func (f *pendingRestore) commit(ctx context.Context, k *Key, j *job, dir, src string, r *Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !unchanged(dir, j.parent.info) {
		return changed
	}
	in, err := openCheckedSource(src, j.info)
	if err != nil {
		return fmt.Errorf("改名后无法核对源密文，未删源：%w", err)
	}
	defer in.Close()
	r.Verification = UnknownIdentity
	out, err := openCheckedSource(r.Target, f.info)
	if err != nil {
		return fmt.Errorf("改名后无法确认结果身份，保留源密文：%w", err)
	}
	defer out.Close()
	r.Verification = VerifyFailed
	if err := verifyPair(ctx, k, in, out, j.head); err != nil {
		return fmt.Errorf("改名后复核失败，保留源密文：%w", err)
	}
	r.Verification = Verified
	if err := syncParent(dir); err != nil {
		return fmt.Errorf("目录同步失败，保留源密文：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.desktop != nil {
		if err := dispose(out); err != nil {
			return fmt.Errorf("删除 desktop.ini 失败，保留源密文：%w", err)
		}
		r.Withdrawal = WithdrawUnconfirmed
		if err := out.Close(); err != nil {
			return fmt.Errorf("关闭 desktop.ini 失败，保留源密文：%w", err)
		}
		if _, err := os.Lstat(r.Target); !errors.Is(err, os.ErrNotExist) {
			return errors.New("未能确认 desktop.ini 已删除，保留源密文")
		}
		r.Withdrawal = Withdrawn
	}
	return removeSource(in, src)
}
