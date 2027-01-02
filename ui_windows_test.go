//go:build windows

package main

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"
)

func TestWindowsUIStructures(t *testing.T) {
	if unsafe.Sizeof(paintStruct{}) != 72 || unsafe.Sizeof(drawItem{}) != 64 || unsafe.Offsetof(drawItem{}.Window) != 24 || unsafe.Sizeof(charFormat{}) != 92 {
		t.Fatal("unexpected amd64 paint or Rich Edit ABI")
	}
	if unsafe.Sizeof(listItem{}) != 88 || unsafe.Offsetof(listItem{}.text) != 24 ||
		unsafe.Sizeof(listColumn{}) != 56 || unsafe.Offsetof(listColumn{}.text) != 16 ||
		unsafe.Sizeof(notifyHeader{}) != 24 || unsafe.Offsetof(customDraw{}.dc) != 32 ||
		unsafe.Offsetof(listDraw{}.text) != 80 || unsafe.Offsetof(listDraw{}.sub) != 88 {
		t.Fatal("unexpected amd64 ListView ABI")
	}
}

// Keep the parent hidden. Use only synthetic paths and an in-memory key, and
// drive the same controls, worker callbacks and queue as the interactive UI.
func newTestWorkspace(t *testing.T) (*application, func()) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	initLists()
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, windowStyle, 0, 0, 900, 640, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal(err)
	}
	a := application{view: view{h: h}, key: newKey()}
	a.queue.window, a.shutdown = context.WithCancel(t.Context())
	a.queue.wake = func() error { return nil }
	t.Cleanup(func() {
		a.shutdown()
		a.workers.Wait()
		destroy.Call(h)
		a.release()
		a.key.wipe()
	})
	a.workspace()
	flush := func() {
		a.workers.Wait()
		a.queue.drain()
	}
	return &a, flush
}

func TestWindowsWorkspace(t *testing.T) {
	a, flush := newTestWorkspace(t)
	checked := func(h uintptr) bool { return send(h, 0xf0, 0, 0) == 1 }
	enabled := func(h uintptr) bool {
		on, _, _ := user.NewProc("IsWindowEnabled").Call(h)
		return on != 0
	}
	locked, _, _ := user.NewProc("GetDlgItem").Call(a.h, idFileNames)
	if !checked(locked) || enabled(locked) || !checked(a.folderCheck) || !enabled(a.folderCheck) ||
		!checked(a.radioEncrypt) || checked(a.radioDecrypt) || !strings.Contains(get(a.keyLabel), a.key.fingerprint()) {
		t.Fatal("incorrect initial controls")
	}
	for _, id := range []uintptr{idSettingsTab, idLogTab, idAboutTab, idFileTab} {
		a.command(id)
		for _, c := range a.widgets {
			style, _, _ := user.NewProc("GetWindowLongPtrW").Call(c.h, ^uintptr(15))
			if (style&0x10000000 != 0) != a.visible(c.part) {
				t.Fatalf("tab %d unexpected control visibility %d", id, c.part)
			}
		}
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "目录")
	plain := sample(t, filepath.Join(root, "报告.txt"), []byte("合成样本"))
	other := sample(t, filepath.Join(dir, "其他"), []byte("保留"))
	set(a.pathBox, "\""+other+"\"")
	if !a.enterPath() || get(a.pathBox) != "" {
		t.Fatal("path input")
	}
	a.addPaths([]string{root})
	flush()
	if send(a.table, lvm+4, 0, 0) != 2 || string(read(t, plain)) != "合成样本" {
		t.Fatal("queue changed the file before Execute")
	}
	selection := listItem{state: 2, stateMask: 2}
	sendMessage.Call(a.table, lvm+43, 0, uintptr(unsafe.Pointer(&selection))) // LVM_SETITEMSTATE
	a.command(idRemoveRows)
	flush()
	if len(a.rows) != 1 || a.rows[0].path != root || string(read(t, other)) != "保留" {
		t.Fatal(a.rows)
	}
	send(a.folderCheck, 0xf1, 0, 0)
	a.command(idFolderNames)
	flush()
	a.command(idExecute)
	if get(a.runButton) != "取消转换" || enabled(a.folderCheck) {
		t.Fatal("not busy")
	}
	flush()
	enc := only(t, root)
	firstLog := get(a.log)
	if len(a.rows) != 0 || send(a.table, lvm+4, 0, 0) != 0 || get(a.runButton) != "执行" || enabled(locked) ||
		!strings.Contains(firstLog, "【成功】"+plain) || !strings.Contains(firstLog, "【跳过】"+root) ||
		!strings.HasPrefix(get(a.status), "已完成") {
		t.Fatal("missing encryption result", a.rows, get(a.log))
	}
	a.command(idSettingsTab)
	set(a.input, enc+"\r\n"+enc)
	a.command(idDecode)
	if get(a.output) != "报告.txt\r\n报告.txt" {
		t.Fatal(get(a.output))
	}
	a.command(idReset)
	a.addPaths([]string{root})
	flush()
	if a.tab != fileTab || !checked(a.radioDecrypt) || checked(a.radioEncrypt) || len(a.rows) != 1 {
		t.Fatal("direction or duplicate row", a.rows)
	}
	a.command(idExecute)
	a.command(idLogTab)
	flush()
	style, _, _ := user.NewProc("GetWindowLongPtrW").Call(a.table, ^uintptr(15))
	log := get(a.log)
	if only(t, root) != plain || string(read(t, plain)) != "合成样本" || !strings.HasPrefix(log, firstLog) ||
		!strings.Contains(log, "【成功】"+enc) || strings.Count(log, "已完成　") != 2 ||
		a.tab != logTab || style&0x10000000 != 0 || len(a.rows) != 0 || send(a.table, lvm+4, 0, 0) != 0 {
		t.Fatal("unexpected state on log tab after decryption", a.tab, a.rows, log)
	}
	a.addPaths([]string{root})
	flush()
	a.command(idClearRows)
	if len(a.rows) != 0 || send(a.table, lvm+4, 0, 0) != 0 || get(a.log) != log {
		t.Fatal("clear rows")
	}
	a.command(idLogTab)
	a.command(idClearLog)
	if get(a.log) != "" || get(a.input) != "" || get(a.output) != "" {
		t.Fatal("clear log or names")
	}
}

func TestWindowsCancelBeforeExecution(t *testing.T) {
	a, flush := newTestWorkspace(t)
	dir := t.TempDir()
	plain := sample(t, filepath.Join(dir, "明文"), []byte("合成样本"))
	cipher := oppositeSample(t, a.key, Encrypt)
	a.addPaths([]string{plain, cipher})
	flush()
	before := slices.Clone(a.rows)
	a.appendLine("上一批", "")
	// Hold the scanner until cancellation so no real modal dialog opens.
	a.scans.Lock()
	a.command(idExecute)
	a.command(idExecute)
	a.scans.Unlock()
	flush()
	if !slices.Equal(a.rows, before) || send(a.table, lvm+4, 0, 0) != 2 || get(a.runButton) != "执行" ||
		!strings.HasPrefix(get(a.log), "上一批") || !strings.Contains(get(a.log), "已取消，未改动文件") {
		t.Fatal(a.rows, get(a.log))
	}
}

func TestWindowsManualDirection(t *testing.T) {
	manualDirectionCases(t, func(t *testing.T, want Direction, queued, selectFirst bool) {
		a, flush := newTestWorkspace(t)
		a.command(idDecrypt)
		a.command(idClearRows)
		if a.manual != 0 || send(a.radioEncrypt, 0xf0, 0, 0) != 1 {
			t.Fatal("clear did not restore automatic mode")
		}
		path := oppositeSample(t, a.key, want)
		before := read(t, path)
		set(a.pathBox, path)
		if queued {
			if !a.enterPath() {
				t.Fatal("enter path")
			}
			flush()
		}
		selectID := uintptr(idEncrypt)
		if want == Decrypt {
			selectID = idDecrypt
		}
		if selectFirst {
			a.command(selectID)
		}
		send(a.folderCheck, 0xf1, 0, 0)
		a.command(idFolderNames)
		if !selectFirst {
			// Select while a queued preview may still be in flight.
			a.command(selectID)
		}
		flush()
		if a.manual != want || send(a.radioEncrypt, 0xf0, 0, 0) != flag(want == Encrypt) ||
			send(a.radioDecrypt, 0xf0, 0, 0) != flag(want == Decrypt) {
			t.Fatal("preview changed selection", a.manual)
		}
		a.command(idExecute)
		flush()
		if get(a.pathBox) != "" || len(a.rows) != 0 || send(a.table, lvm+4, 0, 0) != 0 ||
			!strings.Contains(get(a.log), "本次"+want.verb()) || !strings.Contains(get(a.log), "【跳过】"+path) || a.manual != 0 {
			t.Fatal("unexpected execution or reset", a.rows, a.manual, get(a.log))
		}
		if only(t, filepath.Dir(path)) != path || !bytes.Equal(read(t, path), before) {
			t.Fatal("opposite-direction source changed")
		}
	})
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
