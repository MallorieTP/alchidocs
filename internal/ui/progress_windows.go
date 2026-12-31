package ui

import (
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procAdjustWindowRect = user32.NewProc("AdjustWindowRect")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procLoadCursor       = user32.NewProc("LoadCursorW")
	procPostMessage      = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procSendMessage      = user32.NewProc("SendMessageW")
	procSetWindowText    = user32.NewProc("SetWindowTextW")
	procShowWindow       = user32.NewProc("ShowWindow")
	procGetStockObject   = gdi32.NewProc("GetStockObject")
)

const (
	wsCaption = 0x00C00000 // WS_OVERLAPPED vaut 0
	wsChild   = 0x40000000
	wsVisible = 0x10000000

	wmClose     = 0x0010
	wmSetFont   = 0x0030
	wmFinish    = 0x8000 // WM_APP : message privé, ferme la fenêtre
	swShow      = 5
	smCXScreen  = 0
	smCYScreen  = 1
	idcArrow    = 32512
	color3DFace = 15
	guiFont     = 17 // DEFAULT_GUI_FONT
)

type wndClassEx struct {
	size, style            uint32
	wndProc                uintptr
	clsExtra, wndExtra     int32
	instance, icon, cursor windows.Handle
	background             windows.Handle
	menuName, className    *uint16
	iconSmall              windows.Handle
}

type message struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
}

type rect struct{ left, top, right, bottom int32 }

// progressWindow est la petite fenêtre d'avancement. Elle vit sur son propre
// thread, qui seul la crée, traite ses messages et la détruit.
type progressWindow struct {
	hwnd, line, patience windows.HWND
	font                 messageFont
	longest              string
	closed               chan struct{} // fermé quand le thread a fini
}

// openProgress ouvre la fenêtre et rend la main une fois qu'elle existe ; nil si
// Windows la refuse.
func openProgress(text, longest string) *progressWindow {
	prepareDisplay()
	p := &progressWindow{longest: longest, closed: make(chan struct{})}
	created := make(chan bool)
	go func() {
		// Sans UnlockOSThread : le thread s'arrête avec la goroutine.
		runtime.LockOSThread()
		defer close(p.closed)
		ok := p.create(text)
		if ok {
			defer progressWindows.Delete(p.hwnd)
			defer func() { p.font.release() }()
		}
		created <- ok
		if !ok {
			return
		}
		var m message
		for {
			// 0 : WM_QUIT ; -1 : erreur.
			if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
				return
			}
			procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	if !<-created {
		return nil
	}
	return p
}

// setText peut être appelé de n'importe quel thread : Windows transmet le texte
// au thread de la fenêtre.
func (p *progressWindow) setText(text string) { setWindowText(p.line, text) }

// close ferme la fenêtre et attend la fin de son thread.
func (p *progressWindow) close() {
	if ok, _, _ := procPostMessage.Call(uintptr(p.hwnd), wmFinish, 0, 0); ok != 0 {
		<-p.closed
	}
}

// Chaque fenêtre d'avancement a son propre fil d'exécution.
var progressWindows sync.Map

func windowProc(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmDPIChanged:
		if value, ok := progressWindows.Load(hwnd); ok {
			p := value.(*progressWindow)
			p.arrange(density(wParam&lowWordMask), false, lParam)
			return 0
		}
	case wmClose: // Alt+F4 ou la barre des tâches : ne se ferme pas par mégarde
		return 0
	case wmFinish:
		procDestroyWindow.Call(uintptr(hwnd))
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

// progressClass enregistre une seule fois la classe de la fenêtre.
var progressClass = sync.OnceValue(func() *uint16 {
	return registerClass("AlchidocsAvancement", windows.NewCallback(windowProc))
})

// registerClass rend nil en cas d'échec.
func registerClass(className string, wndProc uintptr) *uint16 {
	name, err := windows.UTF16PtrFromString(className)
	if err != nil {
		return nil
	}
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	c := wndClassEx{
		wndProc:    wndProc,
		instance:   instance(),
		cursor:     windows.Handle(cursor),
		background: color3DFace + 1,
		className:  name,
	}
	c.size = uint32(unsafe.Sizeof(c))
	if atom, _, _ := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&c))); atom == 0 {
		return nil
	}
	return name
}

// instance rend le module de l'exécutable.
func instance() windows.Handle {
	var h windows.Handle
	_ = windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &h)
	return h
}

// create crée la fenêtre et ses deux lignes.
func (p *progressWindow) create(text string) bool {
	p.hwnd = createTopWindow(progressClass(), wsCaption)
	if p.hwnd == 0 {
		return false
	}
	p.line = createControl("STATIC", text, 0, p.hwnd, 0)
	p.patience = createControl("STATIC", "Merci de patienter.", 0, p.hwnd, 0)
	if p.line == 0 || p.patience == 0 {
		procDestroyWindow.Call(uintptr(p.hwnd))
		return false
	}
	progressWindows.Store(p.hwnd, p)
	p.arrange(windowDPI(p.hwnd), true, 0)
	procShowWindow.Call(uintptr(p.hwnd), swShow)
	return true
}

func (p *progressWindow) arrange(dpi density, initial bool, suggested uintptr) {
	old := p.font
	p.font = loadFont(dpi)
	width, height := p.font.measure(p.longest, 0)
	l := layoutProgress(dpi, max(dpi.px(17), height), width)
	p.font.place(p.line, l.line)
	p.font.place(p.patience, l.patience)
	frameFor(p.hwnd, wsCaption, dpi, suggested).place(p.hwnd, l.width, l.height, initial)
	old.release()
}

// La fenêtre reste masquée jusqu'au placement de tous ses contrôles.
func createControl(class, text string, style uint32, parent windows.HWND, id uint16) windows.HWND {
	name, err := windows.UTF16PtrFromString(class)
	if err != nil {
		return 0
	}
	return createWindow(name, text, wsChild|wsVisible|style, 0, 0, 1, 1, parent, id)
}

func createWindow(class *uint16, text string, style uint32, x, y, w, h int32, parent windows.HWND, id uint16) windows.HWND {
	s, err := boxText(text)
	if err != nil {
		return 0
	}
	hwnd, _, _ := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(s)), uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), uintptr(parent), uintptr(id), uintptr(instance()), 0)
	return windows.HWND(hwnd)
}

func setWindowText(hwnd windows.HWND, text string) {
	if s, err := boxText(text); err == nil {
		procSetWindowText.Call(uintptr(hwnd), uintptr(unsafe.Pointer(s)))
	}
}
