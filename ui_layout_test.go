package main

import (
	"math"
	"strings"
	"testing"
)

func TestUIScreenGeometry(t *testing.T) {
	mainParts := []part{logo, brand, release, keyState, risk, dropIcon, dropTitle, dropNote, files, folder, stop, limits, namesTitle, namesHint, decode, copyNames, clearNames, inputTitle, outputTitle, nameInput, nameOutput, logTitle, progress, logText}
	screens := map[screen][]part{
		welcomeScreen:  {logo, brand, release, keyState, formTitle, instructions, generate, enterKey, risk},
		mainScreen:     append(mainParts, forget),
		noKeyScreen:    append(mainParts, generate, enterKey),
		saveScreen:     {formTitle, instructions, keyText, keyHint, copyKey, accept, dismiss},
		inputScreen:    {formTitle, instructions, keyText, accept, dismiss},
		mixedScreen:    {formTitle, instructions, countFiles, countDirs, accept, dismiss, cancelBatch},
		conflictScreen: {formTitle, instructions, items, accept, dismiss},
		shortenScreen:  {formTitle, instructions, items, currentPath, shortTitle, shortInput, accept, dismiss},
		noticeScreen:   {formTitle, items, accept},
	}
	for s, parts := range screens {
		for _, dpi := range []int{96, 120, 144, 168, 192, 240, 288} {
			// Client areas after the taskbar and the non-client frame.
			for _, size := range [][2]int{{740, 494}, {1000, 676}, {1340, 690}, {1868, 956}, {2530, 1301}, {3780, 2020}} {
				scale, pxW, pxH := s.fit(dpi, size[0], size[1])
				mw, mh := s.minimum()
				if pxW > size[0] || pxH > size[1] || pxW < pixels(mw, scale) || pxH < pixels(mh, scale) ||
					scale > dpi || (size[0] >= pixels(mw, dpi) && size[1] >= pixels(mh, dpi) && scale != dpi) {
					t.Fatalf("screen %d DPI %d, available %v, got %d x %d at %d", s, dpi, size, pxW, pxH, scale)
				}
				if again, _, _ := s.fit(scale, pxW, pxH); again != scale {
					t.Fatalf("screen %d changed scale on resize from %d to %d", s, scale, again)
				}
				w, h := (pxW*96+scale/2)/scale, (pxH*96+scale/2)/scale
				l := s.arrange(w, h)
				for id, b := range l {
					r := b.scaled(scale)
					if r.x < 0 || r.y < 0 || r.w <= 0 || r.h <= 0 || r.right() > pxW || r.bottom() > pxH {
						t.Fatalf("screen %d part %d outside %d x %d: %+v", s, id, pxW, pxH, r)
					}
				}
				for i, p := range parts {
					a, ok := l[p]
					if !ok {
						t.Fatalf("screen %d missing part %d", s, p)
					}
					a = a.scaled(scale)
					for _, q := range parts[:i] {
						b := l[q].scaled(scale)
						if a.x < b.right() && b.x < a.right() && a.y < b.bottom() && b.y < a.bottom() {
							t.Fatalf("screen %d at %d DPI: %d and %d overlap: %+v %+v", s, scale, p, q, a, b)
						}
					}
				}
			}
		}
	}
}

func TestUIWorkspaceResize(t *testing.T) {
	mw, mh := mainScreen.minimum()
	for _, w := range []int{mw, mw + 1, 900, 1151, 1919, 2560} {
		prevLog, prevInput := 0, 0
		for h := mh; h <= 1800; h++ {
			l := mainScreen.arrange(w, h)
			a, b, log := l[nameInput], l[nameOutput], l[logText]
			if a.y != b.y || a.h != b.h || a.w > b.w || b.w-a.w > 1 || a.right()+16 != b.x ||
				a.x != log.x || b.right() != log.right() || b.right() != l[clearNames].right() ||
				l[inputTitle].x != a.x || l[outputTitle].x != b.x || l[decode].y != l[copyNames].y || l[copyNames].y != l[clearNames].y {
				t.Fatalf("unaligned at %d x %d", w, h)
			}
			if l[dropZone].bottom() > l[limits].y || l[limits].bottom() > l[namesCard].y ||
				l[namesCard].bottom()+12 > l[logCard].y || l[logCard].bottom() > h ||
				a.h < 72 || log.h < 52 || a.h < prevInput || log.h < prevLog {
				t.Fatalf("insufficient room at %d x %d", w, h)
			}
			prevLog, prevInput = log.h, a.h
		}
	}
}

func TestUIButtonPhysicalBounds(t *testing.T) {
	checked, oldDifferences := 0, 0
	for s := welcomeScreen; s <= noticeScreen; s++ {
		layout := s.arrange(s.size())
		for _, id := range []part{forget, generate, enterKey, files, folder, stop, decode, copyNames, clearNames, copyKey, accept, dismiss, cancelBatch} {
			b, ok := layout[id]
			if !ok {
				continue
			}
			for _, dpi := range []int{77, 96, 106, 120, 132, 144, 168, 192, 216, 240, 288} {
				placed := b.scaled(dpi)
				// The old drawing path discarded the origin before rounding.
				if pixels(b.w, dpi) != placed.w || pixels(b.h, dpi) != placed.h {
					oldDifferences++
				}
				for _, origin := range []int32{0, 7} {
					bounds := rect{origin, 2 * origin, origin + int32(placed.w), 2*origin + int32(placed.h)}
					face, ring := bounds.buttonBoxes(dpi)
					pad := pixels(3, dpi)
					if face.x != int(bounds.Left) || face.y != int(bounds.Top) ||
						face.right() != int(bounds.Right) || face.bottom() != int(bounds.Bottom) ||
						ring.x-face.x != pad || ring.y-face.y != pad ||
						face.right()-ring.right() != pad || face.bottom()-ring.bottom() != pad ||
						ring.w <= 0 || ring.h <= 0 {
						t.Fatalf("screen %d button %d DPI %d: bounds %+v, face %+v, focus %+v", s, id, dpi, bounds, face, ring)
					}
					checked++
				}
			}
		}
	}
	if oldDifferences == 0 {
		t.Fatal("missing fractional rounding cases")
	}
	t.Logf("%d physical bounds checked, %d placements exposed the previous rounding issue", checked, oldDifferences)
}

func TestUIResultLabels(t *testing.T) {
	path := "【失败】" + strings.Repeat("合成", 100) + ".txt"
	for _, tc := range []struct {
		status Status
		color  uintptr
	}{{Success, green}, {Failure, red}, {Skipped, amber}} {
		line := Result{Status: tc.status, Path: path, Target: "结果", Detail: "【成功】只是文字"}.line()
		tag, body := reportParts(line, tc.status)
		if tag != "【"+string(tc.status)+"】" || !strings.HasPrefix(body, path) || tag+body != line || resultColor(tc.status) != tc.color {
			t.Fatal("incorrect status or changed text", tc.status)
		}
	}
	for _, s := range []Status{"", Success, Skipped} {
		if tag, body := reportParts(path, s); tag != "" || body != path {
			t.Fatal("inferred status from the file name")
		}
	}
}

func TestUIContrast(t *testing.T) {
	if colorRef(0x123456) != 0x563412 {
		t.Fatal("wrong GDI color order")
	}
	// Relative luminance of linearized sRGB. All active text pairs need 4.5:1.
	luminance := func(rgb uintptr) float64 {
		channel := func(v uintptr) float64 {
			c := float64(v&255) / 255
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(rgb>>16) + 0.7152*channel(rgb>>8) + 0.0722*channel(rgb)
	}
	for _, pair := range [][2]uintptr{{ink, surface}, {muted, blueTint}, {muted, surface}, {green, mint}, {amber, cream}, {blue, blueTint}, {white, blue}, {white, pressedBlue}, {green, white}, {red, white}, {amber, white}} {
		a, b := luminance(pair[0]), luminance(pair[1])
		if contrast := (max(a, b) + 0.05) / (min(a, b) + 0.05); contrast < 4.5 {
			t.Errorf("contrast of #%06x on #%06x is %.2f", pair[0], pair[1], contrast)
		}
	}
}
