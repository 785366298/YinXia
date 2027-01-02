//go:build windows

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

func systemDLL(dll string) *syscall.LazyDLL {
	var buf [32768]uint16
	n, _, _ := kernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		panic("Windows 系统目录不可用")
	}
	return syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(buf[:]), dll))
}

var (
	user             = systemDLL("user32.dll")
	gdi              = systemDLL("gdi32.dll")
	shell            = systemDLL("shell32.dll")
	ole              = systemDLL("ole32.dll")
	comdlg           = systemDLL("comdlg32.dll")
	createWindow     = user.NewProc("CreateWindowExW")
	sendMessage      = user.NewProc("SendMessageW")
	postMessage      = user.NewProc("PostMessageW")
	getMessage       = user.NewProc("GetMessageW")
	dispatchMessage  = user.NewProc("DispatchMessageW")
	translateMessage = user.NewProc("TranslateMessage")
	isDialogMessage  = user.NewProc("IsDialogMessageW")
	setText          = user.NewProc("SetWindowTextW")
	getText          = user.NewProc("GetWindowTextW")
	getLength        = user.NewProc("GetWindowTextLengthW")
	showWindow       = user.NewProc("ShowWindow")
	enableWindow     = user.NewProc("EnableWindow")
	destroy          = user.NewProc("DestroyWindow")
	focus            = user.NewProc("SetFocus")
	defWindowProc    = user.NewProc("DefWindowProcW")
	windowRect       = user.NewProc("GetWindowRect")
	clientRect       = user.NewProc("GetClientRect")
	moveWindow       = user.NewProc("MoveWindow")
	setColor         = gdi.NewProc("SetTextColor")
	setBackground    = gdi.NewProc("SetBkColor")
	dpiForWindow     = user.NewProc("GetDpiForWindow")
	dragAccept       = shell.NewProc("DragAcceptFiles")
	dragQuery        = shell.NewProc("DragQueryFileW")
)

const (
	wmDestroy   = 2
	wmClose     = 0x10
	wmCommand   = 0x111
	wmDrop      = 0x233
	wmDPI       = 0x2e0
	wmWork      = 0x8001
	wmTimer     = 0x113
	workTimer   = 1
	wmStatic    = 0x138
	wmEdit      = 0x133
	wmSetFont   = 0x30
	windowStyle = 0x00c00000 | 0x00080000 | 0x00020000 | 0x02000000
	childStyle  = 0x40000000 | 0x10000000
	tabStop     = 0x10000
	readOnly    = 0x800
	multiline   = 4 | 0x40 | 0x200000 | 0x1000
	emLimit     = 0xc5
)

type point struct{ X, Y int32 }
type message struct {
	Hwnd    uintptr
	Msg     uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}
type windowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return new(uint16)
	}
	return p
}
func flag(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}
func send(w, msg, wp, lp uintptr) uintptr {
	r, _, _ := sendMessage.Call(w, msg, wp, lp)
	return r
}
func set(w uintptr, s string) { setText.Call(w, uintptr(unsafe.Pointer(wide(s)))) }
func get(w uintptr) string {
	n, _, _ := getLength.Call(w)
	buf := make([]uint16, n+1)
	getText.Call(w, uintptr(unsafe.Pointer(&buf[0])), n+1)
	defer clear(buf)
	return syscall.UTF16ToString(buf)
}
func box(owner uintptr, text string, style uintptr) uintptr {
	r, _, _ := user.NewProc("MessageBoxW").Call(owner, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide("隐匣 · YinXia"))), style)
	return r
}
func warn(owner uintptr, text string) {
	// MessageBox has no scrolling. Use the same scrollable field as the
	// conflict list for diagnostics containing long paths or many lines.
	if owner != 0 && owner == app.h && dialog == nil &&
		(utf8.RuneCountInString(text) > 80 || strings.Count(text, "\n") >= 3) {
		d := newDialog("隐匣 · YinXia", noticeScreen)
		d.label(formTitle, "提示", heading, amber, white)
		d.edit(items, text, multiline|readOnly)
		d.show(d.button(accept, "确定", idConfirm, surface))
		return
	}
	box(owner, text, 0x30)
}

// Keep MB_DEFBUTTON2 ("No") on the native key safety confirmations.
func confirm(owner uintptr, text string) bool { return box(owner, text, 0x124) == 6 }
func runLoop(h uintptr, modal bool) {
	for {
		var m message
		r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			app.shutdown()
			if modal {
				user.NewProc("PostQuitMessage").Call(0)
			}
			return
		}
		if m.Msg == 0x200 || m.Msg == 0x2a3 { // WM_MOUSEMOVE or WM_MOUSELEAVE
			if v := currentView(h); v != nil {
				v.trackButton(m)
			}
		}
		if !modal && m.Msg == 0x100 && app.screen.workspace() && app.cancel == nil {
			if m.W == 13 && m.Hwnd == app.pathBox {
				if strings.TrimSpace(get(app.pathBox)) != "" {
					app.enterPath()
				}
				continue
			}
			if m.W == 0x2e && m.Hwnd == app.table {
				app.removeSelected()
				continue
			}
		}
		if m.Msg == 0x100 && m.W == 13 && currentView(h).isButton(m.Hwnd) {
			// An owner-drawn BUTTON need not report DLGC_DEFPUSHBUTTON.
			// Route Enter only to the focused button, never to a default action.
			send(m.Hwnd, 0xf5, 0, 0) // BM_CLICK
		} else {
			handled, _, _ := isDialogMessage.Call(h, uintptr(unsafe.Pointer(&m)))
			if handled == 0 {
				translateMessage.Call(uintptr(unsafe.Pointer(&m)))
				dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
			}
		}
		if modal && dialog.closed {
			return
		}
	}
}

func dropPaths(drop uintptr) ([]string, error) {
	defer shell.NewProc("DragFinish").Call(drop)
	n, _, _ := dragQuery.Call(drop, 0xffffffff, 0, 0)
	list := readDrop(int(n), func(i int, buf []uint16) int {
		size, _, _ := dragQuery.Call(drop, uintptr(i), uintptr(unsafe.Pointer(unsafe.SliceData(buf))), uintptr(len(buf)))
		return int(size)
	})
	return list.paths()
}

type openFileName struct {
	Size                   uint32
	Owner, Instance        uintptr
	Filter, Custom         *uint16
	MaxCustom, FilterIndex uint32
	File                   *uint16
	MaxFile                uint32
	FileTitle              *uint16
	MaxFileTitle           uint32
	InitialDir, Title      *uint16
	Flags                  uint32
	Offset, Ext            uint16
	DefaultExt             *uint16
	CustomData, Hook       uintptr
	Template               *uint16
	Reserved               uintptr
	Reserved2, FlagsEx     uint32
}

func chooseFiles(owner uintptr) ([]string, error) {
	buf := make([]uint16, 1<<20)
	of := openFileName{Owner: owner, Title: wide("选择要转换的文件（可多选）"), File: &buf[0], MaxFile: uint32(len(buf)),
		Flags: 0x80000 | 0x1000 | 0x800 | 0x200 | 0x8 | 0x4 | 0x100000} // Explorer, existing, multiselect, no chdir, no link dereference
	of.Size = uint32(unsafe.Sizeof(of))
	ok, _, _ := comdlg.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&of)))
	if ok == 0 {
		code, _, _ := comdlg.NewProc("CommDlgExtendedError").Call()
		if code != 0 {
			return nil, fmt.Errorf("文件选择失败（0x%X），请尝试分批拖入", code)
		}
		return nil, nil
	}
	var parts []string
	for len(buf) > 0 && buf[0] != 0 {
		n := 0
		for n < len(buf) && buf[n] != 0 {
			n++
		}
		parts = append(parts, syscall.UTF16ToString(buf[:n]))
		if n == len(buf) {
			break
		}
		buf = buf[n+1:]
	}
	if len(parts) <= 1 {
		return parts, nil
	}
	for i := 1; i < len(parts); i++ {
		parts[i] = filepath.Join(parts[0], parts[i])
	}
	return parts[1:], nil
}

type browseInfo struct {
	Owner, Root     uintptr
	Display, Title  *uint16
	Flags           uint32
	Callback, Param uintptr
	Image           int32
}

func chooseFolder(owner uintptr) ([]string, error) {
	var display [260]uint16
	b := browseInfo{Owner: owner, Display: &display[0], Title: wide("选择要转换的文件夹（包含子文件夹）"), Flags: 0x1 | 0x40 | 0x10 | 0x200}
	pidl, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&b)))
	if pidl == 0 {
		return nil, nil
	}
	defer ole.NewProc("CoTaskMemFree").Call(pidl)
	buf := make([]uint16, 32768)
	ok, _, _ := shell.NewProc("SHGetPathFromIDListEx").Call(pidl, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	if ok == 0 {
		return nil, errors.New("无法取得本地文件夹路径")
	}
	return []string{syscall.UTF16ToString(buf)}, nil
}

func copyText(owner uintptr, s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("暂无结果可以复制")
	}
	data, err := syscall.UTF16FromString(s)
	if err != nil {
		return err
	}
	defer clear(data)
	ok, _, err := user.NewProc("OpenClipboard").Call(owner)
	if ok == 0 {
		return err
	}
	defer user.NewProc("CloseClipboard").Call()
	size := uintptr(2 * len(data))
	mem, _, err := kernel.NewProc("GlobalAlloc").Call(2, size)
	if mem == 0 {
		return err
	}
	ptr, _, err := kernel.NewProc("GlobalLock").Call(mem)
	if ptr == 0 {
		kernel.NewProc("GlobalFree").Call(mem)
		return err
	}
	kernel.NewProc("RtlMoveMemory").Call(ptr, uintptr(unsafe.Pointer(&data[0])), size)
	runtime.KeepAlive(data)
	kernel.NewProc("GlobalUnlock").Call(mem)
	ok, _, err = user.NewProc("EmptyClipboard").Call()
	if ok != 0 {
		ok, _, err = user.NewProc("SetClipboardData").Call(13, mem)
	}
	if ok == 0 {
		kernel.NewProc("GlobalFree").Call(mem)
		return err
	}
	return nil
}

// A single keyboard-accessible popup preserves multi-file selection and the
// native folder chooser without overloading the path edit or the execute button.
func (a *application) choosePaths() ([]string, error) {
	menu, _, err := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return nil, err
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for _, choice := range []struct {
		id    uintptr
		label string
	}{
		{idFiles, "选择文件（可多选）"}, {idFolder, "选择文件夹"},
	} {
		if ok, _, err := user.NewProc("AppendMenuW").Call(menu, 0, choice.id, uintptr(unsafe.Pointer(wide(choice.label)))); ok == 0 {
			return nil, err
		}
	}
	var r rect
	windowRect.Call(a.picker, uintptr(unsafe.Pointer(&r)))
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x188, uintptr(r.Right), uintptr(r.Bottom), 0, a.h, 0)
	switch id {
	case idFiles:
		return chooseFiles(a.h)
	case idFolder:
		return chooseFolder(a.h)
	}
	return nil, nil
}
