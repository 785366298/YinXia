package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

func (d Direction) verb() string {
	if d == Decrypt {
		return "解密"
	}
	return "加密"
}

func (b *Batch) heading(action Direction) string {
	dirs := b.PlainDirs + b.CipherDirs
	if b.Plain == 0 && b.Cipher == 0 && (dirs == 0 || b.keepDirs) {
		return "没有可转换的项目，请核对下方清单"
	}
	return fmt.Sprintf("本次%s　明文 %d 个　密文 %d 个　文件夹 %d 个", action.verb(), b.Plain, b.Cipher, dirs)
}

type Status string

const (
	Success Status = "成功"
	Failure Status = "失败"
	Skipped Status = "跳过"
)

type Verification string
type Withdrawal string

const (
	Unverified      Verification = "未复核"
	UnknownIdentity Verification = "身份未确认"
	VerifyFailed    Verification = "复核未通过"
	VerifyCanceled  Verification = "复核已取消"
	Verified        Verification = "复核通过"

	NoWithdrawal        Withdrawal = "未撤回"
	Withdrawn           Withdrawal = "已撤回"
	WithdrawFailed      Withdrawal = "撤回失败"
	WithdrawUnconfirmed Withdrawal = "撤回未确认"
)

type Result struct {
	Status               Status
	Path, Target, Detail string
	Err                  error // also preserves prior errors when a directory conflict skips this item
	NotStarted           bool  // cancellation reached this job before processing began
	Published, Plaintext bool
	RestoredDir          bool
	Verification         Verification
	Withdrawal           Withdrawal
}

// A joined error also carries a cleanup failure. It must remain visible and
// count as a failure even if the original operation was canceled.
func canceledOnly(err error) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		if err == context.Canceled {
			return true
		}
	}
	return false
}

func (r Result) line() string {
	line := fmt.Sprintf("【%s】%s", r.Status, r.Path)
	if r.Status == Success {
		name := filepath.Base(r.Target)
		line += "  →  " + name
		if r.Plaintext && (reservedCipherName(name, false) || stageName(name)) {
			line += "　旧版改短名文件，内容已恢复。" + checkRestoredFile
		}
		if r.RestoredDir && (reservedCipherName(name, true) || stageName(name)) {
			line += "　旧版特殊目录名已恢复。请保留副本，核对清单和内容后改用普通目录名。"
			if reservedCipherName(name, true) {
				line += "再次选择时可能出现混拖提示或「名称无效、被改动或密钥不匹配」错误，不代表恢复失败。"
			}
		}
		if r.Detail != "" {
			line += "　" + strings.ReplaceAll(r.Detail, "\n", "。")
		}
		return line
	}
	line += "　" + strings.ReplaceAll(r.Detail, "\n", "。")
	if !r.Published {
		return line + "　本次结果未发布"
	}
	state := "请核实"
	switch {
	case r.Withdrawal == Withdrawn:
		state = "已撤回"
	case r.Verification == Verified && r.Withdrawal == NoWithdrawal:
		state = "已保留"
	}
	kind := "结果"
	if r.Plaintext {
		kind = "明文结果"
	}
	note := string(r.Verification)
	if r.Withdrawal != Withdrawn {
		note += "，" + string(r.Withdrawal)
	}
	return fmt.Sprintf("%s　%s%s（%s）　路径 %s", line, kind, state, note, r.Target)
}
