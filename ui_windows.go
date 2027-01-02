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
	className = "YinXiaMainWindow"
	title     = "隐匣（YinXia）  v" + version
)

// Preserve the existing WM_COMMAND IDs independently of the palette.
const (
	idGenerate = 113 + iota
	idInput
	idForget
	idFiles
	idFolder
	idExecute
	idDecode
	idCopy
	idReset
	idShorts
	idConfirm
	idDismiss
	idCopyKey
	idChoosePath
	idFileTab
	idLogTab
	idSettingsTab
	idAboutTab
	idRemoveRows
	idClearRows
	idCopyLog
	idClearLog
	idEncrypt
	idDecrypt
	idFileNames
	idFolderNames
	idTable
)

type widget struct {
	h      uintptr
	part   part
	font   int
	fg, bg uintptr
	button bool
}

type view struct {
	h                     uintptr
	screen                screen
	tab                   part
	rowImages             uintptr
	finished, total       int
	widgets               []widget
	fonts                 [len(fontSizes)]uintptr
	scale, preferredScale int
	minW, minH            int
	boxes                 layout
	placing               bool
	richLog               bool
	hot                   uintptr
}

var (
	instance, appIcon uintptr
	brushes           = map[uintptr]uintptr{}
	invalidate        = user.NewProc("InvalidateRect")
	deleteObject      = gdi.NewProc("DeleteObject")
	moveMemory        = kernel.NewProc("RtlMoveMemory")
)

func brush(rgb uintptr) uintptr {
	if brushes[rgb] == 0 {
		brushes[rgb], _, _ = gdi.NewProc("CreateSolidBrush").Call(colorRef(rgb))
	}
	return brushes[rgb]
}
func (v *view) widget(h uintptr) *widget {
	for i := range v.widgets {
		if v.widgets[i].h == h {
			return &v.widgets[i]
		}
	}
	return nil
}
func (v *view) color(dc, control uintptr) uintptr {
	if c := v.widget(control); c != nil {
		setColor.Call(dc, colorRef(c.fg))
		setBackground.Call(dc, colorRef(c.bg))
		return brush(c.bg)
	}
	return 0
}

func (v *view) add(p part, class, text string, id, style uintptr, font int, fg, bg uintptr) uintptr {
	c, _, e := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))), style|childStyle, 0, 0, 1, 1, v.h, id, instance, 0)
	if c == 0 {
		panic(fmt.Sprintf("无法创建控件：%v", e))
	}
	v.widgets = append(v.widgets, widget{c, p, font, fg, bg, class == "BUTTON"})
	return c
}

func (v *view) label(p part, text string, font int, fg, bg uintptr) uintptr {
	style := uintptr(0x80 | 0x200) // SS_NOPREFIX | SS_CENTERIMAGE
	switch p {
	case keyState:
		if v.screen == welcomeScreen {
			style |= 2 // SS_RIGHT
		}
	case progress:
		// The complete final status is also appended to the scrolling log.
		style |= 2 | 0x4000 // SS_RIGHT | SS_ENDELLIPSIS
	case formTitle, instructions:
		if v.screen == welcomeScreen {
			style |= 1
		}
	}
	return v.add(p, "STATIC", text, 0, style, font, fg, bg)
}
func (v *view) button(p part, text string, id, bg uintptr) uintptr {
	font := buttonFont
	if p == execute {
		font = actionFont
	}
	return v.add(p, "BUTTON", text, id, tabStop|0x0b, font, ink, bg) // BS_OWNERDRAW
}
func (v *view) edit(p part, text string, style uintptr) uintptr {
	font, bg := regular, uintptr(white)
	switch p {
	case nameOutput, currentPath:
		bg = surface
	case keyText:
		font = keyFont
	}
	c := v.add(p, "EDIT", "", 0, style|tabStop, font, ink, bg)
	send(c, emLimit, 0x7ffffffe, 0)
	if text != "" {
		set(c, text)
	}
	return c
}
func (v *view) release() {
	v.releaseImages()
	for i, f := range v.fonts {
		if f != 0 {
			deleteObject.Call(f)
			v.fonts[i] = 0
		}
	}
}
func (v *view) reset(s screen) {
	for _, c := range v.widgets {
		destroy.Call(c.h)
	}
	v.releaseImages()
	v.widgets = nil
	v.boxes = nil
	v.screen = s
	v.richLog = false
	v.hot = 0
}

func (v *view) px(n int) int { return pixels(n, v.scale) }

func (v *view) setFonts(scale int) {
	old := v.fonts
	v.scale = scale
	for i, size := range fontSizes {
		weight := 400
		switch i {
		case bold, heading, actionFont, buttonFont:
			weight = 600
		}
		v.fonts[i], _, _ = gdi.NewProc("CreateFontW").Call(uintptr(-v.px(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	}
	for _, c := range v.widgets {
		send(c.h, wmSetFont, v.fonts[c.font], 0)
		if c.part == fileTable {
			v.tableRowHeight(c.h)
		}
		if c.part == items && v.screen == shortenScreen {
			// Reserve horizontal scrolling for the number, limit and longest
			// possible Windows path component, including wide characters.
			send(c.h, 0x194, uintptr(v.px(320*fontSizes[regular])), 0)
		}
	}
	for _, f := range old {
		if f != 0 {
			deleteObject.Call(f)
		}
	}
}

func (v *view) visible(p part) bool {
	return v.boxes.visible(v.screen, v.tab, p)
}

func (v *view) batchProgress(finished, total int) {
	v.finished, v.total = finished, total
	r := v.boxes[progressTrack].scaled(v.scale).rect()
	invalidate.Call(v.h, uintptr(unsafe.Pointer(&r)), 0)
}

func (v *view) reflow() {
	var r rect
	clientRect.Call(v.h, uintptr(unsafe.Pointer(&r)))
	if r.Right <= 0 || r.Bottom <= 0 || v.preferredScale == 0 {
		return
	}
	// Snapping and monitor changes can temporarily constrain the client
	// beyond the minimum track size. Fit the actual client in that case.
	scale, _, _ := v.screen.fit(v.preferredScale, int(r.Right), int(r.Bottom))
	if scale != v.scale || v.boxes == nil {
		v.setFonts(scale)
	}
	w := (int(r.Right)*96 + v.scale/2) / v.scale
	h := (int(r.Bottom)*96 + v.scale/2) / v.scale
	v.boxes = v.screen.arrange(w, h)
	for _, c := range v.widgets {
		if !v.visible(c.part) {
			showWindow.Call(c.h, 0)
			continue
		}
		b := v.boxes[c.part]
		if framed(c.part) {
			b = b.inset(8, 7)
			if c.part == pathInput {
				b = v.boxes[c.part].inset(14, 11)
			} else if c.part == shortInput {
				b = v.boxes[c.part].inset(8, 12)
			}
		}
		b = b.scaled(v.scale)
		moveWindow.Call(c.h, uintptr(b.x), uintptr(b.y), uintptr(b.w), uintptr(b.h), 0)
		if c.part == fileTable {
			v.tableWidths(c.h)
		}
		showWindow.Call(c.h, 8) // SW_SHOWNA
	}
	// Redraw all controls together, including native scrollbars.
	user.NewProc("RedrawWindow").Call(v.h, 0, 0, 0x485) // FRAME | ALLCHILDREN | ERASE | INVALIDATE
}

// place runs on first display and WM_DPICHANGED. Ordinary resizes only reflow
// existing controls, preserving selections, contents and the current batch.
func (v *view) place(owner uintptr, dpi int, suggested *rect) {
	v.placing = true
	defer func() { v.placing = false }()
	if dpi == 0 {
		d, _, _ := dpiForWindow.Call(v.h)
		dpi = max(96, int(d))
	}
	var area struct {
		Size          uint32
		Monitor, Work rect
		Flags         uint32
	}
	area.Size = uint32(unsafe.Sizeof(area))
	anchor := v.h
	if owner != 0 {
		anchor = owner
	}
	mon, _, _ := user.NewProc("MonitorFromWindow").Call(anchor, 2)
	if suggested != nil {
		mon, _, _ = user.NewProc("MonitorFromRect").Call(uintptr(unsafe.Pointer(suggested)), 2)
	}
	user.NewProc("GetMonitorInfoW").Call(mon, uintptr(unsafe.Pointer(&area)))
	r := area.Work
	aw, ah := int(r.Right-r.Left), int(r.Bottom-r.Top)
	style := uintptr(windowStyle)
	if owner != 0 {
		style &^= 0x20000
	} else if v.screen.workspace() {
		style |= 0x40000 | 0x10000 // WS_THICKFRAME | WS_MAXIMIZEBOX
	}
	var frame rect
	user.NewProc("AdjustWindowRectExForDpi").Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0, uintptr(dpi))
	dw, dh := int(frame.Right-frame.Left), int(frame.Bottom-frame.Top)
	scale, w, h := v.screen.fit(dpi, aw-dw-4, ah-dh-4)
	w, h = w+dw, h+dh
	mw, mh := v.screen.minimum()
	v.minW, v.minH = pixels(mw, scale)+dw, pixels(mh, scale)+dh
	x, y := int(r.Left)+(aw-w)/2, int(r.Top)+(ah-h)/2
	if owner != 0 {
		var parent rect
		windowRect.Call(owner, uintptr(unsafe.Pointer(&parent)))
		x, y = (int(parent.Left+parent.Right)-w)/2, (int(parent.Top+parent.Bottom)-h)/2
	}
	if suggested != nil {
		x, y = int(suggested.Left), int(suggested.Top)
		if v.screen.workspace() {
			w = max(v.minW, min(aw, int(suggested.Right-suggested.Left)))
			h = max(v.minH, min(ah, int(suggested.Bottom-suggested.Top)))
		}
	}
	x = max(int(r.Left), min(x, int(r.Right)-w))
	y = max(int(r.Top), min(y, int(r.Bottom)-h))
	if v.screen.workspace() && suggested == nil {
		current, _, _ := user.NewProc("GetWindowLongPtrW").Call(v.h, ^uintptr(15))
		user.NewProc("SetWindowLongPtrW").Call(v.h, ^uintptr(15), current|style) // GWL_STYLE
	}
	user.NewProc("SetWindowPos").Call(v.h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x34) // FRAMECHANGED | NOACTIVATE | NOZORDER
	v.preferredScale = scale
	v.reflow()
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

func currentView(h uintptr) *view {
	if dialog != nil && h == dialog.h {
		return &dialog.view
	}
	if h == app.h {
		return &app.view
	}
	return nil
}

func windowProc(h, msg, wp, lp uintptr) uintptr {
	v := currentView(h)
	if v != nil && v.screen != 0 {
		switch msg {
		case wmCommand:
			if event := wp >> 16; event == 0x100 || event == 0x200 || event == 4 || event == 5 {
				invalidate.Call(h, 0, 0) // Edit or list box gained or lost focus.
			}
		case wmStatic, wmEdit, 0x134, 0x135: // also WM_CTLCOLORLISTBOX
			return v.color(wp, lp)
		case 0x14: // WM_ERASEBKGND
			return 1
		case 0xf: // WM_PAINT
			v.paint()
			return 0
		case 0x2b: // WM_DRAWITEM
			return v.drawButton(lp)
		case 0x24: // WM_GETMINMAXINFO
			if v.minW > 0 {
				var info struct{ Reserved, MaxSize, MaxPosition, MinTrack, MaxTrack point }
				moveMemory.Call(uintptr(unsafe.Pointer(&info)), lp, unsafe.Sizeof(info))
				info.MinTrack = point{int32(v.minW), int32(v.minH)}
				moveMemory.Call(lp, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
				return 0
			}
		case 5: // WM_SIZE, except SIZE_MINIMIZED
			if wp != 1 && !v.placing {
				v.reflow()
			}
			return 0
		case wmDPI:
			if !v.placing {
				var suggested rect
				moveMemory.Call(uintptr(unsafe.Pointer(&suggested)), lp, unsafe.Sizeof(suggested))
				var owner uintptr
				if h != app.h {
					owner = app.h
				}
				v.place(owner, int(wp&0xffff), &suggested)
			}
			return 0
		}
	}
	if dialog != nil && dialog.h == h {
		switch msg {
		case wmCommand:
			dialog.command(wp&0xffff, wp>>16)
			return 0
		case wmClose:
			dialog.close(false)
			return 0
		}
	} else if app.h == h {
		switch msg {
		case 0x4e: // WM_NOTIFY
			if lp != 0 && app.table != 0 {
				if result, handled := app.tableNotify(lp); handled {
					return result
				}
			}
		case wmDrop:
			paths, err := dropPaths(wp)
			if dialog == nil && app.cancel == nil {
				if err != nil {
					warn(h, err.Error())
					return 0
				}
				app.addPaths(paths)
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
	initLists()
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
	appIcon = wc.Icon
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
