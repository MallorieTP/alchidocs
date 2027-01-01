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
// contient le nombre d'essais, puis les noms des fichiers séparés par un caractère
// nul. Dès le début du rangement, « P » remplace le nombre et « / » précède
// chaque nom dont le déplacement a commencé. Aucun nom ne peut contenir ces
// séparateurs. La note garde exactement sa taille.
const notePrefix = ".alchidocs-en-cours-"

const (
	maxNote     = 1 << 20
	oldMaxNote  = 64 << 10
	firstTry    = "1"
	secondTry   = "2"
	partial     = "P"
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

// begin note le document entier. Une liste tronquée ne protégerait pas
// toutes les pages si le programme s'arrêtait pendant leur rangement.
func (w *watcher) begin(doc []run.Entry) bool {
	try := firstTry
	var names strings.Builder
	for _, e := range doc {
		name := filepath.Base(e.Path)
		if slices.Contains(w.crashed, name) {
			try = secondTry
		}
		if names.Len()+len(name)+1+len(try) > maxNote {
			w.fail("note", errors.New("La liste des pages est trop longue pour la note de surveillance. Le document reste en place."))
			return false
		}
		names.WriteString("\x00" + name)
	}
	if err := writeNote(w.notePath(), try+names.String()); err != nil {
		w.fail("note", fmt.Errorf("Le fichier %s ne peut pas être écrit dans « Erreurs » : un document qui fait tomber le programme ne serait pas reconnu.", w.noteName()))
		return false
	}
	w.removed(w.notePath())
	if try == secondTry {
		for _, e := range doc {
			if i := slices.Index(w.crashed, filepath.Base(e.Path)); i >= 0 {
				w.crashed = slices.Delete(w.crashed, i, i+1)
			}
		}
	}
	w.current.set(filepath.Base(doc[0].Path), w.now())
	w.ended("note")
	return true
}

// end retire la note : le sort du document est réglé.
func (w *watcher) end() {
	w.current.set("", time.Time{})
	w.removeNote(w.notePath())
}

func (w *watcher) removeNote(path string) {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		// Le partage entier a pu disparaître avec la note.
		_, err = os.Stat(filepath.Dir(path))
	}
	if err != nil {
		w.retryRemoval = path
		w.fail("retrait de la note", fmt.Errorf("La note %s n'a pas pu être retirée.", path))
		return
	}
	w.removed(path)
}

// La note a été retirée ou remplacée par celle du document suivant.
func (w *watcher) removed(path string) {
	if w.retryRemoval == path {
		w.retryRemoval = ""
		w.ended("retrait de la note")
	}
}

// La note ne prend son nom définitif qu'une fois écrite en entier sur le disque.
func writeNote(path, text string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".alchidocs-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err == nil {
		hide(tmp)
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// Inscrire le départ avant le renommage. Même une chute entre deux pages
// suivie d'un nouveau dépôt ne doit pas faire oublier ce nom.
func markDeparture(path string, pos int) error {
	f, err := plainfile.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(partial); err == nil {
		_, err = f.WriteAt([]byte{'/'}, int64(pos))
	}
	return errors.Join(err, f.Sync(), f.Close())
}

// En cas d'arrêt avant le premier déplacement annoncé, vérifier aussi
// les originaux avant qu'un nouveau dépôt ne masque leur disparition.
func (w *watcher) markPartial(doc []run.Entry) {
	pos := 1
	for _, e := range doc {
		if info, err := plainfile.Lstat(e.Path); err != nil || !os.SameFile(info, e.Info) {
			if err := markDeparture(w.notePath(), pos); err != nil {
				w.journal.line("Vérifiez manuellement %s, %s et %s. La note %s n'a pas pu être mise à jour.", e.Path, w.Options.Done, w.Options.Errors, w.notePath())
				return
			}
		}
		pos += 1 + len(filepath.Base(e.Path))
	}
}

// Ne jamais retirer ni tronquer la note pendant une reprise.
func updateNote(path string, text []byte) error {
	f, err := plainfile.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.Write(text)
	return errors.Join(err, f.Sync(), f.Close())
}

func (w *watcher) damagedNote(path string) {
	// La personne doit pouvoir relancer après avoir supprimé la note.
	// La marque ne doit donc pas annoncer une reprise en attente.
	w.manualReview = true
	w.journal.line("La note %s est illisible ou peut être incomplète. Vérifiez manuellement les pages dans %s, %s et %s. Pour reprendre, sortez les pages du document du dossier surveillé, supprimez la note, puis relancez.", path, w.dir, w.Options.Done, w.Options.Errors)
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
	// elle. Une reprise doit attendre son retour, même après un arrêt propre.
	_, err := os.Stat(w.Options.Errors)
	if errors.Is(err, fs.ErrNotExist) && !w.fallen {
		err = os.MkdirAll(w.Options.Errors, 0o755)
	}
	if err != nil {
		w.fail("lecture de la note", fmt.Errorf("Le dossier « Erreurs » est introuvable, et il peut dire quel document était en cours à l'arrêt du programme : rien n'est converti en attendant. Reconnectez-le ou, s'il a été supprimé, recréez-le (%s).", w.Options.Errors))
		return
	}
	if w.journal.waiting && !w.resumeJournal() {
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
		if w.expectNote {
			w.manualReview, w.recovered = true, false
			w.journal.line("La note de reprise %s est absente. Reconnectez le dossier qui la contient. Vérifiez manuellement les pages dans %s, %s et %s. Si la note est perdue, sortez les pages de ce document du dossier surveillé, supprimez %s, puis relancez.", w.notePath(), w.dir, w.Options.Done, w.Options.Errors, w.marker.path)
		}
		return
	}
	w.fallen = true
	var pages []run.Entry
	var names []string
	var positions []int
	reason := ""
	note := string(text)
	if strings.HasPrefix(note, partial) {
		if !strings.Contains(note, "/") {
			w.damagedNote(path)
			return
		}
		note = strings.ReplaceAll(note, "/", "\x00")
	}
	// La version 0.4.1 omettait les noms qui ne tenaient plus dans
	// 64 Kio. Garder la marge d'un nom de 255 caractères en UTF-8.
	try, list, _ := strings.Cut(note, "\x00")
	nearLimit := try != partial && len(text) >= oldMaxNote-1024 && len(text) <= oldMaxNote
	unknown := len(text) > 0 && try != firstTry && try != secondTry && try != partial
	emptyName := strings.HasSuffix(list, "\x00") || strings.Contains(note, "\x00\x00")
	if err != nil || nearLimit || unknown || emptyName || list == "" && (w.expectNote || try == partial) {
		w.damagedNote(path)
		return
	}
	w.expectNote = true
	update := false
	if list != "" {
		switch try {
		case secondTry:
			reason = fatalReason
		case partial:
			reason = partReason
		}
		pos := len(try)
		for name := range strings.SplitSeq(list, "\x00") {
			page := filepath.Join(w.dir, name)
			if name == "." || filepath.Base(name) != name || !filepath.IsLocal(name) {
				pages, names = nil, nil
				break
			}
			switch info, err := plainfile.Lstat(page); {
			case err == nil && os.SameFile(info, info): // fixer l'identité avant le rangement sous Windows
				if text[pos] == '/' {
					w.manualReview, w.recovered = true, false
					w.journal.line("Un fichier porte le nom d'une page dont le rangement avait commencé. Vérifiez manuellement %s, %s et %s. Pour reprendre, sortez les pages de ce document du dossier surveillé, puis relancez.", page, w.Options.Done, w.Options.Errors)
					return
				}
				// Entre deux regards, un nouveau dépôt peut avoir pris ce nom.
				if before := w.resumed[page]; before != nil && (!os.SameFile(before, info) || stampOf(before) != stampOf(info)) {
					w.manualReview, w.recovered = true, false
					w.journal.line("La page %s a changé pendant la reprise. Vérifiez manuellement les pages dans %s, %s et %s. Pour reprendre, sortez les pages de ce document du dossier surveillé, puis relancez.", page, w.dir, w.Options.Done, w.Options.Errors)
					return
				}
				w.resumed[page] = info
				pages = append(pages, run.Entry{Path: page, Info: info})
				names = append(names, name)
				positions = append(positions, pos)
			case errors.Is(err, fs.ErrNotExist), errors.Is(err, plainfile.ErrSpecial):
				if errors.Is(err, fs.ErrNotExist) && !run.PageName(name) {
					w.damagedNote(path)
					return
				}
				reason = partReason
				if text[pos] != '/' {
					text[0], text[pos] = partial[0], '/'
					update = true
				}
			default:
				w.recovered = false
				w.fail("reprise", fmt.Errorf("La présence de %s ne peut pas être vérifiée.", name))
				return
			}
			pos += 1 + len(name)
		}
	}
	if len(pages) == 0 {
		w.journal.line("Le fichier %s ne désigne aucun document du dossier : il est retiré.", name)
	} else if reason != "" {
		if update {
			if err := updateNote(path, text); err != nil {
				w.manualReview, w.recovered = true, false
				w.journal.line("Le rangement partiel ne peut pas être inscrit dans %s. Vérifiez manuellement %s, %s et %s.", path, w.dir, w.Options.Done, w.Options.Errors)
				return
			}
		}
		allMoved := w.giveUp(pages, reason, path, text, positions)
		if w.manualReview {
			w.recovered = false
			return
		}
		if reason == partReason && !allMoved {
			w.recovered = false
			w.fail("reprise", errors.New("Le rangement des pages restantes est incomplet. La surveillance conserve la note et attend."))
			return
		}
	} else {
		w.crashed = names
		w.journal.line("Le programme s'était arrêté pendant ce document : nouvel essai (%s).", strings.Join(names, ", "))
	}
	clear(w.resumed)
	w.ended("reprise")
	w.removeNote(path)
}

// giveUp range ces fichiers dans « Erreurs », sans les lire, avec cette raison. Ceux qui
// ne peuvent pas l'être ne sont pas essayés à nouveau tant qu'ils ne changent pas.
func (w *watcher) giveUp(pages []run.Entry, reason, note string, text []byte, positions []int) bool {
	o := w.Options
	// SetAside refait la liste. Une page remplacée depuis la lecture de la
	// note doit retenir le groupe entier, même à taille et date égales.
	originals := make(map[string]fs.FileInfo, len(pages))
	for _, page := range pages {
		originals[page.Path] = page.Info
	}
	o.Skip = func(path string, info fs.FileInfo) bool {
		before := originals[path]
		if !os.SameFile(before, info) || stampOf(before) != stampOf(info) {
			w.manualReview = true
			w.journal.line("La page %s a changé pendant la reprise. Vérifiez manuellement les pages dans %s, %s et %s. Pour reprendre, sortez les pages de ce document du dossier surveillé, puis relancez.", path, w.dir, o.Done, o.Errors)
			return true
		}
		return w.Options.Skip != nil && w.Options.Skip(path, info)
	}
	started := false
	o.BeforeMove = func(i int) error {
		started = true
		return markDeparture(note, positions[i])
	}
	res, err := run.SetAside(o, paths(pages), reason)
	w.record(res)
	if err != nil {
		w.fail("moteur", err)
	}
	allMoved, intact := err == nil, true
	for _, page := range pages {
		info, err := plainfile.Lstat(page.Path)
		if err == nil {
			w.stuck[page.Path] = stampOf(info)
			allMoved = false
		} else if !errors.Is(err, fs.ErrNotExist) {
			allMoved = false
		}
		intact = intact && err == nil && os.SameFile(info, page.Info) && stampOf(info) == stampOf(page.Info)
	}
	if started && !allMoved && !w.manualReview {
		// N'annuler les marques de cette tentative que si les mêmes
		// originaux sont tous revenus. Un nouveau dépôt peut déjà être là.
		if !intact || updateNote(note, text) != nil {
			w.manualReview = true
			w.journal.line("Le rangement reste incertain. Vérifiez manuellement %s, %s et la note %s. Pour reprendre, sortez les pages de ce document du dossier surveillé, puis relancez.", w.dir, o.Errors, note)
		}
	}
	return allMoved
}
