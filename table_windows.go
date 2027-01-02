//go:build windows

package main

import (
	"path/filepath"
	"strconv"
	"unsafe"
)

var commonControls = systemDLL("comctl32.dll")

func initLists() {
	// ICC_LISTVIEW_CLASSES includes the column header.
	init := [2]uint32{8, 1}
	if ok, _, _ := commonControls.NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&init[0]))); ok == 0 {
		panic("无法初始化文件列表")
	}
}

const (
	lvm               = 0x1000
	lvmSetItemText    = lvm + 116
	lvmGetNextItem    = lvm + 12
	lvmInsertItem     = lvm + 77
	lvmDeleteAll      = lvm + 9
	lvmSetColumnWidth = lvm + 30
	lvmInsertColumn   = lvm + 97
)

type listColumn struct {
	mask, format, width                                        int32
	text                                                       *uint16
	max, sub, image, order, minWidth, defaultWidth, idealWidth int32
}

type listItem struct {
	mask, index, sub, state, stateMask int32
	text                               *uint16
	max, image                         int32
	param                              uintptr
	indent, groupID, columns           int32
	columnIndices, formats             uintptr
	group                              int32
}

func (v *view) newTable() uintptr {
	// LVS_REPORT | LVS_SHAREIMAGELISTS | LVS_SHOWSELALWAYS | LVS_NOSORTHEADER.
	h := v.add(fileTable, "SysListView32", "", idTable, tabStop|1|0x40|8|0x8000, regular, ink, white)
	send(h, lvm+54, 0, 0x10000|0x4000|0x20) // double buffer, label tips, full-row selection
	send(h, lvm+36, 0, colorRef(ink))
	for i, title := range []string{"文件名", "路径", "行号", "状态"} {
		col := listColumn{mask: 0xf, width: 80, text: wide(title), sub: int32(i)}
		if i >= 2 {
			col.format = 2
		}
		if n, _, _ := sendMessage.Call(h, lvmInsertColumn, uintptr(i), uintptr(unsafe.Pointer(&col))); int32(n) < 0 {
			panic("无法创建文件列表列")
		}
	}
	return h
}

// The native report view derives row height from its small image list.
// Keep ownership (LVS_SHAREIMAGELISTS) across DPI changes.
func (v *view) tableRowHeight(h uintptr) {
	images, _, _ := commonControls.NewProc("ImageList_Create").Call(1, uintptr(v.px(32)), 0x20, 1, 1)
	if images != 0 {
		send(h, lvm+3, 1, images)
		v.releaseImages()
		v.rowImages = images
	}
}

func (v *view) releaseImages() {
	if v.rowImages != 0 {
		commonControls.NewProc("ImageList_Destroy").Call(v.rowImages)
		v.rowImages = 0
	}
}

func (v *view) tableWidths(h uintptr) {
	var r rect
	clientRect.Call(h, uintptr(unsafe.Pointer(&r)))
	number, status := v.px(68), v.px(100)
	space := int(r.Right) - number - status - 1
	if space < 2 {
		return
	}
	name := space * 36 / 100
	for i, width := range []int{name, space - name, number, status} {
		send(h, lvmSetColumnWidth, uintptr(i), uintptr(width))
	}
}

func (a *application) cell(i, col int, value string) {
	item := listItem{mask: 1, index: int32(i), sub: int32(col), text: wide(value)}
	msg := uintptr(lvmSetItemText)
	if col == 0 {
		msg = lvmInsertItem
	}
	res, _, _ := sendMessage.Call(a.table, msg, uintptr(i), uintptr(unsafe.Pointer(&item)))
	if col == 0 && int32(res) != int32(i) || col != 0 && res == 0 {
		// Never execute a queue that could not be fully displayed.
		panic("无法显示完整文件列表")
	}
}

func (a *application) refreshTable() {
	// WM_SETREDRAW(TRUE) can make a hidden control visible on another tab.
	visible := a.visible(fileTable)
	if visible {
		send(a.table, 0xb, 0, 0) // WM_SETREDRAW
	}
	send(a.table, lvmDeleteAll, 0, 0)
	for i, row := range a.rows {
		a.cell(i, 0, filepath.Base(row.path))
		a.cell(i, 1, row.path)
		a.cell(i, 2, strconv.Itoa(i+1))
		a.cell(i, 3, string(row.status))
	}
	if visible {
		send(a.table, 0xb, 1, 0)
		a.tableWidths(a.table)
		invalidate.Call(a.table, 0, 1)
	}
}

func (a *application) selectPage(page part) {
	if a.tab != page {
		a.tab = page
		a.reflow()
	}
}

func (a *application) removeSelected() {
	selected := map[int]bool{}
	for i := send(a.table, lvmGetNextItem, ^uintptr(0), 2); int32(i) >= 0; i = send(a.table, lvmGetNextItem, i, 2) {
		selected[int(i)] = true
	}
	if len(selected) == 0 {
		set(a.status, "请先选中要从列表移除的行")
		return
	}
	a.rows.remove(selected)
	a.listChanged()
}

type notifyHeader struct {
	window, id uintptr
	code       int32
}
type customDraw struct {
	header notifyHeader
	stage  uint32
	dc     uintptr
	bounds rect
	index  uintptr
	state  uint32
	param  uintptr
}
type listDraw struct {
	draw     customDraw
	text, bg uint32
	sub      int32
}

func (a *application) tableNotify(lp uintptr) (uintptr, bool) {
	var n notifyHeader
	moveMemory.Call(uintptr(unsafe.Pointer(&n)), lp, unsafe.Sizeof(n))
	if n.window != a.table || n.code != -12 {
		return 0, false
	} // NM_CUSTOMDRAW
	var item listDraw
	moveMemory.Call(uintptr(unsafe.Pointer(&item)), lp, unsafe.Sizeof(item))
	d := item.draw
	switch d.stage {
	case 1: // CDDS_PREPAINT
		if len(a.rows) == 0 {
			return 0x10, true
		} // CDRF_NOTIFYPOSTPAINT
		return 0x20, true
	case 0x10001: // CDDS_ITEMPREPAINT
		return 0x20, true // CDRF_NOTIFYSUBITEMDRAW
	case 0x30001:
		if d.index < uintptr(len(a.rows)) && d.state&1 == 0 {
			fg := uintptr(ink)
			switch item.sub {
			case 1, 2:
				fg = muted
			case 3:
				fg = resultColor(a.rows[d.index].status)
			}
			item.text = uint32(colorRef(fg))
			moveMemory.Call(lp+unsafe.Offsetof(item.text), uintptr(unsafe.Pointer(&item.text)), 4)
		}
	case 2:
		if len(a.rows) == 0 && a.scale > 0 && a.tab == fileTab {
			a.emptyTable(d.dc)
		}
	}
	return 0, true
}

func (a *application) emptyTable(dc uintptr) {
	var r rect
	clientRect.Call(a.table, uintptr(unsafe.Pointer(&r)))
	w, h := int(r.Right)*96/a.scale, int(r.Bottom)*96/a.scale
	if w < 440 || h < 166 {
		return
	}
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	defer gdi.NewProc("RestoreDC").Call(dc, saved)
	setBkMode.Call(dc, 1)
	c := canvas{&a.view, dc}
	y := (h - 108 + 32) / 2
	c.panel(uiBox{w/2 - 25, y, 50, 50}, 16, blueTint, blueTint)
	c.arrow(uiBox{w/2 - 13, y + 12, 26, 26})
	c.text(uiBox{0, y + 60, w, 26}.scaled(a.scale).rect(), "拖入文件或文件夹", bold, ink)
	c.text(uiBox{0, y + 90, w, 24}.scaled(a.scale).rect(), "也可以选择路径，或在上方粘贴完整路径后按回车", small, muted)
}
