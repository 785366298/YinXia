//go:build windows

package main

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	className  = "YinXiaMainWindow"
	title      = "隐匣（YinXia）  v" + version
	ink        = 0x402614
	muted      = 0x785f4b
	teal       = 0x665300
	amber      = 0x18468c
	surface    = 0xfbf8f5
	tint       = 0xf2f6dd
	white      = 0xffffff
	regular    = 0
	bold       = 1
	heading    = 2
	small      = 3
	idGenerate = 100 + iota
	idInput
	idForget
	idFiles
	idFolder
	idCancel
	idDecode
	idCopy
	idReset
	idShorts
	idConfirm
	idDismiss
	idCopyKey
)

type widget struct {
	h                     uintptr
	x, y, w, height, font int
	fg, bg                uintptr
}
type view struct {
	h             uintptr
	width, height int
	widgets       []widget
	fonts         [4]uintptr
	scale         int
}

var (
	instance uintptr
	brushes  = map[uintptr]uintptr{}
)

func brush(color uintptr) uintptr {
	if brushes[color] == 0 {
		brushes[color], _, _ = gdi.NewProc("CreateSolidBrush").Call(color)
	}
	return brushes[color]
}
func (v *view) color(dc, control uintptr) uintptr {
	for _, c := range v.widgets {
		if c.h == control {
			setColor.Call(dc, c.fg)
			setBackground.Call(dc, c.bg)
			return brush(c.bg)
		}
	}
	return 0
}
func (v *view) add(class, text string, id, style, ex uintptr, x, y, w, h, font int, fg, bg uintptr) uintptr {
	c, _, e := createWindow.Call(ex, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))), style|childStyle, 0, 0, 1, 1, v.h, id, instance, 0)
	if c == 0 {
		panic(fmt.Sprintf("无法创建控件：%v", e))
	}
	v.widgets = append(v.widgets, widget{c, x, y, w, h, font, fg, bg})
	return c
}
func (v *view) label(text string, x, y, w, h, font int, fg uintptr) uintptr {
	return v.add("STATIC", text, 0, 0x80|0x200, 0, x, y, w, h, font, fg, surface)
}
func (v *view) banner(text string, x, y, w, h, font int) uintptr {
	return v.add("STATIC", text, 0, 0x80|0x200, 0, x, y, w, h, font, teal, tint)
}
func (v *view) button(text string, id uintptr, x, y, w, h int) uintptr {
	return v.add("BUTTON", text, id, tabStop, 0, x, y, w, h, regular, ink, surface)
}
func (v *view) edit(text string, style uintptr, x, y, w, h int) uintptr {
	c := v.add("EDIT", text, 0, style|tabStop, 0x200, x, y, w, h, regular, ink, white)
	send(c, emLimit, 0x7ffffffe, 0)
	send(c, 0xd3, 3, 6|(6<<16)) // EM_SETMARGINS
	return c
}
func (v *view) release() {
	for _, f := range v.fonts {
		if f != 0 {
			gdi.NewProc("DeleteObject").Call(f)
		}
	}
	v.fonts = [4]uintptr{}
}
func (v *view) reset(w, h int) {
	for _, c := range v.widgets {
		destroy.Call(c.h)
	}
	v.widgets = nil
	v.width = w
	v.height = h
	v.release()
}
func (v *view) px(n int) int { return (n*v.scale + 48) / 96 }
func (v *view) layout(owner uintptr, center bool) {
	dpi, _, _ := dpiForWindow.Call(v.h)
	var outer, inner, area rect
	windowRect.Call(v.h, uintptr(unsafe.Pointer(&outer)))
	clientRect.Call(v.h, uintptr(unsafe.Pointer(&inner)))
	extraW := int(outer.Right - outer.Left - inner.Right)
	extraH := int(outer.Bottom - outer.Top - inner.Bottom)
	var mi struct {
		Size          uint32
		Monitor, Work rect
		Flags         uint32
	}
	mi.Size = uint32(unsafe.Sizeof(mi))
	mon, _, _ := user.NewProc("MonitorFromWindow").Call(v.h, 2)
	user.NewProc("GetMonitorInfoW").Call(mon, uintptr(unsafe.Pointer(&mi)))
	area = mi.Work
	availableW, availableH := int(area.Right-area.Left), int(area.Bottom-area.Top)
	v.scale = max(48, min(int(dpi), (availableW-extraW-8)*96/v.width, (availableH-extraH-8)*96/v.height))
	w, h := v.px(v.width)+extraW, v.px(v.height)+extraH
	x, y := int(outer.Left), int(outer.Top)
	if center {
		x, y = int(area.Left)+(availableW-w)/2, int(area.Top)+(availableH-h)/2
		if owner != 0 {
			var r rect
			windowRect.Call(owner, uintptr(unsafe.Pointer(&r)))
			x, y = (int(r.Left+r.Right)-w)/2, (int(r.Top+r.Bottom)-h)/2
		}
	}
	x = max(int(area.Left), min(x, int(area.Right)-w))
	y = max(int(area.Top), min(y, int(area.Bottom)-h))
	moveWindow.Call(v.h, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
	old := v.fonts
	for i, size := range []int{15, 16, 24, 14} {
		weight := 400
		if i == bold || i == heading {
			weight = 600
		}
		v.fonts[i], _, _ = gdi.NewProc("CreateFontW").Call(uintptr(-v.px(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	}
	for _, c := range v.widgets {
		send(c.h, wmSetFont, v.fonts[c.font], 1)
		moveWindow.Call(c.h, uintptr(v.px(c.x)), uintptr(v.px(c.y)), uintptr(v.px(c.x+c.w)-v.px(c.x)), uintptr(v.px(c.y+c.height)-v.px(c.y)), 1)
	}
	for _, f := range old {
		if f != 0 {
			gdi.NewProc("DeleteObject").Call(f)
		}
	}
	user.NewProc("InvalidateRect").Call(v.h, 0, 1)
}
func newWindow(caption string, owner uintptr) uintptr {
	style := uintptr(windowStyle)
	if owner != 0 {
		style &^= 0x20000
	}
	x, y := uintptr(0x80000000), uintptr(0x80000000)
	if owner != 0 {
		var r rect
		windowRect.Call(owner, uintptr(unsafe.Pointer(&r)))
		x, y = uintptr(r.Left), uintptr(r.Top)
	}
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(wide(className))), uintptr(unsafe.Pointer(wide(caption))), style, x, y, 540, 320, owner, 0, instance, 0)
	if h == 0 {
		panic(fmt.Sprintf("无法创建窗口：%v", err))
	}
	return h
}

func windowProc(h, msg, wp, lp uintptr) uintptr {
	if dialog != nil && dialog.h == h {
		switch msg {
		case wmStatic, wmEdit:
			return dialog.color(wp, lp)
		case wmCommand:
			dialog.command(wp&0xffff, wp>>16)
			return 0
		case wmClose:
			dialog.close(false)
			return 0
		case wmDPI:
			dialog.layout(app.h, false)
			return 0
		}
	} else if app.h == h {
		switch msg {
		case wmStatic, wmEdit:
			return app.color(wp, lp)
		case wmDrop:
			paths, err := dropPaths(wp)
			if dialog == nil && app.cancel == nil {
				if err != nil {
					warn(h, err.Error())
					return 0
				}
				app.start(paths)
			}
			return 0
		case wmCommand:
			if wp>>16 == 0 && dialog == nil {
				app.command(wp & 0xffff)
			}
			return 0
		case wmWork, wmTimer:
			if msg == wmWork || wp == workTimer {
				app.queue.drain()
			}
			return 0
		case wmDPI:
			if app.width > 0 {
				app.layout(0, false)
			}
			return 0
		case wmClose:
			if app.cancel != nil {
				warn(h, "转换仍在进行。请先点「取消转换」，等当前文件处理结束后再关闭。")
				return 0
			}
			if dialog == nil {
				destroy.Call(h)
			}
			return 0
		case wmDestroy:
			app.shutdown()
			user.NewProc("PostQuitMessage").Call(0)
			return 0
		}
	}
	r, _, _ := defWindowProc.Call(h, msg, wp, lp)
	return r
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		app.key.wipe()
		if r := recover(); r != nil {
			warn(0, "界面无法继续运行，请检查系统环境。未完成的转换请核对源文件与暂存文件。")
		}
	}()
	// Keep clearing a remembered key effective across windows in this session.
	lock, _, lockErr := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(wide(`Local\YinXia.Main.v1`))))
	if lock == 0 {
		warn(0, "无法检查隐匣运行状态。")
		return
	}
	defer syscall.CloseHandle(syscall.Handle(lock))
	if lockErr == syscall.ERROR_ALREADY_EXISTS {
		warn(0, "隐匣已经打开，请使用现有窗口。")
		return
	}
	init, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if int32(init) >= 0 {
		defer ole.NewProc("CoUninitialize").Call()
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	wc := windowClass{Style: 3, Proc: syscall.NewCallback(windowProc), Instance: instance, Background: brush(surface), Name: wide(className)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.Cursor, _, _ = user.NewProc("LoadCursorW").Call(0, 32512)
	wc.Icon, _, _ = user.NewProc("LoadIconW").Call(instance, 2)
	wc.SmallIcon = wc.Icon
	if r, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		warn(0, "窗口注册失败。")
		return
	}
	app.queue.window, app.shutdown = context.WithCancel(context.Background())
	defer func() {
		app.shutdown()
		app.workers.Wait()
	}()
	app.h = newWindow(title, 0)
	app.queue.wake = func() error { return wakeUI(app.h) }
	app.open()
	runLoop(app.h, false)
	app.release()
	for _, b := range brushes {
		gdi.NewProc("DeleteObject").Call(b)
	}
}
