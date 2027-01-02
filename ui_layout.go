package main

// All layout coordinates are client-area units at 96 DPI. Round shared edges
// only once, when placing controls or painting their backgrounds.
type uiBox struct{ x, y, w, h int }

func (b uiBox) right() int  { return b.x + b.w }
func (b uiBox) bottom() int { return b.y + b.h }
func (b uiBox) inset(dx, dy int) uiBox {
	return uiBox{b.x + dx, b.y + dy, b.w - 2*dx, b.h - 2*dy}
}

func pixels(n, dpi int) int { return (n*dpi + 48) / 96 }
func (b uiBox) scaled(dpi int) uiBox {
	x, y := pixels(b.x, dpi), pixels(b.y, dpi)
	return uiBox{x, y, pixels(b.right(), dpi) - x, pixels(b.bottom(), dpi) - y}
}

// Win32 RECT, in device pixels. DRAWITEMSTRUCT already contains the actual
// control edges. Only the focus inset needs to be scaled.
type rect struct{ Left, Top, Right, Bottom int32 }

func (bounds rect) buttonBoxes(scale int) (face, focus uiBox) {
	face = uiBox{int(bounds.Left), int(bounds.Top), int(bounds.Right - bounds.Left), int(bounds.Bottom - bounds.Top)}
	inset := max(1, pixels(3, scale))
	return face, face.inset(inset, inset)
}

type screen int

const (
	welcomeScreen screen = iota + 1
	mainScreen
	noKeyScreen
	saveScreen
	inputScreen
	mixedScreen
	conflictScreen
	shortenScreen
	noticeScreen
)

func (s screen) workspace() bool { return s == mainScreen || s == noKeyScreen }

func (s screen) size() (w, h int) {
	switch s {
	case welcomeScreen:
		return 672, 342
	case mainScreen, noKeyScreen:
		return 900, 736
	case saveScreen:
		return 668, 348
	case inputScreen:
		return 668, 286
	case mixedScreen:
		return 612, 272
	case conflictScreen:
		return 728, 420
	case shortenScreen:
		return 756, 546
	case noticeScreen:
		return 668, 326
	default:
		panic("unknown screen")
	}
}

func (s screen) minimum() (int, int) {
	if s.workspace() {
		return 760, 620
	}
	return s.size()
}

// Prefer the monitor DPI. First reduce the spare space in the flexible rows.
// Only fit the scale itself if even the minimum cannot fit the work area.
func (s screen) fit(dpi, availableW, availableH int) (scale, w, h int) {
	mw, mh := s.minimum()
	// Invert pixels' nearest-pixel rounding. Rechecking the fitted size
	// during WM_SIZE must not lose another DPI unit.
	scale = max(1, min(dpi, (availableW*96+47)/mw, (availableH*96+47)/mh))
	w, h = s.size()
	return scale, min(availableW, pixels(w, scale)), min(availableH, pixels(h, scale))
}

type part int

const (
	topBar part = iota
	logo
	brand
	release
	badge
	keyState
	forget
	generate
	enterKey
	caution
	risk
	dropZone
	dropIcon
	dropTitle
	dropNote
	files
	folder
	stop
	limits
	namesCard
	namesTitle
	namesHint
	decode
	copyNames
	clearNames
	inputTitle
	outputTitle
	nameInput
	nameOutput
	logCard
	logTitle
	progress
	logText
	formCard
	formTitle
	instructions
	keyText
	keyHint
	copyKey
	countFiles
	countDirs
	items
	currentPath
	shortTitle
	shortInput
	footer
	accept
	dismiss
	cancelBatch
)

type layout map[part]uiBox

func (s screen) arrange(w, h int) layout {
	l := layout{}
	if s == welcomeScreen || s.workspace() {
		l[topBar] = uiBox{0, 0, w, 68}
		l[logo] = uiBox{24, 16, 36, 36}
		l[brand] = uiBox{70, 13, 144, 42}
		l[release] = uiBox{216, 16, 76, 36}
		l[caution] = uiBox{24, 80, w - 48, 36}
		switch s {
		case welcomeScreen:
			l[keyState] = uiBox{w - 220, 16, 196, 36}
			l[formCard] = uiBox{24, 88, w - 48, 174}
			l[formTitle] = uiBox{44, 106, w - 88, 34}
			l[instructions] = uiBox{44, 144, w - 88, 26}
			l[generate] = uiBox{w/2 - 230, 192, 222, 44}
			l[enterKey] = uiBox{w/2 + 8, 192, 222, 44}
			l[caution] = uiBox{24, 278, w - 48, 40}
		case mainScreen:
			l[badge] = uiBox{w - 454, 16, 314, 36}
			l[keyState] = uiBox{w - 424, 18, 276, 32}
			l[forget] = uiBox{w - 128, 16, 104, 36}
		case noKeyScreen:
			l[keyState] = uiBox{w - 430, 16, 130, 36}
			l[generate] = uiBox{w - 284, 16, 118, 36}
			l[enterKey] = uiBox{w - 156, 16, 132, 36}
		}
		b := l[caution]
		l[risk] = uiBox{b.x + 40, b.y + 2, b.w - 52, b.h - 4}
		if s == welcomeScreen {
			return l
		}

		_, mh := s.minimum()
		spare := max(0, h-mh)
		extra := min(40, spare/4)
		drop := uiBox{24, 128, w - 48, 140 + extra}
		l[dropZone] = drop
		top := drop.y + 16 + extra/2
		l[dropIcon] = uiBox{w/2 - 130, top + 2, 26, 26}
		l[dropTitle] = uiBox{w/2 - 92, top, 246, 30}
		l[dropNote] = uiBox{44, top + 34, w - 88, 24}
		l[files] = uiBox{w/2 - 189, top + 70, 118, 38}
		l[folder] = uiBox{w/2 - 61, top + 70, 132, 38}
		l[stop] = uiBox{w/2 + 81, top + 70, 108, 38}
		l[limits] = uiBox{24, drop.bottom() + 2, w - 48, 30}

		names := uiBox{24, drop.bottom() + 36, w - 48, 168 + min(200, (spare-extra)*2/5)}
		l[namesCard] = names
		x, y, right := names.x+20, names.y+12, names.right()-20
		l[namesTitle] = uiBox{x, y, 104, 36}
		l[namesHint] = uiBox{x + 110, y, right - x - 424, 36}
		l[decode] = uiBox{right - 304, y, 104, 36}
		l[copyNames] = uiBox{right - 190, y, 104, 36}
		l[clearNames] = uiBox{right - 76, y, 76, 36}
		mid := w / 2
		l[inputTitle] = uiBox{x, y + 40, mid - 8 - x, 24}
		l[outputTitle] = uiBox{mid + 8, y + 40, right - mid - 8, 24}
		l[nameInput] = uiBox{x, y + 68, mid - 8 - x, names.h - 96}
		l[nameOutput] = uiBox{mid + 8, y + 68, right - mid - 8, names.h - 96}

		y = names.bottom() + 12
		l[logCard] = uiBox{24, y, w - 48, h - y - 16}
		l[logTitle] = uiBox{x, y + 8, 96, 32}
		l[progress] = uiBox{x + 112, y + 8, right - x - 112, 32}
		l[logText] = uiBox{x, y + 56, right - x, h - y - 84}
		return l
	}

	l[footer] = uiBox{0, h - 78, w, 78}
	if s == noticeScreen {
		l[formTitle] = uiBox{24, 18, w - 48, 38}
		l[items] = uiBox{24, 68, w - 48, h - 168}
		l[accept] = uiBox{w - 136, h - 58, 112, 38}
		return l
	}
	l[accept] = uiBox{w - 326, h - 58, 176, 38}
	l[dismiss] = uiBox{w - 140, h - 58, 112, 38}
	l[formTitle] = uiBox{24, 18, w - 48, 38}
	l[instructions] = uiBox{24, 62, w - 48, 28}
	switch s {
	case saveScreen:
		l[caution] = uiBox{24, 66, w - 48, 40}
		l[instructions] = uiBox{64, 68, w - 100, 36}
		l[keyText] = uiBox{24, 122, w - 48, 76}
		l[keyHint] = uiBox{24, 214, w - 206, 36}
		l[copyKey] = uiBox{w - 148, 214, 124, 36}
	case inputScreen:
		l[keyText] = uiBox{24, 106, w - 48, 80}
	case mixedScreen:
		l[formCard] = uiBox{24, 68, w - 48, 76}
		l[countFiles] = uiBox{40, 78, w - 80, 26}
		l[countDirs] = uiBox{40, 108, w - 80, 26}
		l[instructions] = uiBox{24, 152, w - 48, 28}
		l[accept] = uiBox{24, h - 58, 166, 38}
		l[dismiss] = uiBox{200, h - 58, 166, 38}
		l[cancelBatch] = uiBox{w - 146, h - 58, 122, 38}
	case conflictScreen:
		l[items] = uiBox{24, 106, w - 48, h - 206}
	case shortenScreen:
		l[items] = uiBox{24, 106, w - 48, 154}
		l[currentPath] = uiBox{24, 274, w - 48, 68}
		l[shortTitle] = uiBox{24, 356, w - 48, 28}
		l[shortInput] = uiBox{24, 394, w - 48, 46}
	}
	return l
}
