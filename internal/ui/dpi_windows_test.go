package ui

import (
	"os"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"alchidocs/internal/cli"
)

func TestPoliceSysteme(t *testing.T) {
	if unsafe.Sizeof(nonClientMetrics{}) != 504 || unsafe.Sizeof(logFont{}) != 92 {
		t.Fatal("La taille des structures de police Windows est incorrecte.")
	}
	prepareDisplay()
	var previous int32
	for _, dpi := range []density{96, 120, 144, 192} {
		font := loadFont(dpi)
		defer font.release()
		_, h := font.measure("Ag", 0)
		if !font.owned || h <= previous {
			t.Errorf("La police des messages ne grandit pas à %d ppp. Hauteur obtenue %d.", dpi, h)
		}
		previous = h
	}
}

// Mesure les contrôles réellement créés, y compris la liste repliée dont
// Windows choisit la hauteur. Le texte des champs peut être raccourci.
func verifyControls(t *testing.T, hwnd windows.HWND, dpi density) {
	t.Helper()
	const wmGetFont = 0x0031
	var client rect
	user32.NewProc("GetClientRect").Call(uintptr(hwnd), uintptr(unsafe.Pointer(&client)))
	user32.NewProc("MapWindowPoints").Call(uintptr(hwnd), 0, uintptr(unsafe.Pointer(&client)), 2)
	var boxes []position
	var common uintptr
	for i, child := range children(hwnd) {
		font, _, _ := procSendMessage.Call(uintptr(child), wmGetFont, 0, 0)
		if font == 0 || i > 0 && font != common {
			t.Errorf("Le contrôle %d ne partage pas la police des messages.", i)
		}
		common = font
		var b rect
		procGetWindowRect.Call(uintptr(child), uintptr(unsafe.Pointer(&b)))
		if b.bottom != b.top {
			// Les phrases peuvent occuper plusieurs lignes, les autres
			// contrôles doivent afficher leur texte sur une seule.
			text := windowText(child)
			face := messageFont{handle: font}
			if face.width(text) > b.right-b.left {
				_, height := face.measure(text, b.right-b.left)
				if height > b.bottom-b.top {
					t.Errorf("À %d ppp, le texte du contrôle %d est trop haut.", dpi, i)
				}
			}
			boxes = append(boxes, position{b.left - client.left, b.top - client.top, b.right - b.left, b.bottom - b.top})
		}
	}
	w, h := client.right-client.left, client.bottom-client.top
	checkPositions(t, dpi, w, h, boxes)
	t.Logf("À %d ppp, %d contrôles occupent une zone de %d × %d pixels.", dpi, len(boxes), w, h)
}

func TestFenetreChangementEchelle(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_FENETRES") != "1" {
		t.Skip("Cet essai ouvre une vraie fenêtre.")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	calls := 0
	initial := cli.Form{In: "Images", Out: "PDF", Group: true, Report: "suivi.csv"}
	f, err := openForm(initial, func(cli.Form) (string, bool) {
		calls++
		return "4 fichiers à convertir.", true
	})
	if err != nil {
		t.Fatal(err)
	}
	defer f.destroy()
	start := f.dpi
	verifyControls(t, f.hwnd, start)
	var original rect
	procGetWindowRect.Call(uintptr(f.hwnd), uintptr(unsafe.Pointer(&original)))
	// Simuler la notification sans modifier les réglages de l'écran.
	for _, dpi := range []density{96, 120, 144, 192, start} {
		target := original
		target.left -= (original.right - original.left) * (int32(dpi) - int32(start)) / (2 * int32(start))
		target.top -= (original.bottom - original.top) * (int32(dpi) - int32(start)) / (2 * int32(start))
		target.right += original.left - target.left
		target.bottom += original.top - target.top
		procSendMessage.Call(uintptr(f.hwnd), wmDPIChanged, uintptr(dpi)*0x10001, uintptr(unsafe.Pointer(&target)))
		if f.dpi != dpi || f.form != initial || calls != 1 || !enabled(f.convert) || f.readMode() != legacyModeIndex {
			t.Fatalf("Le passage à %d ppp a modifié le formulaire ou relancé sa vérification.", dpi)
		}
		// Le cadre réel reste à la densité physique durant la simulation.
		if dpi >= start {
			verifyControls(t, f.hwnd, dpi)
		}
	}
}
