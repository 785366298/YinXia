//go:build windows

package main

import "unsafe"

var (
	selectObject = gdi.NewProc("SelectObject")
	createPen    = gdi.NewProc("CreatePen")
	fillRect     = user.NewProc("FillRect")
	roundRect    = gdi.NewProc("RoundRect")
	drawText     = user.NewProc("DrawTextW")
	setBkMode    = gdi.NewProc("SetBkMode")
)

func (b uiBox) rect() rect {
	return rect{int32(b.x), int32(b.y), int32(b.right()), int32(b.bottom())}
}

type canvas struct {
	*view
	dc uintptr
}

func (c canvas) fill(b uiBox, color uintptr) {
	r := b.scaled(c.scale).rect()
	fillRect.Call(c.dc, uintptr(unsafe.Pointer(&r)), brush(color))
}

func (c canvas) panel(b uiBox, radius int, bg, edge uintptr, dashed bool) {
	c.panelPixels(b.scaled(c.scale), radius, bg, edge, dashed)
}

func (c canvas) panelPixels(r uiBox, radius int, bg, edge uintptr, dashed bool) {
	var pen uintptr
	width := uintptr(max(1, c.px(1)))
	if dashed {
		// Geometric PS_USERSTYLE pens keep the dash and gap in proportion to DPI.
		lb := struct {
			Style, Color uint32
			_            uintptr
		}{Color: uint32(colorRef(edge))}
		dashes := [2]uint32{uint32(c.px(8)), uint32(c.px(5))}
		pen, _, _ = gdi.NewProc("ExtCreatePen").Call(0x10207, width, uintptr(unsafe.Pointer(&lb)), 2, uintptr(unsafe.Pointer(&dashes[0])))
	}
	if pen == 0 {
		style := uintptr(0)
		if dashed {
			style, width = 1, 1
		} // PS_DASH
		pen, _, _ = createPen.Call(style, width, colorRef(edge))
	}
	prevPen, _, _ := selectObject.Call(c.dc, pen)
	prevBrush, _, _ := selectObject.Call(c.dc, brush(bg))
	d := uintptr(c.px(radius * 2))
	roundRect.Call(c.dc, uintptr(r.x), uintptr(r.y), uintptr(r.right()), uintptr(r.bottom()), d, d)
	selectObject.Call(c.dc, prevBrush)
	selectObject.Call(c.dc, prevPen)
	deleteObject.Call(pen)
}

func (c canvas) text(r rect, s string, font int, fg uintptr) {
	prev, _, _ := selectObject.Call(c.dc, c.fonts[font])
	setColor.Call(c.dc, colorRef(fg))
	drawText.Call(c.dc, uintptr(unsafe.Pointer(wide(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x825) // center, single line, no prefix
	selectObject.Call(c.dc, prev)
}

func (c canvas) arrow(b uiBox) {
	pen, _, _ := createPen.Call(0, uintptr(max(1, c.px(2))), colorRef(blue))
	old, _, _ := selectObject.Call(c.dc, pen)
	for _, path := range [][]point{
		{{13, 2}, {13, 17}},
		{{6, 10}, {13, 17}, {20, 10}},
		{{2, 16}, {2, 22}, {24, 22}, {24, 16}},
	} {
		for i, p := range path {
			path[i] = point{int32(c.px(b.x + int(p.X))), int32(c.px(b.y + int(p.Y)))}
		}
		gdi.NewProc("Polyline").Call(c.dc, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	}
	selectObject.Call(c.dc, old)
	deleteObject.Call(pen)
}

func framed(p part) bool {
	switch p {
	case nameInput, nameOutput, keyText, currentPath, items, shortInput:
		return true
	}
	return false
}

func (c canvas) background(r *rect) {
	bg := uintptr(white)
	if c.screen.workspace() || c.screen == welcomeScreen {
		bg = surface
	}
	fillRect.Call(c.dc, uintptr(unsafe.Pointer(r)), brush(bg))
	l := c.boxes
	if b, ok := l[topBar]; ok {
		c.fill(b, white)
		c.fill(uiBox{0, b.bottom() - 1, b.w, 1}, line)
		i := l[logo].scaled(c.scale)
		user.NewProc("DrawIconEx").Call(c.dc, uintptr(i.x), uintptr(i.y), appIcon, uintptr(i.w), uintptr(i.h), 0, 0, 3)
	}
	if b, ok := l[badge]; ok {
		c.panel(b, 18, mint, mint, false)
		c.panel(uiBox{b.x + 12, b.y + 14, 8, 8}, 4, green, green, false)
	}
	if b, ok := l[formCard]; ok {
		if c.screen == mixedScreen {
			c.panel(b, 10, blueTint, blueTint, false)
		} else {
			c.panel(b, 12, white, line, false)
		}
	}
	if b, ok := l[caution]; ok {
		c.panel(b, 9, cream, cream, false)
		icon := uiBox{b.x + 12, b.y + (b.h-18)/2, 18, 18}
		c.panel(icon, 9, amber, amber, false)
		c.text(icon.scaled(c.scale).rect(), "!", buttonFont, white)
	}
	if b, ok := l[dropZone]; ok {
		c.panel(b, 14, blueTint, blueLine, true)
		c.arrow(l[dropIcon])
		c.panel(l[namesCard], 12, white, line, false)
		log := l[logCard]
		c.panel(log, 12, white, line, false)
		c.fill(uiBox{log.x + 1, log.y + 46, log.w - 2, 1}, line)
	}
	if b, ok := l[footer]; ok {
		c.fill(b, surface)
		c.fill(uiBox{0, b.y, b.w, 1}, line)
	}
	focused, _, _ := user.NewProc("GetFocus").Call()
	for _, child := range c.widgets {
		if framed(child.part) {
			edge := uintptr(outline)
			if child.h == focused {
				edge = blue
			}
			c.panel(l[child.part], 8, child.bg, edge, false)
		}
	}
}

type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Paint              rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}

func (v *view) paint() {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(v.h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(v.h, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 || v.boxes == nil {
		return
	}
	var r rect
	clientRect.Call(v.h, uintptr(unsafe.Pointer(&r)))
	// Paint the frame in one pass. WS_CLIPCHILDREN protects native text and
	// selections during live resizing.
	buf, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(r.Right), uintptr(r.Bottom))
	if buf != 0 && bmp != 0 {
		old, _, _ := selectObject.Call(buf, bmp)
		setBkMode.Call(buf, 1)
		canvas{v, buf}.background(&r)
		gdi.NewProc("BitBlt").Call(dc, 0, 0, uintptr(r.Right), uintptr(r.Bottom), buf, 0, 0, 0xcc0020)
		selectObject.Call(buf, old)
	} else {
		setBkMode.Call(dc, 1)
		canvas{v, dc}.background(&r)
	}
	if bmp != 0 {
		deleteObject.Call(bmp)
	}
	if buf != 0 {
		gdi.NewProc("DeleteDC").Call(buf)
	}
}

type drawItem struct {
	Type, ID, Item, Action, State uint32
	Window, DC                    uintptr
	Bounds                        rect
	Data                          uintptr
}

func (v *view) drawButton(lp uintptr) uintptr {
	var d drawItem
	moveMemory.Call(uintptr(unsafe.Pointer(&d)), lp, unsafe.Sizeof(d))
	w := v.widget(d.Window)
	if w == nil || d.Type != 4 || v.boxes == nil {
		return 0
	}
	save, _, _ := gdi.NewProc("SaveDC").Call(d.DC)
	defer gdi.NewProc("RestoreDC").Call(d.DC, save)
	setBkMode.Call(d.DC, 1)
	fillRect.Call(d.DC, uintptr(unsafe.Pointer(&d.Bounds)), brush(w.bg))
	c := canvas{v, d.DC}
	face, focusBox := d.Bounds.buttonBoxes(v.scale)
	bg, edge, fg := uintptr(white), uintptr(outline), uintptr(ink)
	primary := w.part == generate || w.part == files || w.part == decode || w.part == accept
	if primary {
		bg, edge, fg = blue, blue, white
	} else if w.part == folder || w.part == enterKey || (w.part == dismiss && v.screen == mixedScreen) {
		edge, fg = blueLine, blue
	}
	switch {
	case d.State&4 != 0: // ODS_DISABLED
		bg, edge, fg = 0xe9eef5, line, 0x728096
	case d.State&1 != 0: // ODS_SELECTED
		if primary {
			bg, edge = pressedBlue, pressedBlue
		} else {
			bg, edge = 0xdceaff, blue
		}
	case d.State&0x40 != 0 || v.hot == w.h:
		if primary {
			bg, edge = 0x194cae, 0x194cae
		} else {
			bg, edge = blueTint, blueLine
		}
	}
	c.panelPixels(face, 8, bg, edge, false)
	if d.State&0x10 != 0 && d.State&4 == 0 && focusBox.w > 0 && focusBox.h > 0 {
		// Keep keyboard focus visible on both light and dark button faces.
		ring := uintptr(blue)
		if primary {
			ring = white
		}
		c.panelPixels(focusBox, 5, bg, ring, false)
	}
	c.text(d.Bounds, get(w.h), w.font, fg)
	return 1
}

func (v *view) isButton(h uintptr) bool {
	if v == nil {
		return false
	}
	c := v.widget(h)
	return c != nil && c.button
}

// Keep the native BUTTON hit testing, focus and click handling.
func (v *view) trackButton(m message) {
	hot := uintptr(0)
	if m.Msg == 0x200 {
		if v.isButton(m.Hwnd) {
			hot = m.Hwnd
		}
	} else if m.Hwnd != v.hot {
		return
	}
	if hot == v.hot {
		return
	}
	if v.hot != 0 {
		invalidate.Call(v.hot, 0, 0)
	}
	v.hot = hot
	if hot != 0 {
		event := struct {
			Size, Flags uint32
			Window      uintptr
			HoverTime   uint32
		}{Window: hot, Flags: 2} // TME_LEAVE
		event.Size = uint32(unsafe.Sizeof(event))
		user.NewProc("TrackMouseEvent").Call(uintptr(unsafe.Pointer(&event)))
		invalidate.Call(hot, 0, 0)
	}
}
