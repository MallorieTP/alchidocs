package ui

import (
	"strings"

	"golang.org/x/sys/windows"

	"alchidocs/internal/cli"
)

const title = "Alchidocs"

// Windows montre le mode double-clic dans des fenêtres ordinaires.
type Windows struct {
	progress *progressWindow
	opened   bool // déjà essayé : une fenêtre refusée n'est pas redemandée
}

// Show affiche un message avec le bouton OK.
func (*Windows) Show(message string, kind cli.Kind) {
	prepareDisplay()
	icon := uint32(windows.MB_ICONINFORMATION)
	switch kind {
	case cli.Warning:
		icon = windows.MB_ICONWARNING
	case cli.Error:
		icon = windows.MB_ICONERROR
	}
	text, err := boxText(message)
	if err != nil {
		return
	}
	caption, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	// Devant les autres fenêtres : sans fenêtre à elle, elle pourrait s'ouvrir
	// derrière.
	_, _ = windows.MessageBox(0, text, caption, windows.MB_OK|icon|windows.MB_SETFOREGROUND|windows.MB_TOPMOST)
}

// boxText prépare un texte pour Windows, qui refuse les caractères nuls : le
// message ne s'afficherait pas.
func boxText(message string) (*uint16, error) {
	return windows.UTF16PtrFromString(strings.ReplaceAll(message, "\x00", "\uFFFD"))
}

// Progress montre l'avancement. Le premier appel ouvre la fenêtre ; si Windows la
// refuse, la conversion continue sans elle.
func (w *Windows) Progress(done, total int) {
	text := progressText(done, total)
	if !w.opened {
		w.opened = true
		w.progress = openProgress(text, progressText(total, total))
		return
	}
	if w.progress != nil {
		w.progress.setText(text)
	}
}

// CloseProgress ferme la fenêtre d'avancement, s'il y en a une.
func (w *Windows) CloseProgress() {
	if w.progress != nil {
		w.progress.close()
	}
	w.progress, w.opened = nil, false
}
