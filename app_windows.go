//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type application struct {
	view
	queue                            uiQueue
	shutdown                         context.CancelFunc
	workers                          sync.WaitGroup
	key                              *Key
	keyFile                          string
	protect                          Protection
	cancel                           context.CancelFunc
	actions                          []uintptr
	stop, input, output, log, status uintptr
}

var app application

func (a *application) open() {
	dir, err := os.UserConfigDir()
	exe, exeErr := os.Executable()
	if err != nil || exeErr != nil || !filepath.IsAbs(dir) {
		warn(a.h, "无法确定用户配置目录或程序位置，已停止。")
		destroy.Call(a.h)
		return
	}
	a.keyFile = keyPath(dir)
	a.protect = Protection{Exe: exe, KeyDir: filepath.Dir(a.keyFile)}
	a.key, err = loadKey(a.keyFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		if !confirm(a.h, "无法读取本机密钥，可能属于另一位 Windows 用户。\r\n请先确认自己有密钥备份。是否清除无法读取的本机记录？\r\n选「否」将退出，保留记录。") {
			destroy.Call(a.h)
			return
		}
		if err = clearKey(a.keyFile, nil); err != nil {
			warn(a.h, err.Error())
			destroy.Call(a.h)
			return
		}
	}
	if a.key == nil {
		a.welcome()
	} else {
		a.workspace()
	}
	dragAccept.Call(a.h, 1)
	showWindow.Call(a.h, 5)
	user.NewProc("UpdateWindow").Call(a.h)
}

const riskText = "密钥丢失，文件无法找回。记住密钥期间，能使用这台电脑的人可直接解密。"

func (a *application) welcome() {
	a.reset(624, 316)
	a.label("隐匣   YinXia", 32, 24, 390, 48, heading, ink)
	a.label("v"+version+"   ·   仅在本机处理", 396, 28, 210, 40, small, teal)
	a.label("先设置密钥", 32, 88, 552, 28, bold, ink)
	a.label("首次使用可生成新密钥。在另一台电脑上使用，请输入之前保存的那一串。", 32, 120, 575, 30, regular, muted)
	a.button("生成新密钥", idGenerate, 32, 170, 270, 50)
	a.button("输入已有密钥", idInput, 322, 170, 270, 50)
	a.label(riskText, 32, 246, 580, 38, small, amber)
	a.layout(0, true)
}
func (a *application) workspace() {
	a.reset(792, 646)
	a.actions = nil
	a.label("隐匣   YinXia", 24, 12, 199, 44, heading, ink)
	a.label("v"+version, 220, 18, 78, 36, small, muted)
	if a.key != nil {
		a.label("已记住密钥    ·    "+a.key.fingerprint(), 326, 15, 302, 40, bold, teal)
		a.actions = append(a.actions, a.button("清除密钥", idForget, 642, 16, 126, 38))
	} else {
		a.label("未设置密钥", 328, 15, 128, 40, bold, muted)
		a.actions = append(a.actions, a.button("生成新密钥", idGenerate, 476, 16, 138, 38), a.button("输入已有密钥", idInput, 624, 16, 144, 38))
	}
	a.label(riskText, 24, 58, 744, 28, small, amber)
	a.banner("   拖入文件或文件夹，自动加密或解密", 24, 100, 384, 46, bold)
	a.banner("   逐项核验后永久删除源文件，不进回收站。", 24, 146, 384, 39, regular)
	a.actions = append(a.actions, a.button("选择文件", idFiles, 422, 117, 104, 48), a.button("选择文件夹", idFolder, 534, 117, 116, 48))
	a.stop = a.button("取消转换", idCancel, 658, 117, 110, 48)
	enableWindow.Call(a.stop, 0)
	a.label(fmt.Sprintf("原名按 UTF-8 计算，文件最多 %d 字节（含扩展名），文件夹最多 %d 字节。单文件上限 10 GiB。", maxFileName, maxDirName), 24, 192, 744, 30, small, muted)
	a.label("解密文件名", 24, 237, 116, 33, bold, ink)
	a.label("粘贴网盘名称或路径，每行一个", 144, 237, 300, 33, small, muted)
	a.actions = append(a.actions, a.button("解密名称", idDecode, 462, 233, 110, 38))
	a.button("复制结果", idCopy, 580, 233, 104, 38)
	a.button("清除", idReset, 692, 233, 76, 38)
	a.label("加密名", 24, 277, 350, 25, small, teal)
	a.label("原名", 404, 277, 364, 25, small, teal)
	a.input = a.edit("", multiline, 24, 306, 364, 102)
	a.output = a.edit("", multiline|readOnly, 404, 306, 364, 102)
	a.label("转换清单", 24, 423, 112, 36, bold, ink)
	a.status = a.label("等待拖入或选择文件", 144, 423, 624, 36, small, teal)
	a.log = a.edit("", multiline|readOnly, 24, 464, 744, 158)
	a.layout(0, true)
}
func (a *application) setup(generate bool) bool {
	if a.key != nil {
		return true
	}
	k := askKey(generate)
	if k == nil {
		return false
	}
	if err := remember(a.keyFile, k); err != nil {
		k.wipe()
		warn(a.h, err.Error())
		return false
	}
	a.key = k
	a.workspace()
	return true
}
func (a *application) command(id uintptr) {
	if a.cancel != nil && id != idCancel && id != idReset && id != idCopy {
		return
	}
	switch id {
	case idGenerate, idInput:
		a.setup(id == idGenerate)
	case idForget:
		if a.key == nil || !confirm(a.h, "确定清除本机记住的密钥吗？\r\n请先确认你保留了正确的密钥备份。已加密的文件不会改变。") {
			return
		}
		err := clearKey(a.keyFile, a.key)
		a.key = nil
		a.workspace()
		if err != nil {
			warn(a.h, "内存中的密钥已清除，但本机记录删除失败，下次启动可能仍会载入。\r\n"+err.Error())
		}
	case idFiles, idFolder:
		var paths []string
		var err error
		if id == idFiles {
			paths, err = chooseFiles(a.h)
		} else {
			paths, err = chooseFolder(a.h)
		}
		if err != nil {
			warn(a.h, err.Error())
			return
		}
		a.start(paths)
	case idCancel:
		if a.cancel != nil {
			a.cancel()
			enableWindow.Call(a.stop, 0)
			set(a.status, "正在取消，等待当前操作安全结束…")
		}
	case idDecode:
		text := get(a.input)
		if strings.TrimSpace(text) == "" {
			warn(a.h, "请粘贴加密名，每行一个。")
			return
		}
		if !a.setup(false) {
			return
		}
		set(a.input, text)
		set(a.output, a.key.decodeLines(text))
	case idCopy:
		if err := copyText(a.h, get(a.output)); err != nil {
			warn(a.h, "未能复制，请检查结果或剪贴板。")
		}
	case idReset:
		set(a.input, "")
		set(a.output, "")
		focus.Call(a.input)
	}
}
func (a *application) appendLine(s string) {
	send(a.log, 0xb1, ^uintptr(0), ^uintptr(0))
	sendMessage.Call(a.log, 0xc2, 0, uintptr(unsafe.Pointer(wide(s+"\r\n"))))
	send(a.log, 0xb7, 0, 0)
}
func (a *application) busy(on bool) {
	for _, button := range a.actions {
		enableWindow.Call(button, flag(!on))
	}
	enableWindow.Call(a.stop, flag(on))
	dragAccept.Call(a.h, flag(!on))
}
func (a *application) start(paths []string) {
	if a.cancel != nil || len(paths) == 0 || !a.setup(false) {
		return
	}
	if timer, _, err := user.NewProc("SetTimer").Call(a.h, workTimer, 100, 0); timer == 0 {
		warn(a.h, fmt.Sprintf("无法启动界面通知计时器，本批未开始。%v", err))
		return
	}
	ctx, cancel := context.WithCancel(a.queue.window)
	a.cancel = cancel
	a.busy(true)
	set(a.log, "")
	set(a.status, "正在扫描文件与文件夹…")
	h, k, protect := a.h, a.key, a.protect
	a.workers.Go(func() {
		summary, err := processBatch(ctx, &a.queue, h, k, protect, paths)
		a.queue.enqueue(func() {
			user.NewProc("KillTimer").Call(h, workTimer)
			msg := summary
			switch {
			case errors.Is(err, context.Canceled):
				if msg == "" {
					msg = "已取消，未改动文件"
				} else {
					msg = "已取消　" + msg
				}
			case err != nil:
				if msg == "" {
					msg = "未开始转换　" + err.Error()
				} else {
					msg = "转换已停止　" + msg + "　" + err.Error()
				}
			default:
				msg = "已完成　" + msg
			}
			set(a.status, msg)
			a.appendLine(msg)
			cancel()
			a.cancel = nil
			a.busy(false)
		}, false)
	})
}

func wakeUI(h uintptr) error {
	if ok, _, err := postMessage.Call(h, wmWork, 0, 0); ok == 0 {
		switch err {
		case syscall.Errno(1816): // ERROR_NOT_ENOUGH_QUOTA
			return errUIQuota
		case syscall.Errno(1400): // ERROR_INVALID_WINDOW_HANDLE
			return errUIClosed
		default:
			return fmt.Errorf("界面消息投递失败：%w", err)
		}
	}
	return nil
}

func processBatch(ctx context.Context, q *uiQueue, h uintptr, k *Key, protect Protection, paths []string) (string, error) {
	b, err := collect(ctx, paths, protect)
	if err != nil {
		return "", err
	}
	action, mixed := b.choice()
	if mixed {
		if err := q.ask(ctx, func() { action = chooseDirection(b) }); err != nil {
			return "", err
		}
		if action == 0 {
			return "", context.Canceled
		}
	}
	edits := map[string]string{}
	var long []*Entry
	if action == Encrypt {
		long = b.longNames()
	}
	var p *Plan
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if len(long) > 0 {
			var ok bool
			if err := q.ask(ctx, func() { ok = shorten(long, edits) }); err != nil {
				return "", err
			}
			if !ok {
				return "", context.Canceled
			}
		}
		p, err = b.prepare(ctx, k, action, edits)
		if err == nil {
			break
		}
		if len(long) == 0 || ctx.Err() != nil {
			return "", err
		}
		message := err.Error()
		if err := q.ask(ctx, func() { warn(h, message) }); err != nil {
			return "", err
		}
	}
	if len(p.Conflicts) > 0 {
		prompt := p.conflictPrompt()
		var skip bool
		if err := q.ask(ctx, func() { skip = skipConflicts(prompt) }); err != nil {
			return "", err
		}
		if !skip {
			return "", context.Canceled
		}
	}
	verb := "加密"
	if action == Decrypt {
		verb = "解密"
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var uiErr error
	notify := func(fn func()) {
		if err := q.enqueue(fn, false); err != nil && uiErr == nil {
			uiErr = err
			cancel()
		}
	}
	notify(func() {
		app.appendLine(fmt.Sprintf("本次%s　明文 %d 个　密文 %d 个　文件夹 %d 个", verb, b.Plain, b.Cipher, b.PlainDirs+b.CipherDirs))
	})
	var last time.Time
	s, err := p.run(ctx, k, Options{SkipConflicts: true, Progress: func(done, total int64) {
		if time.Since(last) < 180*time.Millisecond {
			return
		}
		last = time.Now()
		msg := fmt.Sprintf("正在%s当前文件　%d%%", verb, done*100/max(1, total))
		if done == total {
			msg = "正在核对落盘结果…"
		}
		notify(func() {
			if ctx.Err() == nil {
				set(app.status, msg)
			}
		})
	}, Report: func(r Result) {
		msg := r.line()
		notify(func() { app.appendLine(msg) })
	}})
	if uiErr != nil {
		return s.String(), uiErr
	}
	return s.String(), err
}
