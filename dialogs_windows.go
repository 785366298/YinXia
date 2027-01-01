//go:build windows

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"
)

type modalView struct {
	view
	accepted, closed                 bool
	input, list, current, shortLabel uintptr
	entries                          []*Entry
	edits                            map[string]string
	index                            int
	confirm                          func() bool
	onDismiss                        func()
}

var dialog *modalView

func newDialog(title string, w, h int) *modalView {
	d := &modalView{}
	d.h = newWindow(title, app.h)
	d.width, d.height = w, h
	dialog = d
	return d
}
func (d *modalView) buttons(ok, cancel string) {
	d.button(ok, idConfirm, d.width-302, d.height-62, 156, 38)
	d.button(cancel, idDismiss, d.width-136, d.height-62, 112, 38)
}
func (d *modalView) show(first uintptr) bool {
	enableWindow.Call(app.h, 0)
	d.layout(app.h, true)
	showWindow.Call(d.h, 5)
	focus.Call(first)
	runLoop(d.h, true)
	enableWindow.Call(app.h, 1)
	if d.input != 0 {
		set(d.input, "")
		send(d.input, 0xcd, 0, 0)
	}
	destroy.Call(d.h)
	d.release()
	dialog = nil
	user.NewProc("SetActiveWindow").Call(app.h)
	return d.accepted
}
func (d *modalView) close(accepted bool) {
	d.closed = true
	d.accepted = accepted
}
func (d *modalView) command(id, event uintptr) {
	if id == idShorts && event == 1 {
		d.selectEntry(int(send(d.list, 0x188, 0, 0)))
		return
	}
	if event != 0 {
		return
	}
	switch id {
	case idDismiss:
		if d.onDismiss != nil {
			d.onDismiss()
		}
		d.close(false)
	case 2:
		d.close(false)
	case idConfirm:
		if d.confirm == nil || d.confirm() {
			d.close(true)
		}
	case idCopyKey:
		if err := copyText(d.h, get(d.input)); err != nil {
			warn(d.h, "复制失败，请手动保存。")
		}
	}
}

func askKey(generate bool) *Key {
	var key *Key
	if generate {
		if !confirm(app.h, "新密钥无法解密旧密钥加密的文件。\r\n\r\n如果是在第二台电脑上使用，请选「否」，然后输入原有密钥。\r\n\r\n确定要生成一把全新的密钥吗？") {
			return nil
		}
		key = newKey()
		d := newDialog("保存新密钥", 620, 310)
		d.label("请单独保存整串密钥", 24, 18, 570, 40, heading, ink)
		d.label("密钥丢失后文件无法找回。请与加密文件分开保管，勿发给他人。", 24, 65, 572, 28, regular, amber)
		d.input = d.edit(key.StringCode(), multiline|readOnly, 24, 100, 572, 70)
		d.label("复制后请留意剪贴板历史和云同步。", 24, 178, 405, 34, small, muted)
		d.button("复制密钥", idCopyKey, 472, 178, 124, 34)
		d.buttons("已保存，记住密钥", "取消")
		if !d.show(d.input) {
			key.wipe()
			return nil
		}
	} else {
		d := newDialog("输入已有密钥", 620, 258)
		d.label("输入已有密钥", 24, 16, 570, 40, heading, ink)
		d.label("请粘贴备份中的整串密钥。校验通过后，本机当前用户会一直记住。", 24, 60, 572, 30, regular, muted)
		d.input = d.edit("", multiline, 24, 98, 572, 74)
		d.buttons("校验并记住", "取消")
		d.confirm = func() bool {
			var err error
			key, err = parseKey(get(d.input))
			if err != nil {
				warn(d.h, err.Error())
				return false
			}
			return true
		}
		if !d.show(d.input) {
			key.wipe()
			return nil
		}
	}
	return key
}

func (d *modalView) selectEntry(i int) {
	if i < 0 || i >= len(d.entries) {
		return
	}
	if d.index >= 0 {
		d.edits[d.entries[d.index].Path] = get(d.input)
	}
	d.index = i
	e := d.entries[i]
	set(d.current, e.Path)
	set(d.shortLabel, fmt.Sprintf("第 %d 项　新名称最多 %d 字节，含扩展名", i+1, limit(e.Dir)))
	set(d.input, d.edits[e.Path])
	send(d.list, 0x186, uintptr(i), 0)
}
func shorten(entries []*Entry, edits map[string]string) bool {
	d := newDialog("改短原名", 720, 478)
	d.edits, d.entries, d.index = edits, entries, -1
	d.label(fmt.Sprintf("有 %d 项原名太长", len(entries)), 24, 14, 670, 38, heading, ink)
	d.label("逐项选中后输入短名。解密将恢复短名，取消整批不会改动任何文件。", 24, 57, 670, 28, regular, muted)
	d.list = d.add("LISTBOX", "", idShorts, tabStop|0x300000|1|0x100, 0x200, 24, 94, 672, 136, regular, ink, white)
	for i, e := range entries {
		name := filepath.Base(e.Path)
		item := fmt.Sprintf("%d　%d / %d 字节　%s", i+1, len(name), limit(e.Dir), name)
		sendMessage.Call(d.list, 0x180, 0, uintptr(unsafe.Pointer(wide(item))))
	}
	send(d.list, 0x194, 4096, 0)
	d.current = d.edit("", multiline|readOnly, 24, 242, 672, 61)
	d.shortLabel = d.view.label("", 24, 313, 670, 26, bold, teal)
	d.input = d.edit("", 0x80, 24, 346, 672, 38)
	d.buttons("确认并继续", "取消整批")
	d.selectEntry(0)
	d.confirm = func() bool {
		edits[entries[d.index].Path] = get(d.input)
		for i, e := range entries {
			if err := validateShortName(edits[e.Path], e.Dir); err != nil {
				d.selectEntry(i)
				warn(d.h, fmt.Sprintf("第 %d 项需要有效的短名。\r\n%s", i+1, err))
				focus.Call(d.input)
				return false
			}
		}
		return true
	}
	return d.show(d.input)
}
func chooseDirection(b *Batch) Direction {
	d := newDialog("选择本次转换方向", 558, 234)
	d.label("同时发现明文和密文", 24, 15, 508, 42, heading, ink)
	d.label(fmt.Sprintf("明文文件 %d 个　密文文件 %d 个", b.Plain, b.Cipher), 24, 60, 506, 26, bold, teal)
	d.label(fmt.Sprintf("原名文件夹 %d 个　加密名文件夹 %d 个", b.PlainDirs, b.CipherDirs), 24, 87, 506, 26, regular, muted)
	d.label("只处理选定方向的项目，其余会跳过。", 24, 118, 506, 26, regular, muted)
	d.button("只加密明文", idConfirm, 24, 166, 160, 42)
	d.button("只解密密文", idDismiss, 198, 166, 160, 42)
	cancel := d.button("取消整批", 2, 372, 166, 162, 42)
	var choice Direction
	d.confirm = func() bool { choice = Encrypt; return true }
	d.onDismiss = func() { choice = Decrypt }
	d.show(cancel)
	return choice
}
func skipConflicts(paths []string) bool {
	d := newDialog("发现同名目标", 660, 342)
	d.label(fmt.Sprintf("有 %d 项可能重名", len(paths)), 24, 16, 610, 38, heading, ink)
	d.label("已有文件和文件夹不会被覆盖。可跳过冲突项，或取消整批。", 24, 60, 610, 28, regular, muted)
	list := d.edit(strings.Join(paths, "\r\n"), multiline|readOnly, 24, 100, 612, 158)
	d.buttons("跳过冲突并继续", "取消整批")
	return d.show(list)
}
