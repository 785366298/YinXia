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

func (a *application) masthead() {
	a.label(brand, "隐匣  YinXia", heading, ink, white)
	a.label(release, "v"+version, small, muted, white)
	a.label(risk, riskText, small, amber, cream)
}

func (a *application) welcome() {
	a.reset(welcomeScreen)
	a.masthead()
	a.label(keyState, "仅在本机处理", small, green, white)
	a.label(formTitle, "先设置密钥", heading, ink, white)
	a.label(instructions, "首次使用可生成新密钥。在另一台电脑上使用，请输入之前保存的那一串。", regular, muted, white)
	a.button(generate, "生成新密钥", idGenerate, white)
	a.button(enterKey, "输入已有密钥", idInput, white)
	a.place(0, 0, nil)
}

func (a *application) workspace() {
	keepSize := a.screen.workspace()
	page := mainScreen
	if a.key == nil {
		page = noKeyScreen
	}
	a.reset(page)
	a.actions = nil
	a.masthead()
	if a.key != nil {
		a.label(keyState, "已记住密钥  ·  指纹 "+a.key.fingerprint(), small, green, mint)
		a.actions = append(a.actions, a.button(forget, "清除密钥", idForget, white))
	} else {
		a.label(keyState, "未设置密钥", regular, muted, white)
		a.actions = append(a.actions, a.button(generate, "生成新密钥", idGenerate, white), a.button(enterKey, "输入已有密钥", idInput, white))
	}
	a.label(dropTitle, "把文件或文件夹拖到这里", dropFont, ink, blueTint)
	a.label(dropNote, "自动加密或解密。逐项核验后永久删除源文件，不进回收站。", regular, muted, blueTint)
	a.actions = append(a.actions, a.button(files, "选择文件", idFiles, blueTint), a.button(folder, "选择文件夹", idFolder, blueTint))
	a.stop = a.button(stop, "取消转换", idCancel, blueTint)
	enableWindow.Call(a.stop, 0)
	a.label(limits, fmt.Sprintf("原名按 UTF-8 计算，文件最多 %d 字节（含扩展名），文件夹最多 %d 字节。单文件上限 10 GiB。", maxFileName, maxDirName), small, muted, surface)
	a.label(namesTitle, "解密文件名", bold, ink, white)
	a.label(namesHint, "粘贴网盘名称或路径，每行一个", small, muted, white)
	a.actions = append(a.actions, a.button(decode, "解密名称", idDecode, white))
	a.button(copyNames, "复制结果", idCopy, white)
	a.button(clearNames, "清除", idReset, white)
	a.label(inputTitle, "加密名", small, muted, white)
	a.label(outputTitle, "原名", small, green, white)
	a.input = a.edit(nameInput, "", multiline)
	a.output = a.edit(nameOutput, "", multiline|readOnly)
	a.label(logTitle, "转换清单", bold, ink, white)
	a.status = a.label(progress, "等待拖入或选择文件", small, blue, white)
	a.log = a.resultLog()
	if keepSize {
		a.reflow()
	} else {
		a.place(0, 0, nil)
	}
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
			a.appendLine(msg, "")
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
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var uiErr error
	notify := func(fn func()) {
		if err := q.enqueue(fn, false); err != nil && uiErr == nil {
			uiErr = err
			cancel()
		}
	}
	notify(func() { app.appendLine(b.heading(action), "") })
	var last time.Time
	s, err := p.run(ctx, k, Options{SkipConflicts: true, Progress: func(done, total int64) {
		if time.Since(last) < 180*time.Millisecond {
			return
		}
		last = time.Now()
		msg := fmt.Sprintf("正在%s当前文件　%d%%", action.verb(), done*100/max(1, total))
		if done == total {
			msg = "正在核对落盘结果…"
		}
		notify(func() {
			if ctx.Err() == nil {
				set(app.status, msg)
			}
		})
	}, Report: func(r Result) {
		msg, status := r.line(), r.Status
		notify(func() { app.appendLine(msg, status) })
	}})
	if uiErr != nil {
		return s.String(), uiErr
	}
	return s.String(), err
}
