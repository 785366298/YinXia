//go:build windows

package main

import (
	"fmt"
	"path/filepath"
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

func newDialog(title string, page screen) *modalView {
	d := &modalView{}
	d.h = newWindow(title, app.h)
	d.screen = page
	dialog = d
	return d
}
func (d *modalView) buttons(ok, cancel string) {
	d.button(accept, ok, idConfirm, surface)
	d.button(dismiss, cancel, idDismiss, surface)
}
func (d *modalView) show(first uintptr) bool {
	enableWindow.Call(app.h, 0)
	d.place(app.h, 0, nil)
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
		d := newDialog("保存新密钥", saveScreen)
		d.label(formTitle, "请单独保存整串密钥", heading, ink, white)
		d.label(instructions, "密钥丢失后文件无法找回。请与加密文件分开保管，勿发给他人。", regular, amber, cream)
		d.input = d.edit(keyText, key.StringCode(), multiline|readOnly)
		d.label(keyHint, "复制后请留意剪贴板历史和云同步。", small, muted, white)
		d.button(copyKey, "复制密钥", idCopyKey, white)
		d.buttons("已保存，记住密钥", "取消")
		if !d.show(d.input) {
			key.wipe()
			return nil
		}
	} else {
		d := newDialog("输入已有密钥", inputScreen)
		d.label(formTitle, "输入已有密钥", heading, ink, white)
		d.label(instructions, "请粘贴备份中的整串密钥。校验通过后，本机当前用户会一直记住。", regular, muted, white)
		d.input = d.edit(keyText, "", multiline)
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
	hint := fmt.Sprintf("第 %d 项　新名称最多 %d 字节，含扩展名", i+1, limit(e.Dir))
	if !e.Dir {
		hint += "　请避开系统配置名 desktop.ini"
	}
	set(d.shortLabel, hint)
	set(d.input, d.edits[e.Path])
	send(d.list, 0x186, uintptr(i), 0)
}
func shorten(entries []*Entry, edits map[string]string) bool {
	d := newDialog("改短原名", shortenScreen)
	d.edits, d.entries, d.index = edits, entries, -1
	d.label(formTitle, fmt.Sprintf("有 %d 项原名太长", len(entries)), heading, ink, white)
	d.label(instructions, "逐项选中后输入短名。解密将恢复短名，取消整批不会改动任何文件。", regular, muted, white)
	d.list = d.add(items, "LISTBOX", "", idShorts, tabStop|0x300000|1|0x100, regular, ink, white)
	for i, e := range entries {
		name := filepath.Base(e.Path)
		item := fmt.Sprintf("%d　%d / %d 字节　%s", i+1, len(name), limit(e.Dir), name)
		sendMessage.Call(d.list, 0x180, 0, uintptr(unsafe.Pointer(wide(item))))
	}

	d.current = d.edit(currentPath, "", multiline|readOnly)
	d.shortLabel = d.label(shortTitle, "", bold, ink, white)
	d.input = d.edit(shortInput, "", 0x80)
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
func chooseDirection(b *Batch, preferred Direction) Direction {
	d := newDialog("选择本次转换方向", mixedScreen)
	d.label(formTitle, "同时发现明文和密文", heading, ink, white)
	d.label(countFiles, fmt.Sprintf("明文文件 %d 个　密文文件 %d 个", b.Plain, b.Cipher), bold, blue, blueTint)
	dirs := fmt.Sprintf("原名文件夹 %d 个　加密名文件夹 %d 个", b.PlainDirs, b.CipherDirs)
	if b.keepDirs {
		dirs = fmt.Sprintf("保留 %d 个文件夹的名称，方向只按文件判断", b.PlainDirs+b.CipherDirs)
	}
	d.label(countDirs, dirs, regular, muted, blueTint)
	d.label(instructions, "当前选中「"+preferred.verb()+"」。请选择本次方向，其余项目会跳过。", regular, muted, white)
	d.button(accept, "只加密明文", idConfirm, surface)
	d.button(dismiss, "只解密密文", idDismiss, surface)
	cancel := d.button(cancelBatch, "取消整批", 2, surface)
	var choice Direction
	d.confirm = func() bool { choice = Encrypt; return true }
	d.onDismiss = func() { choice = Decrypt }
	d.show(cancel)
	return choice
}
func skipConflicts(prompt conflictPrompt) bool {
	d := newDialog(prompt.title, conflictScreen)
	d.label(formTitle, prompt.heading, heading, ink, white)
	d.label(instructions, prompt.advice, regular, muted, white)
	list := d.edit(items, prompt.list, multiline|readOnly)
	d.buttons("跳过冲突并继续", "取消整批")
	return d.show(list)
}
