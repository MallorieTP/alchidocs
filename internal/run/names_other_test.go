//go:build !windows

package run

import (
	"path/filepath"
	"strings"
	"testing"
)

// Sous Linux, un nom peut contenir une fin de ligne et des séquences d'échappement.
func TestBilanVraiNomHostile(t *testing.T) {
	in, o := reportDirs(t)
	const name = "a\n99 PDF créés\x1b[31m.docx"
	write(t, filepath.Join(in, name), []byte("x"))
	put(t, "petit.jpg", filepath.Join(in, "NOTE 77.jpg."))
	res := execute(t, o)
	bilan := Bilan(res, o.Out)
	if !strings.Contains(bilan, "  a?99 PDF créés?[31m.docx   (format non pris en charge)\n") || strings.ContainsAny(bilan, "\x1b") {
		t.Errorf("bilan %q", bilan)
	}
	if res.Skipped[len(res.Skipped)-1].File != filepath.Join(in, name) && res.Skipped[0].File != filepath.Join(in, name) {
		t.Errorf("le chemin du résultat doit être exact : %+v", res.Skipped)
	}
	// Ici, un point final est un nom comme un autre : un format inconnu.
	if got := reasons(res)["NOTE 77.jpg."]; got != "format non pris en charge" {
		t.Errorf("point final : %q", got)
	}
}
