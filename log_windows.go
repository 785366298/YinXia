//go:build windows

package main

import "unsafe"

var richEdit = systemDLL("Msftedit.dll")

func (v *view) resultLog() uintptr {
	// Windows Rich Edit 4.1 is only used for displaying the report. Disable
	// its OLE drag/drop so that the application still owns file drops.
	if richEdit.Load() == nil {
		h, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide("RICHEDIT50W"))), 0,
			childStyle|tabStop|multiline|readOnly|8, 0, 0, 1, 1, v.h, 0, instance, 0)
		if h != 0 {
			v.richLog = true
			v.widgets = append(v.widgets, widget{h, logText, regular, ink, white, false})
			send(h, 0x435, 0, 0x7ffffffe)      // EM_EXLIMITTEXT
			send(h, 0x443, 0, colorRef(white)) // EM_SETBKGNDCOLOR
			return h
		}
	}
	return v.edit(logText, "", multiline|readOnly)
}

// CHARFORMATW. Only the color and weight of the insertion point change.
// Send text literally, never as RTF, even for a path resembling markup.
type charFormat struct {
	Size, Mask, Effects uint32
	Height, Offset      int32
	Color               uint32
	Charset, Pitch      byte
	Face                [32]uint16
}

func (a *application) appendLine(s string, status Status) {
	h := a.log
	if a.richLog {
		// Change the format and insert in a single synchronous UI callback.
		// Restore read-only mode before returning to the message loop.
		send(h, 0xcf, 0, 0) // EM_SETREADONLY
		defer send(h, 0xcf, 1, 0)
	}
	send(h, 0xb1, 0x7fffffff, 0x7fffffff) // EM_SETSEL at the end
	if a.richLog {
		if tag, body := reportParts(s, status); tag != "" {
			setLogColor(h, status)
			sendMessage.Call(h, 0xc2, 0, uintptr(unsafe.Pointer(wide(tag))))
			s = body
		}
		setLogColor(h, "")
	}
	sendMessage.Call(h, 0xc2, 0, uintptr(unsafe.Pointer(wide(s+"\r\n")))) // EM_REPLACESEL
	send(h, 0xb7, 0, 0)                                                   // EM_SCROLLCARET
}

func setLogColor(h uintptr, status Status) {
	cf := charFormat{Mask: 0x40000001, Color: uint32(colorRef(resultColor(status)))}
	cf.Size = uint32(unsafe.Sizeof(cf))
	if status != "" {
		cf.Effects = 1
	}
	sendMessage.Call(h, 0x444, 1, uintptr(unsafe.Pointer(&cf))) // EM_SETCHARFORMAT, SCF_SELECTION
}
