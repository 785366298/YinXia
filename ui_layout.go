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
		return 924, 650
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
		return 736, 560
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
	pathInput
	choosePath
	workCard
	fileTab
	logTab
	settingsTab
	aboutTab
	fileTable
	removeRows
	clearRows
	copyLog
	clearLog
	deletion
	encryptMode
	decryptMode
	fileNames
	folderNames
	execute
	limits
	aboutStart
	aboutDirection
	aboutFolders
	aboutKey
	aboutLog
	namesTitle
	namesHint
	decode
	copyNames
	clearNames
	inputTitle
	outputTitle
	nameInput
	nameOutput
	progress
	progressTrack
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

func (l layout) visible(s screen, tab, p part) bool {
	_, present := l[p]
	return present && (!s.workspace() || p.page() == 0 || p.page() == tab)
}

// Controls stay alive on tab changes. A hidden control does not participate
// in painting, focus navigation or hit testing on the other pages.
func (p part) page() part {
	switch p {
	case fileTable, removeRows, clearRows:
		return fileTab
	case logText, copyLog, clearLog:
		return logTab
	case badge, keyState, forget, generate, enterKey, caution, risk, namesTitle, namesHint, decode, copyNames, clearNames, inputTitle, outputTitle, nameInput, nameOutput:
		return settingsTab
	case logo, brand, release, limits, aboutStart, aboutDirection, aboutFolders, aboutKey, aboutLog:
		return aboutTab
	}
	return 0
}

func (s screen) workspaceLayout(w, h int) layout {
	l := layout{}
	l[pathInput] = uiBox{24, 20, w - 196, 44}
	l[choosePath] = uiBox{w - 160, 20, 136, 44}
	card := uiBox{24, 80, w - 48, h - 230}
	l[workCard] = card
	x, right := card.x+20, card.right()-20
	for i, p := range []part{fileTab, logTab, settingsTab, aboutTab} {
		l[p] = uiBox{x - 10 + i*100, card.y + 4, 100, 50}
	}
	for _, p := range []part{removeRows, copyLog} {
		l[p] = uiBox{right - 210, card.y + 11, 100, 34}
	}
	for _, p := range []part{clearRows, clearLog} {
		l[p] = uiBox{right - 100, card.y + 11, 100, 34}
	}
	y, end := card.y+70, card.bottom()-18
	l[fileTable] = uiBox{card.x + 1, card.y + 55, card.w - 2, card.h - 64}
	l[logText] = uiBox{x, y, right - x, end - y}

	l[keyState] = uiBox{x, y, 240, 36}
	if s == mainScreen {
		l[badge] = uiBox{x, y, 322, 36}
		l[keyState] = uiBox{x + 32, y + 2, 278, 32}
		l[forget] = uiBox{right - 108, y, 108, 36}
	} else {
		l[generate] = uiBox{right - 260, y, 118, 36}
		l[enterKey] = uiBox{right - 132, y, 132, 36}
	}
	l[caution] = uiBox{x, y + 48, right - x, 38}
	l[risk] = uiBox{x + 40, y + 50, right - x - 50, 34}
	y += 100
	l[namesTitle] = uiBox{x, y, 102, 36}
	l[namesHint] = uiBox{x + 108, y, right - x - 422, 36}
	l[decode] = uiBox{right - 304, y, 104, 36}
	l[copyNames] = uiBox{right - 190, y, 104, 36}
	l[clearNames] = uiBox{right - 76, y, 76, 36}
	mid := w / 2
	l[inputTitle] = uiBox{x, y + 40, mid - 8 - x, 24}
	l[outputTitle] = uiBox{mid + 8, y + 40, right - mid - 8, 24}
	l[nameInput] = uiBox{x, y + 68, mid - 8 - x, end - y - 68}
	l[nameOutput] = uiBox{mid + 8, y + 68, right - mid - 8, end - y - 68}

	y = card.y + 74 + min(24, (h-560)/5)
	l[logo] = uiBox{x + 4, y, 44, 44}
	l[brand] = uiBox{x + 62, y, 152, 44}
	l[release] = uiBox{x + 218, y, 104, 44}
	for i, p := range []part{aboutStart, aboutDirection, aboutFolders, aboutLog, aboutKey, limits} {
		l[p] = uiBox{x + 4, y + 58 + i*min(39, 29+(h-560)/10), right - x - 8, 28}
	}

	l[deletion] = uiBox{26, h - 145, 320, 30}
	l[progress] = uiBox{356, h - 145, w - 382, 30}
	l[progressTrack] = uiBox{card.x, h - 113, card.w, 3}
	l[encryptMode] = uiBox{28, h - 108, 88, 32}
	l[decryptMode] = uiBox{126, h - 108, 88, 32}
	l[fileNames] = uiBox{w - 350, h - 108, 174, 32}
	l[folderNames] = uiBox{w - 152, h - 108, 128, 32}
	l[execute] = uiBox{24, h - 68, w - 48, 48}
	return l
}

func (s screen) arrange(w, h int) layout {
	if s.workspace() {
		return s.workspaceLayout(w, h)
	}
	l := layout{}
	if s == welcomeScreen {
		l[topBar] = uiBox{0, 0, w, 68}
		l[logo] = uiBox{24, 16, 36, 36}
		l[brand] = uiBox{70, 13, 144, 42}
		l[release] = uiBox{216, 16, 76, 36}
		l[keyState] = uiBox{w - 220, 16, 196, 36}
		l[formCard] = uiBox{24, 88, w - 48, 174}
		l[formTitle] = uiBox{44, 106, w - 88, 34}
		l[instructions] = uiBox{44, 144, w - 88, 26}
		l[generate] = uiBox{w/2 - 230, 192, 222, 44}
		l[enterKey] = uiBox{w/2 + 8, 192, 222, 44}
		l[caution] = uiBox{24, 278, w - 48, 40}
		l[risk] = uiBox{64, 280, w - 100, 36}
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
