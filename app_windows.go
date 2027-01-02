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
	queue                                   uiQueue
	shutdown                                context.CancelFunc
	workers                                 sync.WaitGroup
	key                                     *Key
	keyFile                                 string
	protect                                 Protection
	cancel                                  context.CancelFunc
	previewCancel                           context.CancelFunc
	scans                                   sync.Mutex
	rows                                    fileRows
	manual                                  Direction
	pathBox, picker, table, runButton       uintptr
	radioEncrypt, radioDecrypt, folderCheck uintptr
	input, output, log, status, keyLabel    uintptr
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

const pathCue = "请选择待处理的路径或拖拽到界面"
const waitingText = "输入路径后按回车加入列表"

func (a *application) workspace() {
	if a.screen.workspace() {
		a.displayKey()
		a.reflow()
		return
	}
	a.reset(mainScreen)
	a.tab = fileTab
	a.pathBox = a.edit(pathInput, "", 0x80)                                        // ES_AUTOHSCROLL
	sendMessage.Call(a.pathBox, 0x1501, 1, uintptr(unsafe.Pointer(wide(pathCue)))) // EM_SETCUEBANNER
	a.picker = a.button(choosePath, "选择路径", idChoosePath, surface)
	a.button(fileTab, "文件列表", idFileTab, white)
	a.button(logTab, "执行日志", idLogTab, white)
	a.button(settingsTab, "设置", idSettingsTab, white)
	a.button(aboutTab, "关于", idAboutTab, white)

	a.button(removeRows, "删除选中", idRemoveRows, white)
	a.button(clearRows, "清空列表", idClearRows, white)
	a.table = a.newTable()
	a.button(copyLog, "复制日志", idCopyLog, white)
	a.button(clearLog, "清空日志", idClearLog, white)
	a.log = a.resultLog()

	a.keyLabel = a.label(keyState, "", small, green, mint)
	a.button(forget, "清除密钥", idForget, white)
	a.button(generate, "生成新密钥", idGenerate, white)
	a.button(enterKey, "输入已有密钥", idInput, white)
	a.displayKey()
	a.label(namesTitle, "解密文件名", bold, ink, white)
	a.label(namesHint, "粘贴名称或路径，每行一个", small, muted, white)
	a.button(decode, "解密名称", idDecode, white)
	a.button(copyNames, "复制结果", idCopy, white)
	a.button(clearNames, "清除", idReset, white)
	a.label(inputTitle, "加密名", small, muted, white)
	a.label(outputTitle, "原名", small, green, white)
	a.input = a.edit(nameInput, "", multiline)
	a.output = a.edit(nameOutput, "", multiline|readOnly)

	a.masthead()
	a.label(aboutStart, "1   拖入文件或文件夹，或在上方输入完整路径后按回车。", regular, ink, white)
	a.label(aboutDirection, "2   核对文件列表和方向。混合明文与密文时，执行前选择一个方向。", regular, ink, white)
	a.label(aboutFolders, "3   文件名随内容一起加密。取消「加密文件夹」可保留各层文件夹名。", regular, ink, white)
	a.label(aboutLog, "4   点「执行」，在「执行日志」查看逐项结果。取消后已完成的操作仍会保留。", regular, ink, white)
	a.label(aboutKey, "请先备份密钥和文件。可在「设置」核对指纹，或粘贴乱码名查看原名。", regular, muted, white)
	a.label(limits, fmt.Sprintf("原名上限（UTF-8）    文件 %d 字节（含扩展名）    文件夹 %d 字节    单文件上限 10 GiB", maxFileName, maxDirName), small, blue, white)

	a.label(deletion, "核验成功后永久删除源文件，不进回收站。", small, amber, surface)
	a.status = a.label(progress, waitingText, small, blue, surface)
	const group = 0x20000
	a.radioEncrypt = a.add(encryptMode, "BUTTON", "加密", idEncrypt, group|tabStop|9, regular, ink, surface)
	a.radioDecrypt = a.add(decryptMode, "BUTTON", "解密", idDecrypt, 9, regular, ink, surface)
	a.syncRadio(Encrypt)
	// The final path must be free until the verified stage is published.
	locked := a.add(fileNames, "BUTTON", "加密文件名（锁定）", idFileNames, group|3, regular, muted, surface)
	send(locked, 0xf1, 1, 0)
	enableWindow.Call(locked, 0)
	a.folderCheck = a.add(folderNames, "BUTTON", "加密文件夹", idFolderNames, tabStop|3, regular, ink, surface)
	send(a.folderCheck, 0xf1, 1, 0)
	a.runButton = a.button(execute, "执行", idExecute, surface)
	a.place(0, 0, nil)
}

func (a *application) displayKey() {
	c := a.widget(a.keyLabel)
	if a.key == nil {
		a.screen = noKeyScreen
		c.fg, c.bg = muted, white
		set(a.keyLabel, "未设置密钥")
	} else {
		a.screen = mainScreen
		c.fg, c.bg = green, mint
		set(a.keyLabel, "已记住密钥  ·  指纹 "+a.key.fingerprint())
	}
}

func (a *application) syncRadio(direction Direction) {
	send(a.radioEncrypt, 0xf1, flag(direction == Encrypt), 0)
	send(a.radioDecrypt, 0xf1, flag(direction == Decrypt), 0)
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
	if id >= idFileTab && id <= idAboutTab {
		a.selectPage(fileTab + part(id-idFileTab))
		return
	}
	if a.cancel != nil && id != idExecute && id != idReset && id != idCopy && id != idCopyLog {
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
		a.stopPreview()
		a.rows = nil
		a.manual = 0
		a.syncRadio(Encrypt)
		for _, h := range []uintptr{a.pathBox, a.input, a.output, a.log} {
			set(h, "")
		}
		set(a.status, waitingText)
		send(a.table, lvmDeleteAll, 0, 0)
		a.workspace()
		if err != nil {
			warn(a.h, "内存中的密钥已清除，但本机记录删除失败，下次启动可能仍会载入。\r\n"+err.Error())
		}
	case idChoosePath:
		paths, err := a.choosePaths()
		if err != nil {
			warn(a.h, err.Error())
			return
		}
		a.addPaths(paths)
	case idRemoveRows:
		a.removeSelected()
	case idClearRows:
		a.rows = nil
		set(a.pathBox, "")
		a.listChanged()
	case idCopyLog, idCopy:
		h := a.output
		if id == idCopyLog {
			h = a.log
		}
		if err := copyText(a.h, get(h)); err != nil {
			warn(a.h, "未能复制，请检查结果或剪贴板。")
		}
	case idClearLog:
		set(a.log, "")
	case idEncrypt, idDecrypt:
		a.manual = Encrypt
		if id == idDecrypt {
			a.manual = Decrypt
		}
		a.syncRadio(a.manual)
	case idFolderNames:
		a.preview()
	case idExecute:
		if a.cancel != nil {
			a.cancel()
			enableWindow.Call(a.runButton, 0)
			set(a.status, "正在取消，等待当前操作安全结束…")
		} else {
			a.start()
		}
	case idDecode:
		text := get(a.input)
		if strings.TrimSpace(text) == "" {
			warn(a.h, "请粘贴加密名，每行一个。")
			return
		}
		if a.setup(false) {
			set(a.output, a.key.decodeLines(text))
		}
	case idReset:
		set(a.input, "")
		set(a.output, "")
		focus.Call(a.input)
	}
}

func (a *application) busy(on bool) {
	for _, c := range a.widgets {
		switch c.part {
		case pathInput, choosePath, removeRows, clearRows, clearLog, forget, generate, enterKey, decode, encryptMode, decryptMode, folderNames:
			enableWindow.Call(c.h, flag(!on))
		}
	}
	label := "执行"
	if on {
		label = "取消转换"
	} else {
		a.batchProgress(0, 0)
	}
	set(a.runButton, label)
	enableWindow.Call(a.runButton, 1)
	dragAccept.Call(a.h, flag(!on))
}

func (a *application) addPaths(paths []string) {
	if len(paths) == 0 || a.cancel != nil {
		return
	}
	if !a.screen.workspace() {
		a.workspace()
	}
	a.rows.add(paths)
	a.listChanged()
}

func (a *application) enterPath() bool {
	path, err := enteredPath(get(a.pathBox))
	if err != nil {
		warn(a.h, err.Error())
		focus.Call(a.pathBox)
		return false
	}
	set(a.pathBox, "")
	a.addPaths([]string{path})
	return true
}

func (a *application) listChanged() {
	a.selectPage(fileTab)
	a.refreshTable()
	a.preview()
}

func (a *application) stopPreview() {
	if a.previewCancel != nil {
		a.previewCancel()
		a.previewCancel = nil
		user.NewProc("KillTimer").Call(a.h, workTimer)
	}
}

func (a *application) collect(ctx context.Context, paths []string, keepDirs bool) (*Batch, error) {
	// A canceled preview may still have a file open for reading. Close all
	// those handles before allowing a real batch to lock its sources.
	a.scans.Lock()
	defer a.scans.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b, err := collect(ctx, paths, a.protect)
	if err == nil {
		b.keepDirs = keepDirs
	}
	return b, err
}

func (a *application) preview() {
	a.stopPreview()
	paths, _ := a.rows.waiting()
	if len(paths) == 0 {
		a.manual = 0
		a.syncRadio(Encrypt)
		set(a.status, waitingText)
		return
	}
	if timer, _, _ := user.NewProc("SetTimer").Call(a.h, workTimer, 100, 0); timer == 0 {
		set(a.status, "将在执行时识别方向")
		return
	}
	ctx, cancel := context.WithCancel(a.queue.window)
	a.previewCancel = cancel
	keepDirs := send(a.folderCheck, 0xf0, 0, 0) == 0
	set(a.status, fmt.Sprintf("待处理 %d 项，正在识别方向…", len(paths)))
	a.workers.Go(func() {
		b, err := a.collect(ctx, paths, keepDirs)
		a.queue.enqueue(func() {
			if ctx.Err() != nil {
				return
			}
			a.stopPreview()
			if err != nil {
				set(a.status, "识别失败，请核对路径")
				return
			}
			d, mixed := b.choice()
			if a.manual == 0 {
				a.syncRadio(d)
			}
			msg := fmt.Sprintf("待处理 %d 项", len(paths))
			if mixed {
				msg += "　明密混合，执行时请选择方向"
			}
			set(a.status, msg)
		}, false)
	})
}

func (a *application) start() {
	if strings.TrimSpace(get(a.pathBox)) != "" && !a.enterPath() {
		return
	}
	paths, indices := a.rows.waiting()
	if len(paths) == 0 {
		a.selectPage(fileTab)
		set(a.status, "没有待处理项，请先加入路径")
		focus.Call(a.pathBox)
		return
	}
	if !a.setup(false) {
		return
	}
	a.stopPreview()
	if timer, _, err := user.NewProc("SetTimer").Call(a.h, workTimer, 100, 0); timer == 0 {
		warn(a.h, fmt.Sprintf("无法启动界面通知计时器，本批未开始。%v", err))
		return
	}
	ctx, cancel := context.WithCancel(a.queue.window)
	a.cancel = cancel
	a.busy(true)
	set(a.status, "正在扫描文件与文件夹…")
	h, k, manual := a.h, a.key, a.manual
	keepDirs := send(a.folderCheck, 0xf0, 0, 0) == 0
	a.workers.Go(func() {
		summary, err := a.processBatch(ctx, k, paths, indices, manual, keepDirs)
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
			if summary != "" {
				a.manual = 0
			}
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

func (a *application) processBatch(ctx context.Context, k *Key, paths []string, indices []int, manual Direction, keepDirs bool) (string, error) {
	q, h := &a.queue, a.h
	b, err := a.collect(ctx, paths, keepDirs)
	if err != nil {
		return "", err
	}
	action, mixed := b.choice()
	if manual != 0 {
		action = manual
	}
	if mixed {
		if err := q.ask(ctx, func() {
			a.syncRadio(action)
			action = chooseDirection(b, action)
			if action != 0 {
				a.manual = action
			}
		}); err != nil {
			return "", err
		}
		if action == 0 {
			return "", context.Canceled
		}
	}
	if err := q.enqueue(func() {
		a.syncRadio(action)
		if ctx.Err() == nil {
			set(a.status, "正在检查名称与目标冲突…")
		}
	}, false); err != nil {
		return "", err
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
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var uiErr error
	notify := func(fn func()) {
		if err := q.enqueue(fn, false); err != nil && uiErr == nil {
			uiErr = err
			cancel()
		}
	}
	tracker := b.trackRows(paths)
	updateRow := func(index int, status Status) {
		i := indices[index]
		notify(func() {
			a.rows[i].status = status
			a.cell(i, 3, string(status))
		})
	}
	total := len(p.jobs)
	notify(func() {
		a.appendLine(b.heading(action), "")
		if keepDirs {
			a.appendLine("保留所有文件夹名，只处理文件。", "")
		}
		a.batchProgress(0, total)
	})
	var last time.Time
	finished := 0
	showProgress := func(detail string) {
		if time.Since(last) < 120*time.Millisecond && finished != total {
			return
		}
		last = time.Now()
		count := finished
		msg := fmt.Sprintf("已处理 %d/%d 项　%s", count, total, detail)
		notify(func() {
			a.batchProgress(count, total)
			if ctx.Err() == nil {
				set(a.status, msg)
			}
		})
	}
	s, err := p.run(runCtx, k, Options{
		SkipConflicts: true,
		StartFile: func(path string) {
			tracker.startFile(path, updateRow)
			showProgress("正在" + action.verb() + "…")
		},
		Progress: func(done, size int64) {
			if done == size {
				showProgress("正在核对落盘结果…")
			} else {
				showProgress(fmt.Sprintf("当前文件%s %d%%", action.verb(), done*100/size))
			}
		},
		Report: func(r Result) {
			msg, status := r.line(), r.Status
			notify(func() { a.appendLine(msg, status) })
			tracker.report(r, updateRow)
			finished++
			showProgress("")
		},
	})
	if uiErr != nil {
		return s.String(), uiErr
	}
	return s.String(), err
}
