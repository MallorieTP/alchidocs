package cli

// Ce que la fenêtre de lancement montre des chemins : assez pour voir où iront
// vraiment les fichiers.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"alchidocs/internal/run"
)

const ellipsis = "…"

// ShortPath rend path s'il tient dans la place donnée, selon fits. Sinon, son milieu est
// remplacé par « … » : la racine (« C:\ », « \\serveur\partage\ ») et la fin restent
// visibles, avec autant de derniers dossiers que possible.
func ShortPath(path string, fits func(string) bool) string {
	if fits(path) {
		return path
	}
	n := len(filepath.VolumeName(path))
	if n < len(path) && os.IsPathSeparator(path[n]) {
		n++
	}
	const sep = string(filepath.Separator)
	root, parts := path[:n], strings.Split(path[n:], sep)
	for i := 1; i < len(parts); i++ {
		if short := root + ellipsis + sep + strings.Join(parts[i:], sep); fits(short) {
			return short
		}
	}
	// Le dernier nom est trop long à lui seul : sa fin, jamais moins de 12 caractères.
	last := []rune(parts[len(parts)-1])
	for len(last) > 12 && !fits(root+ellipsis+string(last)) {
		last = last[1:]
	}
	return root + ellipsis + string(last)
}

// RemoteWarnings rend une phrase par dossier de la fenêtre, et pour le suivi, qui se
// trouve sur un autre ordinateur (chemin « \\serveur\partage\… »), ou dont le chemin est
// écrit d'une façon qui ne permet pas de le savoir.
func RemoteWarnings(f Form) []string {
	var list []string
	out := "« PDF »"
	if f.PDFExport() {
		out = "« Classeurs »"
		if f.PPTX {
			out = "« Présentations »"
		} else if f.Image != "" {
			out = "« Images »"
		} else if f.Word {
			out = "« Documents Word »"
			if f.ODF {
				out = "« Documents ODT »"
			}
		}
		f.Done, f.Errors, f.Report = "", "", ""
	}
	for _, d := range []struct{ name, path string }{
		{"« Fichiers à convertir »", f.In}, {out, f.Out}, {"« Traités »", f.Done}, {"« Erreurs »", f.Errors}, {"le suivi", f.Report},
	} {
		switch share, sure := remoteShare(d.path); {
		case sure:
			list = append(list, fmt.Sprintf("Attention : %s est sur un autre ordinateur (%s).", d.name, run.Visible(share)))
		case share != "":
			list = append(list, fmt.Sprintf("Attention : %s est peut-être sur un autre ordinateur (chemin inhabituel : %s).", d.name, run.Visible(share)))
		}
	}
	return list
}

// remoteShare rend « \\serveur\partage », sure étant vrai. Vide pour un chemin de cet
// ordinateur : sans volume, ou avec une lettre de lecteur (« C: », « \\?\C: »). Tout autre
// début est rendu tel quel : Windows a trop de façons d'écrire un partage pour les
// reconnaître toutes.
func remoteShare(path string) (share string, sure bool) {
	volume := filepath.VolumeName(path)
	for _, long := range []string{`\\?\UNC\`, `\\.\UNC\`} {
		if len(volume) >= len(long) && strings.EqualFold(volume[:len(long)], long) {
			return `\\` + volume[len(long):], true
		}
	}
	if drive := strings.TrimPrefix(volume, `\\?\`); volume == "" || len(drive) == 2 && drive[1] == ':' {
		return "", false
	}
	return volume, !strings.HasPrefix(volume, `\\?\`) && !strings.HasPrefix(volume, `\\.\`) && !strings.HasPrefix(volume, `\??\`)
}
