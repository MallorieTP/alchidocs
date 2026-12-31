package run

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

// Bilan rend le résumé en français d'une conversion, avec les noms sans leur
// dossier et sans caractère invisible.
func Bilan(r Result, outDir string) string {
	if len(r.Made) == 0 && len(r.Skipped) == 0 && len(r.Warnings) == 0 {
		return "Aucun fichier à convertir.\n"
	}
	var b strings.Builder
	line := func(format string, args ...any) {
		b.WriteString(Visible(fmt.Sprintf(format, args...)) + "\n")
	}
	if n := len(r.Made); n > 0 {
		line("%d %s dans « %s » :", n, plural(n, "PDF créé", "PDF créés"), FolderName(outDir))
		for _, m := range r.Made {
			sources := ""
			if len(m.Sources) > 1 {
				names := make([]string, len(m.Sources))
				for i, s := range m.Sources {
					names[i] = filepath.Base(s)
				}
				sources = " : " + strings.Join(names, ", ")
			}
			line("  %s   (%d %s%s)", filepath.Base(m.PDF), m.Pages, plural(m.Pages, "page", "pages"), sources)
			for _, note := range m.Office {
				line("    %s", note)
			}
			if m.OCR != nil {
				line("    %s", m.OCR.String())
			}
		}
	}
	if n := len(r.Skipped); n > 0 {
		line("%d %s de côté :", n, plural(n, "fichier laissé", "fichiers laissés"))
		for _, s := range r.Skipped {
			line("  %s   (%s)", filepath.Base(s.File), s.Reason)
		}
	}
	for _, w := range r.Warnings {
		line("Attention : %s", w)
	}
	if r.ReportWritten != "" {
		line("Suivi ajouté dans « %s ».", filepath.Base(r.ReportWritten))
	}
	return b.String()
}

// FolderName rend le nom d'un dossier, ou le lecteur s'il en est la racine.
func FolderName(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if name := filepath.Base(dir); name != string(filepath.Separator) {
		return name
	}
	return dir
}

// Visible remplace par « ? » les caractères invisibles d'un texte à montrer : ceux qui
// commandent un terminal ou coupent la ligne, et ceux qui inversent le sens
// d'écriture (un nom paraîtrait finir par « .jpg » sans que ce soit vrai).
func Visible(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control, unicode.Zl, unicode.Zp) {
			return '?'
		}
		return r
	}, text)
}

func plural(n int, one, many string) string {
	if n > 1 {
		return many
	}
	return one
}
