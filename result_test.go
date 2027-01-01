package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPublishedFailureReport(t *testing.T) {
	for _, tc := range []struct {
		mode     string
		verify   Verification
		withdraw Withdrawal
		want     string
	}{
		{"reopen", UnknownIdentity, NoWithdrawal, "请核实"},
		{"replaced", UnknownIdentity, NoWithdrawal, "请核实"},
		{"digest", VerifyFailed, Withdrawn, "已撤回"},
		{"cancel", VerifyCanceled, Withdrawn, "已撤回"},
		{"cannotWithdraw", VerifyCanceled, WithdrawFailed, "请核实"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			if runtime.GOOS == "windows" && tc.mode == "cannotWithdraw" {
				t.Skip("uses the non-Windows read-only disposal check")
			}
			dir := t.TempDir()
			target := filepath.Join(dir, "恢复.txt")
			f, err := trackStage(os.CreateTemp(dir, ".yinxia-tmp-*"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.WriteString("synthetic"); err != nil {
				t.Fatal(err)
			}
			st, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			if err = f.publish(target); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch tc.mode {
			case "reopen", "replaced":
				if err = os.Rename(target, target+".saved"); err != nil {
					t.Fatal(err)
				}
				if tc.mode == "replaced" {
					sample(t, target, []byte("unrelated"))
				}
			case "cannotWithdraw":
				if err = os.Chmod(target, 0400); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(target, 0600)
				cancel()
			case "cancel":
				cancel()
			}
			r := Result{Path: "input.yinxia", Status: Failure, Plaintext: true, Verification: Unverified, Withdrawal: NoWithdrawal}
			wrong := sha256.Sum256([]byte("different"))
			out, err := r.verifyOutput(ctx, target, st, wrong[:])
			if err == nil || out != nil || !r.Published || r.Target != target || r.Verification != tc.verify || r.Withdrawal != tc.withdraw {
				t.Fatal(r, err)
			}
			if canceledOnly(err) != (tc.mode == "cancel") {
				t.Fatal("cleanup failure hidden by cancellation", err)
			}
			r.Detail = err.Error()
			for _, part := range []string{r.Path, target, "明文结果" + tc.want, string(tc.verify), string(tc.withdraw)} {
				if !strings.Contains(r.line(), part) {
					t.Fatal(part, r.line())
				}
			}
			switch tc.mode {
			case "replaced":
				if string(read(t, target)) != "unrelated" {
					t.Fatal("removed replacement")
				}
			case "cannotWithdraw":
				if string(read(t, target)) != "synthetic" {
					t.Fatal("lost output")
				}
			default:
				if _, e := os.Lstat(target); !errors.Is(e, os.ErrNotExist) {
					t.Fatal(e)
				}
			}
		})
	}
}

func TestFailureBeforePublication(t *testing.T) {
	dir := t.TempDir()
	k := newKey()
	path := sample(t, filepath.Join(dir, "original"), []byte("source"))
	p := prepare(t, scan(t, path), k, Encrypt, nil)
	target := sample(t, p.jobs[0].target, []byte("unrelated"))
	r := run(t, p, k, Options{}, Summary{Failed: 1})[0]
	if r.Published || r.Target != "" || r.Verification != Unverified || r.Withdrawal != NoWithdrawal || !strings.Contains(r.line(), "结果未发布") || string(read(t, target)) != "unrelated" {
		t.Fatal(r)
	}
}

func TestDecryptionKeptAfterSourceRemovalFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows may reject a read-only source before publication")
	}
	dir := t.TempDir()
	k := newKey()
	plain := sample(t, filepath.Join(dir, "恢复.txt"), []byte("sample"))
	auto(t, k, plain, 1, 0)
	encrypted := only(t, dir)
	if err := os.Chmod(encrypted, 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(encrypted, 0600)
	r := run(t, prepare(t, scan(t, encrypted), k, Decrypt, nil), k, Options{}, Summary{Failed: 1})[0]
	if !r.Published || r.Target != plain || !r.Plaintext || r.Verification != Verified || r.Withdrawal != NoWithdrawal || !strings.Contains(r.line(), "明文结果已保留") || !strings.Contains(r.line(), plain) || string(read(t, plain)) != "sample" || len(read(t, encrypted)) == 0 {
		t.Fatal(r)
	}
}
