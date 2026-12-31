package ui

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"alchidocs/internal/cli"
	"alchidocs/internal/run"
)

var (
	setDPIContext   = user32.NewProc("SetProcessDpiAwarenessContext")
	setDPIAwareness = windows.NewLazySystemDLL("shcore.dll").NewProc("SetProcessDpiAwareness")
	setDPIAware     = user32.NewProc("SetProcessDPIAware")
	getWindowDPI    = user32.NewProc("GetDpiForWindow")
	adjustForDPI    = user32.NewProc("AdjustWindowRectExForDpi")
	systemParams    = user32.NewProc("SystemParametersInfoW")
	paramsForDPI    = user32.NewProc("SystemParametersInfoForDpi")
	drawText        = user32.NewProc("DrawTextW")
	createFont      = gdi32.NewProc("CreateFontIndirectW")
	deleteObject    = gdi32.NewProc("DeleteObject")
	deviceCaps      = gdi32.NewProc("GetDeviceCaps")
	monitorFromRect = user32.NewProc("MonitorFromRect")
	getMonitorInfo  = user32.NewProc("GetMonitorInfoW")
	copyRect        = windows.NewLazySystemDLL("kernel32.dll").NewProc("RtlMoveMemory")
)

const wmDPIChanged = 0x02e0

// À appeler avant COM et avant la première fenêtre du processus.
var prepareDisplay = sync.OnceFunc(func() {
	if setDPIContext.Find() == nil {
		if ok, _, _ := setDPIContext.Call(^uintptr(3)); ok != 0 { // Par moniteur, version 2 (-4).
			return
		}
	}
	if setDPIAwareness.Find() == nil {
		if hr, _, _ := setDPIAwareness.Call(2); int32(hr) >= 0 {
			return
		}
	}
	if setDPIAware.Find() == nil {
		setDPIAware.Call()
	}
})

func systemDPI() density {
	const logPixelsY = 90
	dc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, dc)
	if dpi, _, _ := deviceCaps.Call(dc, logPixelsY); dpi != 0 {
		return density(dpi)
	}
	return 96
}

func windowDPI(hwnd windows.HWND) density {
	if getWindowDPI.Find() == nil {
		if dpi, _, _ := getWindowDPI.Call(uintptr(hwnd)); dpi != 0 {
			return density(dpi)
		}
	}
	return systemDPI()
}

// Structures LOGFONTW et NONCLIENTMETRICSW de Windows.
type logFont struct {
	height, width, escapement, orientation, weight       int32
	italic, underline, strikeOut, charset                byte
	outPrecision, clipPrecision, quality, pitchAndFamily byte
	face                                                 [32]uint16
}

type nonClientMetrics struct {
	size                                                           uint32
	border, scrollWidth, scrollHeight, captionWidth, captionHeight int32
	caption                                                        logFont
	smallWidth, smallHeight                                        int32
	smallCaption                                                   logFont
	menuWidth, menuHeight                                          int32
	menu, status, message                                          logFont
	paddedBorder                                                   int32
}

type messageFont struct {
	handle uintptr
	owned  bool
}

func loadFont(dpi density) messageFont {
	const getNonClientMetrics = 0x0029
	var m nonClientMetrics
	m.size = uint32(unsafe.Sizeof(m))
	var ok uintptr
	if paramsForDPI.Find() == nil {
		ok, _, _ = paramsForDPI.Call(getNonClientMetrics, uintptr(m.size), uintptr(unsafe.Pointer(&m)), 0, uintptr(dpi))
	}
	if ok == 0 {
		ok, _, _ = systemParams.Call(getNonClientMetrics, uintptr(m.size), uintptr(unsafe.Pointer(&m)), 0)
		base := int32(systemDPI())
		m.message.height = m.message.height * int32(dpi) / base
		m.message.width = m.message.width * int32(dpi) / base
	}
	if ok != 0 {
		if h, _, _ := createFont.Call(uintptr(unsafe.Pointer(&m.message))); h != 0 {
			return messageFont{h, true}
		}
	}
	h, _, _ := procGetStockObject.Call(guiFont)
	return messageFont{h, false}
}

func (font messageFont) release() {
	if font.owned {
		deleteObject.Call(font.handle)
	}
}

// Mesurer avec la police affectée aux contrôles. Une largeur positive
// demande le retour à la ligne des champs de texte statiques.
func (font messageFont) measure(text string, width int32) (int32, int32) {
	s, err := windows.UTF16FromString(text)
	if err != nil || len(s) == 1 {
		return 0, 0
	}
	dc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, dc)
	old, _, _ := procSelectObject.Call(dc, font.handle)
	defer procSelectObject.Call(dc, old)
	if width > 0 {
		const wordBreak, calcRect, noPrefix, editControl = 0x10, 0x400, 0x800, 0x2000
		r := rect{right: width}
		drawText.Call(dc, uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)-1), uintptr(unsafe.Pointer(&r)), wordBreak|calcRect|noPrefix|editControl)
		return r.right, r.bottom
	}
	var size struct{ x, y int32 }
	procGetTextExtent.Call(dc, uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)-1), uintptr(unsafe.Pointer(&size)))
	return size.x, size.y
}

func (font messageFont) width(text string) int32 {
	w, _ := font.measure(text, 0)
	return w
}

func (font messageFont) shown(path string, width int32) string {
	return cli.ShortPath(run.Visible(path), func(s string) bool { return font.width(s) <= width })
}

func (font messageFont) place(hwnd windows.HWND, p position) {
	procSendMessage.Call(uintptr(hwnd), wmSetFont, font.handle, 1)
	procSetWindowPos.Call(uintptr(hwnd), 0, uintptr(p.x), uintptr(p.y), uintptr(p.w), uintptr(p.h), swpNoZOrder|swpNoActivate)
}

var screenCenter = func() (int32, int32) {
	w, _, _ := procGetSystemMetrics.Call(smCXScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYScreen)
	return int32(w) / 2, int32(h) / 2
}

// Une fenêtre encore invisible permet de connaître son écran avant de
// calculer les dimensions du contenu et celles du cadre.
func createTopWindow(class *uint16, style uint32) windows.HWND {
	if class == nil {
		return 0
	}
	x, y := screenCenter()
	return createWindow(class, title, style, x, y, 1, 1, 0, 0)
}

// L'espace disponible exclut la barre des tâches et le cadre de la fenêtre.
type windowFrame struct {
	origin                    rect
	work                      rect
	borderWidth, borderHeight int32
}

func frameFor(hwnd windows.HWND, style uint32, dpi density, suggested uintptr) windowFrame {
	var info struct {
		size          uint32
		monitor, work rect
		flags         uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	const nearest = 2
	// Pendant WM_DPICHANGED, la fenêtre peut être encore sur l'ancien écran.
	var origin rect
	if suggested != 0 {
		copyRect.Call(uintptr(unsafe.Pointer(&origin)), suggested, unsafe.Sizeof(origin))
	} else {
		procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&origin)))
	}
	monitor, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&origin)), nearest)
	getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	var r rect
	var ok uintptr
	if adjustForDPI.Find() == nil {
		ok, _, _ = adjustForDPI.Call(uintptr(unsafe.Pointer(&r)), uintptr(style), 0, 0, uintptr(dpi))
	}
	if ok == 0 {
		procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&r)), uintptr(style), 0)
	}
	return windowFrame{origin, info.work, r.right - r.left, r.bottom - r.top}
}

// Windows propose la nouvelle origine au changement d'écran. Garder les
// boutons accessibles aussi quand une liste d'avertissements s'allonge.
func (frame windowFrame) place(hwnd windows.HWND, width, height int32, initial bool) {
	w, h := width+frame.borderWidth, height+frame.borderHeight
	a := frame.work
	r := frame.origin
	if initial && a.right > a.left {
		r.left, r.top = (a.left+a.right-w)/2, (a.top+a.bottom-h)/2
	}
	if a.right > a.left && a.bottom > a.top {
		r.left = max(a.left, min(r.left, a.right-w))
		r.top = max(a.top, min(r.top, a.bottom-h))
	}
	procSetWindowPos.Call(uintptr(hwnd), 0, uintptr(r.left), uintptr(r.top), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
}
