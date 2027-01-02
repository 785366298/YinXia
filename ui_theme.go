package main

import "strings"

// The palette is written as RGB. GDI takes COLORREF (BGR) at the API boundary.
const (
	surface     = 0xf4f7fb
	white       = 0xffffff
	ink         = 0x182a43
	muted       = 0x50647d
	blue        = 0x2056ba
	pressedBlue = 0x153f92
	blueTint    = 0xeff5ff
	blueLine    = 0x7198da
	line        = 0xdce4ee
	outline     = 0xb7c7db
	green       = 0x117256
	mint        = 0xe4f6ef
	red         = 0xb43e45
	amber       = 0x8a530f
	cream       = 0xfff4df
)

func colorRef(rgb uintptr) uintptr {
	return (rgb&0xff)<<16 | rgb&0xff00 | rgb>>16
}

func resultColor(s Status) uintptr {
	switch s {
	case pending, working:
		return blue
	case Success:
		return green
	case Failure:
		return red
	case Skipped:
		return amber
	default:
		return ink
	}
}

// Only the trusted status can designate a tag. A file name, error or
// summary containing a similar string must remain literal body text.
func reportParts(text string, status Status) (tag, body string) {
	if status == Success || status == Failure || status == Skipped {
		tag = "【" + string(status) + "】"
		if rest, ok := strings.CutPrefix(text, tag); ok {
			return tag, rest
		}
	}
	return "", text
}

const (
	regular = iota
	bold
	heading
	small
	actionFont
	buttonFont
	keyFont
)

var fontSizes = [...]int{15, 17, 23, 14, 20, 15, 17}
