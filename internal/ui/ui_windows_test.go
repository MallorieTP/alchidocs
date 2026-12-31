package ui

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetWindowText = user32.NewProc("GetWindowTextW")
	procIsWindow      = user32.NewProc("IsWindow")
)

func windowText(hwnd windows.HWND) string {
	buf := make([]uint16, 200)
	procGetWindowText.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

func isWindow(hwnd windows.HWND) bool {
	r, _, _ := procIsWindow.Call(uintptr(hwnd))
	return r != 0
}

// Windows refuse un texte qui contient un caractère nul : un fichier de réglages
// rempli de zéros donnerait un message jamais affiché.
func TestBoxTextCaractereNul(t *testing.T) {
	for message, want := range map[string]string{
		"clé inconnue « \x00\x00 ».": "clé inconnue « \uFFFD\uFFFD ».",
		"Été : 1 PDF créé 🚚":         "Été : 1 PDF créé 🚚",
	} {
		text, err := boxText(message)
		if err != nil {
			t.Errorf("%q : %v", message, err)
			continue
		}
		if got := windows.UTF16PtrToString(text); got != want {
			t.Errorf("%q donne %q, attendu %q", message, got, want)
		}
	}
}

// Ouvre vraiment la fenêtre d'avancement, moins d'une seconde.
func TestFenetreAvancement(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_FENETRES") != "1" {
		t.Skip("ouvre une vraie fenêtre : mettez ALCHIDOCS_ESSAI_FENETRES=1 pour lancer cet essai")
	}
	w := &Windows{}
	w.CloseProgress() // rien d'ouvert : sans effet

	w.Progress(0, 12)
	p := w.progress
	if p == nil {
		t.Fatal("fenêtre refusée")
	}
	start := windowDPI(p.hwnd)
	verifyControls(t, p.hwnd, start)
	var target rect
	procGetWindowRect.Call(uintptr(p.hwnd), uintptr(unsafe.Pointer(&target)))
	for _, dpi := range []density{120, 144, 192, start} {
		procSendMessage.Call(uintptr(p.hwnd), wmDPIChanged, uintptr(dpi)*0x10001, uintptr(unsafe.Pointer(&target)))
		if dpi >= start {
			verifyControls(t, p.hwnd, dpi)
		}
	}
	if got := windowText(p.hwnd); got != "Alchidocs" {
		t.Errorf("titre %q", got)
	}
	if got := windowText(p.patience); got != "Merci de patienter." {
		t.Errorf("seconde ligne %q", got)
	}
	if got := windowText(p.line); got != "Conversion en cours… 0 sur 12" {
		t.Errorf("première ligne %q", got)
	}
	for _, done := range []int{3, 12} {
		w.Progress(done, 12)
		if got, want := windowText(p.line), progressText(done, 12); got != want {
			t.Errorf("première ligne %q, attendu %q", got, want)
		}
	}
	if w.progress != p {
		t.Error("une seconde fenêtre s'est ouverte")
	}
	procSendMessage.Call(uintptr(p.hwnd), wmClose, 0, 0)
	if !isWindow(p.hwnd) {
		t.Error("la fenêtre s'est fermée sur WM_CLOSE")
	}

	w.CloseProgress()
	w.CloseProgress()
	if isWindow(p.hwnd) {
		t.Error("fenêtre encore ouverte")
	}
	select {
	case <-p.closed:
	default:
		t.Error("le thread de la fenêtre tourne encore")
	}
}
