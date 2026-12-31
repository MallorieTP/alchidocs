package watch

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"alchidocs/internal/plainfile"
	"alchidocs/internal/run"
)

// notePrefix commence le nom de la note du document en cours : un fichier piégé peut
// faire tomber le programme (mémoire épuisée), qui retomberait à chaque démarrage. Elle
// contient, séparés par un caractère nul, le seul qu'aucun nom ne peut contenir : le
// nombre d'essais, puis les noms des fichiers.
const notePrefix = ".alchidocs-en-cours-"

const (
	maxNote     = 64 << 10
	firstTry    = "1"
	secondTry   = "2"
	fatalReason = "a fait tomber le programme deux fois"
	partReason  = "document interrompu pendant son rangement (ses autres pages sont déjà dans « Traités » ou « Erreurs »)"
)

// noteName finit par quelques caractères tirés du dossier surveillé : plusieurs
// surveillances peuvent partager un dossier « Erreurs ».
func (w *watcher) noteName() string {
	return fmt.Sprintf("%s%.4x", notePrefix, sha256.Sum256([]byte(run.PathKey(w.dir))))
}

// notePath : la note est dans « Erreurs », et non dans le dossier surveillé, où celui qui
// dépose des fichiers pourrait en écrire une fausse sur les documents des autres.
func (w *watcher) notePath() string { return filepath.Join(w.Options.Errors, w.noteName()) }

// inProgress est le document que le moteur traite. begin et end l'écrivent, beat le lit
// d'une autre goroutine.
type inProgress struct {
	mu          sync.Mutex
	name        string // son premier fichier ; vide : aucun document
	since, told time.Time
}

func (p *inProgress) set(name string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.name, p.since, p.told = name, now, now
}

// long dit, tous les longAfter, depuis quand le document est en cours.
func (p *inProgress) long(now time.Time) (name string, since time.Duration, tell bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.name == "" || now.Sub(p.told) < longAfter {
		return "", 0, false
	}
	p.told = now
	return p.name, now.Sub(p.since), true
}

// begin note le document que le moteur va lire. Un échec n'empêche pas de convertir.
func (w *watcher) begin(doc []run.Entry) {
	w.current.set(filepath.Base(doc[0].Path), w.now())
	try := firstTry
	var names strings.Builder
	for _, e := range doc {
		name := filepath.Base(e.Path)
		if i := slices.Index(w.crashed, name); i >= 0 {
			try = secondTry
			w.crashed = slices.Delete(w.crashed, i, i+1) // la note le dit ; plus tard, ce nom sera un nouveau fichier
		}
		if names.Len()+len(name) < maxNote-len(firstTry)-1 {
			names.WriteString("\x00" + name)
		}
	}
	if err := writeNote(w.notePath(), try+names.String()); err != nil {
		w.fail("note", fmt.Errorf("Le fichier %s ne peut pas être écrit dans « Erreurs » : un document qui fait tomber le programme ne serait pas reconnu.", w.noteName()))
		return
	}
	w.ended("note")
}

// end retire la note : le sort du document est réglé.
func (w *watcher) end() {
	w.current.set("", time.Time{})
	os.Remove(w.notePath())
}

// writeNote écrit la note jusque sur le disque : la chute peut être celle de la machine.
func writeNote(path, text string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	hide(path)
	return errors.Join(err, f.Close())
}

// recoverNote lit, une fois, la note laissée par un programme tombé pendant un
// document. La première fois, le document est essayé à nouveau : la cause pouvait être
// ailleurs (coupure de courant). La seconde, il va dans « Erreurs ». Si une de ses pages
// n'est plus là, le rangement avait commencé : les autres y vont aussi, sans être essayées,
// car elles feraient un PDF incomplet. Quelqu'un a pu abîmer cette note : seuls comptent
// des noms de fichiers présents dans le dossier. Si elle ne peut pas être lue pour le
// moment, chaque regard recommence.
func (w *watcher) recoverNote() {
	if w.recovered {
		return
	}
	// Sans « Erreurs », l'absence de la note ne prouve rien : un partage peut revenir avec
	// elle. Il est donc créé au départ, sauf après une chute, où il existait déjà.
	_, err := os.Stat(w.Options.Errors)
	if errors.Is(err, fs.ErrNotExist) && !w.fallen {
		err = os.MkdirAll(w.Options.Errors, 0o755)
	}
	if err != nil {
		w.fail("lecture de la note", fmt.Errorf("Le dossier « Erreurs » est introuvable, et il peut dire quel document était en cours à l'arrêt du programme : rien n'est converti en attendant. Reconnectez-le ou, s'il a été supprimé, recréez-le (%s).", w.Options.Errors))
		return
	}
	name := w.noteName()
	path := w.notePath()
	text, err := plainfile.Read(path, maxNote)
	if errors.Is(err, fs.ErrNotExist) {
		name = ".toutenpdf-en-cours-" + strings.TrimPrefix(name, notePrefix)
		path = filepath.Join(w.Options.Errors, name)
		text, err = plainfile.Read(path, maxNote)
	}
	w.recovered = err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, plainfile.ErrTooBig) || errors.Is(err, plainfile.ErrSpecial)
	if !w.recovered {
		w.fail("lecture de la note", fmt.Errorf("Le fichier %s de « Erreurs » ne peut pas être lu, et il dit quel document était en cours à l'arrêt du programme : rien n'est converti en attendant.", name))
		return
	}
	w.ended("lecture de la note")
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var paths, names []string
	reason := ""
	if try, list, ok := strings.Cut(string(text), "\x00"); err == nil && ok {
		if try == secondTry {
			reason = fatalReason
		}
		for name := range strings.SplitSeq(list, "\x00") {
			path := filepath.Join(w.dir, name)
			if name == "." || filepath.Base(name) != name || !filepath.IsLocal(name) {
				paths, names = nil, nil
				break
			}
			switch _, err := plainfile.Lstat(path); {
			case err == nil:
				paths, names = append(paths, path), append(names, name)
			case errors.Is(err, fs.ErrNotExist), errors.Is(err, plainfile.ErrSpecial):
				reason = partReason
			}
		}
	}
	if len(paths) == 0 {
		w.journal.line("Le fichier %s ne désigne aucun document du dossier : il est retiré.", name)
	} else if reason != "" {
		w.giveUp(paths, reason)
	} else {
		w.crashed = names
		w.journal.line("Le programme s'était arrêté pendant ce document : nouvel essai (%s).", strings.Join(names, ", "))
	}
	if err := os.Remove(path); err != nil {
		w.journal.line("Attention : le fichier %s n'a pas pu être retiré de « Erreurs ».", name)
	}
}

// giveUp range ces fichiers dans « Erreurs », sans les lire, avec cette raison. Ceux qui
// ne peuvent pas l'être ne sont pas essayés à nouveau tant qu'ils ne changent pas.
func (w *watcher) giveUp(paths []string, reason string) {
	res, err := run.SetAside(w.Options, paths, reason)
	w.record(res)
	if err != nil {
		w.fail("moteur", err)
	}
	for _, path := range paths {
		if info, err := plainfile.Lstat(path); err == nil {
			w.stuck[path] = stampOf(info)
		}
	}
}
