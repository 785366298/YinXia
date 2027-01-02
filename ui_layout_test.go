package main

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestUIScreenGeometry(t *testing.T) {
	common := []part{pathInput, choosePath, fileTab, logTab, settingsTab, aboutTab, deletion, progress, progressTrack, encryptMode, decryptMode, fileNames, folderNames, execute}
	screens := map[screen][]part{
		welcomeScreen:  {logo, brand, release, keyState, formTitle, instructions, generate, enterKey, risk},
		mainScreen:     common,
		noKeyScreen:    common,
		saveScreen:     {formTitle, instructions, keyText, keyHint, copyKey, accept, dismiss},
		inputScreen:    {formTitle, instructions, keyText, accept, dismiss},
		mixedScreen:    {formTitle, instructions, countFiles, countDirs, accept, dismiss, cancelBatch},
		conflictScreen: {formTitle, instructions, items, accept, dismiss},
		shortenScreen:  {formTitle, instructions, items, currentPath, shortTitle, shortInput, accept, dismiss},
		noticeScreen:   {formTitle, items, accept},
	}
	for s, parts := range screens {
		pages := map[part][]part{0: parts}
		if s.workspace() {
			settings := []part{keyState, risk, namesTitle, namesHint, decode, copyNames, clearNames, inputTitle, outputTitle, nameInput, nameOutput}
			if s == mainScreen {
				settings = append(settings, forget)
			} else {
				settings = append(settings, generate, enterKey)
			}
			pages = map[part][]part{
				fileTab:     append(parts, fileTable, removeRows, clearRows),
				logTab:      append(parts, logText, copyLog, clearLog),
				settingsTab: append(parts, settings...),
				aboutTab:    append(parts, logo, brand, release, aboutStart, aboutDirection, aboutFolders, aboutLog, aboutKey, limits),
			}
		}
		for _, dpi := range []int{96, 120, 144, 168, 192, 240, 288} {
			// Client areas after the taskbar and the non-client frame.
			for _, size := range [][2]int{{640, 426}, {736, 560}, {740, 494}, {1000, 676}, {1340, 690}, {1868, 956}, {2530, 1301}, {3780, 2020}} {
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
				for tab, visible := range pages {
					checkVisibleParts(t, s, tab, scale, l, visible)
				}
			}
		}
	}
}

func checkVisibleParts(t *testing.T, s screen, tab part, scale int, l layout, want []part) {
	t.Helper()
	for p := topBar; p <= cancelBatch; p++ {
		switch p {
		case topBar, workCard, formCard, footer, caution, badge:
			continue // painted backgrounds contain other parts
		}
		if l.visible(s, tab, p) != slices.Contains(want, p) {
			t.Fatalf("screen %d tab %d wrong visibility for part %d", s, tab, p)
		}
	}
	if s.workspace() && (l.visible(s, tab, caution) != (tab == settingsTab) ||
		l.visible(s, tab, badge) != (tab == settingsTab && s == mainScreen)) {
		t.Fatal("key or risk background on wrong page")
	}
	for i, p := range want {
		a := l[p].scaled(scale)
		for _, q := range want[:i] {
			b := l[q].scaled(scale)
			if a.x < b.right() && b.x < a.right() && a.y < b.bottom() && b.y < a.bottom() {
				t.Fatalf("screen %d tab %d at %d DPI: %d and %d overlap: %+v %+v", s, tab, scale, p, q, a, b)
			}
		}
	}
}

func TestUIWorkspaceResize(t *testing.T) {
	mw, mh := mainScreen.minimum()
	for _, w := range []int{mw, mw + 1, 900, 1151, 1919, 2560} {
		prevLog, prevInput, prevTable := 0, 0, 0
		for h := mh; h <= 1800; h++ {
			l := mainScreen.arrange(w, h)
			a, b, log := l[nameInput], l[nameOutput], l[logText]
			if a.y != b.y || a.h != b.h || a.w > b.w || b.w-a.w > 1 || a.right()+16 != b.x ||
				a.x != log.x || b.right() != log.right() || b.right() != l[clearNames].right() ||
				l[inputTitle].x != a.x || l[outputTitle].x != b.x || l[decode].y != l[copyNames].y || l[copyNames].y != l[clearNames].y {
				t.Fatalf("unaligned at %d x %d", w, h)
			}
			path, choose, card, table, run := l[pathInput], l[choosePath], l[workCard], l[fileTable], l[execute]
			if path.x != card.x || path.w < 540 || path.right() >= choose.x || path.y != choose.y ||
				path.bottom() != choose.bottom() || choose.right() != card.right() || path.bottom() >= card.y ||
				table.y < l[fileTab].bottom() || table.bottom() > card.bottom() || l[limits].bottom() > card.bottom() ||
				card.bottom() > l[progress].y || l[progress].bottom() > l[encryptMode].y ||
				l[folderNames].bottom() > run.y || run.x != card.x || run.w != card.w || run.h < 48 || run.bottom() > h ||
				a.h < 72 || log.h < 240 || table.h < 260 || a.h < prevInput || log.h < prevLog || table.h < prevTable {
				t.Fatalf("insufficient room at %d x %d", w, h)
			}
			prevLog, prevInput, prevTable = log.h, a.h, table.h
		}
	}
}

func TestUIButtonPhysicalBounds(t *testing.T) {
	checked, oldDifferences := 0, 0
	for s := welcomeScreen; s <= noticeScreen; s++ {
		layout := s.arrange(s.size())
		for _, id := range []part{forget, generate, enterKey, choosePath, fileTab, logTab, settingsTab, aboutTab, removeRows, clearRows, copyLog, clearLog, execute, decode, copyNames, clearNames, copyKey, accept, dismiss, cancelBatch} {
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
