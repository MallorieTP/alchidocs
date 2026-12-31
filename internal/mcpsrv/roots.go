package mcpsrv

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"alchidocs/internal/plainfile"
)

// allowed donne les dossiers où l'assistant peut lire et ranger. Vide : toute opération est refusée.
// Les chemins sont contrôlés avant que le moteur n'y touche ; il garde ensuite ses
// propres appels, qui n'écrasent jamais rien. Il reçoit le chemin que rend le contrôle,
// jamais celui de l'assistant.
type allowed []string

// CheckRoot refuse une racine qui n'est pas le chemin complet d'un dossier existant.
func CheckRoot(root string) error {
	if err := ordinary(root); err != nil {
		return err
	}
	root = filepath.Clean(root)
	if filepath.Dir(root) == root || plainfile.IsLink(root) {
		return fmt.Errorf("Racine MCP refusée : choisissez un sous-dossier dédié, sans lien : %s", root)
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return fmt.Errorf("Le dossier donné avec --root est introuvable : %s", root)
	}
	return r.Close()
}

// source contrôle un dossier ou un fichier à convertir.
func (a allowed) source(path string) (string, error) {
	if err := ordinary(path); err != nil {
		return "", err
	}
	if len(a) == 0 {
		return "", outside(path)
	}
	return a.inRoots(path)
}

// destination contrôle un endroit où écrire. dir est le dossier des originaux.
func (a allowed) destination(path, dir string) (string, error) {
	if err := ordinary(path); err != nil {
		return "", err
	}
	if len(a) == 0 {
		return "", outside(path)
	}
	return a.inRoots(path)
}

func (a allowed) inRoots(path string) (string, error) {
	for _, root := range a {
		if full, ok := within(root, path); ok {
			return full, nil
		}
	}
	return "", outside(path)
}

func outside(path string) error {
	return fmt.Errorf("Chemin hors des dossiers autorisés : « %s ». Démarrez le serveur avec --root <dossier> pour l'autoriser.", path)
}

// maxPath est la longueur du plus long chemin accepté, en caractères : le moteur interroge le
// disque à chaque dossier du chemin, et des milliers de dossiers le bloqueraient des heures.
const maxPath = 1000

// ordinary refuse un chemin trop long, un chemin relatif (le dossier de travail d'un serveur MCP est
// imprévisible) et les écritures de Windows qui échappent aux contrôles : chemin
// d'appareil ou étendu, flux caché d'un fichier (« fichier.txt:flux »).
func ordinary(path string) error {
	if utf8.RuneCountInString(path) > maxPath {
		return fmt.Errorf("Chemin refusé : il dépasse 1 000 caractères (« %.60s… »).", path)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("Chemin relatif refusé : « %s ». Donnez un chemin complet.", path)
	}
	if runtime.GOOS != "windows" {
		return nil
	}
	p := filepath.FromSlash(path)
	for _, prefix := range []string{`\\?\`, `\\.\`, `\??\`} {
		if strings.HasPrefix(p, prefix) {
			return fmt.Errorf("Chemin refusé : « %s ». Donnez un chemin ordinaire, sans « %s ».", path, prefix)
		}
	}
	if strings.Contains(p[len(filepath.VolumeName(p)):], ":") {
		return fmt.Errorf("Chemin refusé : « %s ». Il ne peut pas contenir « : » après la lettre du lecteur.", path)
	}
	return nil
}

// network dit si un chemin de Windows est sur un autre ordinateur (« \\serveur\… »).
func network(path string) bool {
	return runtime.GOOS == "windows" && strings.HasPrefix(filepath.FromSlash(path), `\\`)
}

// within dit si path est root ou se trouve dessous, sans en sortir par un lien ou une
// jonction, et le rend écrit à partir de root. La fin du chemin peut ne pas exister encore.
// Hors de root d'après son texte, un chemin est refusé sans aucun accès au disque, et un
// autre serveur n'est jamais contacté. Sinon, c'est le disque qui répond : Go tient
// « ſcans » pour « Scans », Windows non.
func within(root, path string) (string, bool) {
	const sep = string(filepath.Separator)
	root, path = filepath.Clean(root), filepath.Clean(path)
	volume, other := filepath.VolumeName(root), filepath.VolumeName(path)
	if lowerASCII(volume) != lowerASCII(other) {
		return "", false
	}
	base, rel := strings.Trim(root[len(volume):], sep), strings.Trim(path[len(other):], sep)
	if base != "" { // sinon root est tout le lecteur, ou tout le partage
		depth := strings.Count(base, sep) + 1
		names := strings.SplitN(rel, sep, depth+1)
		head := strings.Join(names[:min(depth, len(names))], sep)
		if head != base && !(runtime.GOOS == "windows" && strings.EqualFold(head, base) && sameDir(volume+sep+head, root)) {
			return "", false
		}
		rel = strings.Join(names[depth:], sep)
	}
	if rel == "" {
		rel = "."
	}
	if !filepath.IsLocal(rel) {
		return "", false
	}

	// os.Root suit chaque dossier du chemin ; EvalSymlinks ne voit pas les jonctions.
	if plainfile.IsLink(root) {
		return "", false
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", false
	}
	defer r.Close()
	full := filepath.Join(root, rel)
	for i, c := range rel + sep {
		if c != filepath.Separator {
			continue
		}
		if _, err := r.Stat(rel[:i]); err != nil {
			return full, errors.Is(err, fs.ErrNotExist)
		}
	}
	return full, true
}

// lowerASCII ne change que les lettres sans accent : pour ToLower, le signe kelvin est un k.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}, s)
}

// sameDir dit si deux chemins mènent au même dossier du disque.
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
