//go:build windows

package main

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

func TestWindowsUIStructures(t *testing.T) {
	if unsafe.Sizeof(paintStruct{}) != 72 || unsafe.Sizeof(drawItem{}) != 64 || unsafe.Offsetof(drawItem{}.Window) != 24 || unsafe.Sizeof(charFormat{}) != 92 {
		t.Fatal("unexpected amd64 paint or Rich Edit ABI")
	}
}

// Exercise an actual system Rich Edit control without showing a window,
// touching the clipboard or loading any remembered key.
func TestWindowsReportControl(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 700, 300, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal(err)
	}
	a := application{view: view{h: h}}
	defer a.release()
	defer destroy.Call(h)
	a.log = a.resultLog()
	if !a.richLog {
		t.Fatal("Windows Rich Edit 4.1 unavailable")
	}
	moveWindow.Call(a.log, 0, 0, 640, 240, 0)
	a.setFonts(120)
	for _, status := range []Status{Success, Failure, Skipped} {
		set(a.log, "")
		s := Result{Status: status, Path: "合成【失败】.txt", Target: "目标", Detail: "合成错误"}.line()
		a.appendLine(s, status)
		a.appendLine("汇总", "")
		if got := strings.FieldsFunc(get(a.log), func(r rune) bool { return r == '\r' || r == '\n' }); len(got) != 2 || got[0] != s || got[1] != "汇总" {
			t.Fatal("report text changed or missing", got)
		}
		style, _, _ := user.NewProc("GetWindowLongPtrW").Call(a.log, ^uintptr(15))
		if style&readOnly == 0 {
			t.Fatal("editable log")
		}
		for offset, want := range map[uintptr]uintptr{0: resultColor(status), 4: ink} {
			send(a.log, 0xb1, offset, offset+1)
			var cf charFormat
			cf.Size = uint32(unsafe.Sizeof(cf))
			sendMessage.Call(a.log, 0x43a, 1, uintptr(unsafe.Pointer(&cf))) // EM_GETCHARFORMAT
			if cf.Color != uint32(colorRef(want)) {
				t.Errorf("%s at %d: color %06x", status, offset, cf.Color)
			}
		}
	}
	set(a.log, "")
	long := strings.Repeat("路径", 20000)
	a.appendLine(long, "")
	a.appendLine("末行", "")
	if text := get(a.log); !strings.HasPrefix(text, long) || !strings.Contains(text, "末行") {
		t.Fatal("long log truncated")
	}
}
