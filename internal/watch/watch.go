// Package watch surveille un dossier et fait convertir par le moteur (run) ce qui
// y arrive, sans fin.
//
// Les pages d'un même document arrivent souvent à quelques minutes d'écart. Une
// conversion lancée trop tôt couperait le document en deux. Un document n'est donc
// converti que si aucun de ses fichiers n'a changé pendant tout un délai, d'après ce
// que la surveillance a vu elle-même : une copie garde souvent une date ancienne. Les
// autres documents n'y font rien : un dossier qui reçoit des fichiers toute la
// journée est converti au fur et à mesure.
package watch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"alchidocs/internal/ocr"
	"alchidocs/internal/plainfile"
	"alchidocs/internal/run"
)

// Config règle une surveillance.
type Config struct {
	Options run.Options   // In : le seul dossier surveillé ; Out, Done et Errors obligatoires
	Every   time.Duration // entre deux regards sur le dossier
	Settle  time.Duration // sans changement avant de convertir un document
	Version string
	Stdout  io.Writer // reçoit le journal, en plus de Options.Log

	MemoryCapped bool // le système refuse la mémoire au-delà du plafond
}

// errStop : l'arrêt est demandé par le fichier d'arrêt.
var errStop = errors.New("arrêt demandé")

// errorPause est l'écart minimal entre deux lignes du journal pour la même erreur.
const errorPause = 15 * time.Minute

// Un document qui change encore après slowAfter est signalé au journal, puis à
// nouveau tous les slowAgain.
const (
	slowAfter = 15 * time.Minute
	slowAgain = time.Hour
)

// longAfter est la durée d'une conversion que le journal signale, puis l'écart entre deux
// signalements : la marque avance même si la conversion est bloquée.
const longAfter = 5 * time.Minute

// batchTime est la durée après laquelle le reste d'un gros lot attend un nouveau regard : ce
// qui est fait est d'abord noté au journal et au suivi. Un document au moins passe à chaque
// regard.
const batchTime = time.Minute

// stamp est ce qui distingue une version d'un fichier. Vide : le système n'a pas
// voulu le dire.
type stamp struct {
	known bool
	size  int64
	mod   int64 // en nanosecondes
}

func stampOf(info fs.FileInfo) stamp {
	if info == nil {
		return stamp{}
	}
	return stamp{known: true, size: info.Size(), mod: info.ModTime().UnixNano()}
}

// pending est un fichier à traiter, tel que les regards l'ont vu.
type pending struct {
	stamp
	since   time.Time // depuis quand il est ainsi
	waiting time.Time // depuis quand il attend sans que son document ait été prêt
	told    time.Time // quand le journal a dit que cette attente dure ; zéro : jamais
}

// leftFile est un fichier laissé en place par un lancement précédent.
type leftFile struct {
	reason string
	noted  bool // il a sa ligne dans le fichier de suivi
}

// watcher est une surveillance en cours. Toute sa mémoire est là : seul le document en
// cours est noté sur le disque (notePath), et ce qui concerne un fichier parti est oublié.
type watcher struct {
	Config
	dir     string
	marker  marker
	journal *journal
	release func() // rend le dossier du journal

	// Remplacés par les tests.
	now     func() time.Time
	execute func(context.Context, run.Options) (run.Result, error)

	files   map[string]*pending // les fichiers à traiter, au dernier regard
	docs    map[string][]string // pour chacun, les fichiers de son document
	sending map[string][]string // pour chacun, les fichiers en cours d'envoi qui retenaient ce document
	done    map[string]stamp    // convertis, mais qui n'ont pas pu être rangés
	stuck   map[string]stamp    // refusés ou convertis en groupe et restés sur place
	left    map[string]leftFile // laissés en place, déjà signalés
	ignored map[string]bool     // jamais traités (lien, fichier spécial…), au dernier regard
	warned  map[string]bool     // avertissements du dernier lancement
	failed  map[string]failure  // erreurs, par texte

	// Un tour : un regard et, si le lot est gros, ceux qui le suivent aussitôt. Il ne prend que
	// les documents prêts à son début, chacun une fois : il finit donc, même si d'autres
	// arrivent sans cesse, et personne n'attend plus d'un tour.
	round        time.Time       // début du tour
	tried        map[string]bool // premiers fichiers des documents déjà essayés pendant ce tour
	manualReview bool            // arrêt définitif du processus après déplacement incomplet
	more         bool            // le lot n'est pas fini : le tour continue

	retryRemoval string                 // note d'un document déjà réglé
	expectNote   bool                   // la marque ou une lecture précédente annonce une note
	resumed      map[string]fs.FileInfo // pages de cette note, telles que vues la première fois
	fallen       bool                   // une marque précédente impose de vérifier la note
	recovered    bool                   // la note laissée par une chute a été lue, s'il y en avait une

	current inProgress
	crashed []string // fichiers du document pendant lequel le programme était tombé, à essayer encore

	mute atomic.Bool // le dernier signe de vie a échoué

	stops       [2]stopFile
	requestName string // écrit par beat, lu après son arrêt
}

type stopFile struct {
	name string
	old  stamp       // demande d'avant le départ, impossible à retirer
	bad  atomic.Bool // un dossier, un lien ou un fichier spécial porte ce nom
	told bool
}

// failure est une erreur déjà notée au journal.
type failure struct {
	source string    // ce qui a échoué : lister, convertir…
	at     time.Time // dernière ligne du journal
	open   bool      // sa fin n'est pas encore notée
}

// Run surveille le dossier jusqu'à l'annulation de ctx ou l'apparition du fichier
// d'arrêt. Une erreur est un refus : la surveillance n'a pas commencé, ou une autre
// a pris sa place.
func Run(ctx context.Context, c Config) error {
	out := newOutput(c.Stdout)
	defer out.close(time.Second)
	c.Stdout = out
	w, err := start(c, time.Now)
	if err != nil {
		return err
	}
	ticks := time.NewTicker(c.Every)
	defer ticks.Stop()
	beats := time.NewTicker(min(c.Every, beatEvery))
	defer beats.Stop()
	return w.run(ctx, ticks.C, beats.C)
}

// Refused note au journal demandé, s'il peut l'être (run.CanLog), pourquoi une surveillance
// n'a pas commencé, quand ce sont ses options qui l'empêchent d'appeler Run.
func Refused(o run.Options, reason error) {
	if run.CanLog(o) {
		noteRefusal(o, reason, time.Now)
	}
}

// noteRefusal : lancée par le Planificateur de tâches, la surveillance n'a pas de terminal.
func noteRefusal(o run.Options, reason error, now func() time.Time) {
	j := &journal{out: io.Discard, path: o.Log, now: now, inErrors: o.LogInErrors()}
	if j.check() == nil {
		j.line("Démarrage refusé : %v", reason)
	}
}

// start fait tous les contrôles, puis pose la marque et ouvre le journal. En cas de
// refus, rien ne reste, sauf une ligne au journal.
func start(c Config, now func() time.Time) (w *watcher, err error) {
	release := func() {}
	defer func() {
		if w == nil {
			release()
		}
	}()
	loggable := run.CanLog(c.Options)
	defer func() { // avant de rendre le dossier du journal
		if err != nil && loggable {
			noteRefusal(c.Options, err, now)
		}
	}()
	if len(c.Options.In) != 1 {
		return nil, errors.New("La surveillance porte sur un seul dossier.")
	}
	dir, err := filepath.Abs(c.Options.In[0])
	if err != nil {
		return nil, fmt.Errorf("Dossier introuvable : %s", c.Options.In[0])
	}
	if info, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("Dossier introuvable : %s", dir)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("Seul un dossier peut être surveillé : %s", dir)
	}
	c.Options.In = []string{dir}
	release, wait, err := run.HoldLog(c.Options)
	if err != nil {
		return nil, err
	}
	loggable = loggable || !wait // sous l'entrée, le dossier du journal doit être tenu

	m, old, err := claim(dir, now())
	if err != nil {
		return nil, err
	}
	w = &watcher{
		Config:  c,
		dir:     dir,
		marker:  m,
		stops:   [2]stopFile{{name: stopName}, {name: legacyStop}},
		journal: &journal{out: c.Stdout, path: c.Options.Log, now: now, inErrors: c.Options.LogInErrors(), waiting: wait},
		now:     now,
		execute: run.Execute,
		release: release,
		fallen:  old != "",
		done:    map[string]stamp{},
		stuck:   map[string]stamp{},
		tried:   map[string]bool{},
		left:    map[string]leftFile{},
		failed:  map[string]failure{},
	}
	w.expectNote, w.resumed = old == pendingRecovery, map[string]fs.FileInfo{}
	if !wait {
		err = w.journal.check()
	}
	if err != nil {
		if w.fallen {
			m.pause(now(), w.expectNote)
		} else {
			m.release()
		}
		switch {
		case errors.Is(err, plainfile.ErrSpecial):
			return nil, fmt.Errorf("Le journal ne peut pas être un lien ni un fichier spécial : %s", c.Options.Log)
		case errors.Is(err, errForeign):
			return nil, fmt.Errorf("Le fichier donné pour le journal existe déjà et n'est pas un journal d'Alchidocs : rien n'y a été écrit (%s).", c.Options.Log)
		}
		return nil, fmt.Errorf("Le journal ne peut pas être écrit : %s", c.Options.Log)
	}

	o := c.Options
	memory := "sans plafond dur de mémoire (limitez le conteneur ou le service)"
	if c.MemoryCapped {
		memory = cappedMemory(runtime.GOOS)
	}
	w.journal.line("Surveillance démarrée (version %s) : dossier %s ; PDF dans %s ; originaux dans %s ; erreurs dans %s ; un regard toutes les %d s, conversion d'un document après %d s sans changement ; %s.",
		c.Version, dir, o.Out, o.Done, o.Errors, int(c.Every.Seconds()), int(c.Settle.Seconds()), memory)
	if old == pendingRecovery {
		w.journal.line("Une reprise est en attente. La surveillance vérifie la note dans %s.", o.Errors)
	} else if old != "" {
		w.journal.line("Une surveillance précédente s'était arrêtée brutalement (%s) : celle-ci prend la suite.", old)
	}
	// Une demande d'arrêt restée là s'adressait à une surveillance précédente.
	for i := range w.stops {
		s := &w.stops[i]
		info := s.stopRequest(dir)
		if info == nil {
			continue
		}
		if err := os.Remove(filepath.Join(dir, s.name)); err == nil {
			w.journal.line("Une ancienne demande d'arrêt a été effacée.")
		} else {
			s.old = stampOf(info)
			w.journal.line("Une ancienne demande d'arrêt n'a pas pu être retirée : elle est ignorée tant qu'elle ne change pas. Retirez le fichier %s vous-même.", s.name)
		}
	}
	w.tellBadStop()
	w.recoverNote()
	return w, nil
}

// cappedMemory dit le plafond de mémoire (hardMemoryCap, dans cmd/alchidocs). Hors de Windows,
// le système peut le laisser dépasser de la taille d'une demande.
func cappedMemory(goos string) string {
	if goos == "windows" {
		return "mémoire plafonnée à 4 Go"
	}
	return "mémoire plafonnée à 5 Go environ (limite du processus)"
}

// run regarde le dossier à chaque tick. À chaque beat, même pendant une longue
// conversion, il donne signe de vie et cherche le fichier d'arrêt. Un arrêt laisse
// finir le document en cours (run.Options.Finish).
func (w *watcher) run(ctx context.Context, ticks, beats <-chan time.Time) error {
	defer func() { w.release() }()
	ctx, cancel := context.WithCancelCause(ctx)
	// Jusqu'à la fin du document en cours, et non jusqu'à la demande d'arrêt : une marque
	// périmée laisserait une autre surveillance commencer avant.
	finished := make(chan struct{})
	var beating sync.WaitGroup
	beating.Go(func() {
		for {
			select {
			case <-finished:
				return
			case <-beats:
				err := w.beat()
				if err != nil {
					cancel(err)
				}
				if errors.Is(err, errTaken) {
					return // la marque d'une autre, puis son absence, ne nous regardent plus
				}
			}
		}
	})

	w.cycle(ctx)
	for ctx.Err() == nil && !w.manualReview {
		select {
		case <-ctx.Done():
		case <-ticks:
			w.cycle(ctx)
		}
	}
	cause := context.Cause(ctx)
	cancel(nil)
	close(finished)
	beating.Wait() // sinon la marque pourrait être reposée après son retrait

	if errors.Is(cause, errTaken) {
		w.journal.line("Surveillance arrêtée : une autre a pris la suite sur ce dossier.")
		return errTaken
	}
	reason := "Ctrl+C ou demande du système"
	if w.manualReview {
		reason = "déplacement incomplet : vérifier manuellement les noms signalés avant redémarrage"
	}
	if errors.Is(cause, errStop) {
		reason = "demande par le fichier " + w.requestName
		if err := os.Remove(filepath.Join(w.dir, w.requestName)); err != nil {
			w.journal.line("Attention : le fichier %s n'a pas pu être retiré.", w.requestName)
		}
	}
	w.journal.line("Surveillance arrêtée (%s).", reason)
	// Sans chute ni note connue, un dossier « Erreurs » inaccessible n'annonce aucune reprise.
	if !w.recovered && (w.expectNote || w.fallen) {
		if err := w.marker.pause(w.now(), w.expectNote); err != nil {
			w.journal.line("La marque de reprise %s n'a pas pu être mise à jour. Vérifiez le dossier %s avant de redémarrer.", w.marker.path, w.Options.Errors)
		}
	} else if err := w.marker.release(); err != nil {
		w.journal.line("Attention : le fichier %s n'a pas pu être retiré ; une nouvelle surveillance sera refusée pendant 5 minutes.", markerName)
	}
	if w.manualReview {
		return errors.New("surveillance arrêtée : vérification manuelle nécessaire")
	}
	return nil
}

// stopRequest rend la demande d'arrêt posée dans le dossier, nil s'il n'y en a pas. Seul
// un fichier ordinaire en est une : un dossier ne pourrait pas être retiré, et
// empêcherait tout redémarrage.
func (s *stopFile) stopRequest(dir string) fs.FileInfo {
	info, err := plainfile.Lstat(filepath.Join(dir, s.name))
	if errors.Is(err, plainfile.ErrSpecial) {
		s.bad.Store(true)
	}
	if err != nil {
		return nil
	}
	return info
}

// tellBadStop le dit au journal, une seule fois.
func (w *watcher) tellBadStop() {
	for i := range w.stops {
		s := &w.stops[i]
		if s.bad.Load() && !s.told {
			s.told = true
			w.journal.line("Le nom %s est pris par un dossier, un lien ou un fichier spécial : ce n'est pas une demande d'arrêt, il est ignoré. Retirez-le.", s.name)
		}
	}
}

// beat donne signe de vie ; l'erreur est la cause d'un arrêt.
func (w *watcher) beat() error {
	err := w.marker.refresh(w.now())
	if errors.Is(err, errTaken) {
		return err
	}
	w.mute.Store(err != nil) // look le dira au journal
	if name, since, tell := w.current.long(w.now()); tell {
		w.journal.line("Conversion en cours depuis %d minutes : %s", int(since.Minutes()), name)
	}
	for i := range w.stops {
		s := &w.stops[i]
		if info := s.stopRequest(w.dir); info != nil && stampOf(info) != s.old {
			w.requestName = s.name
			return errStop
		}
	}
	return nil
}

// cycle fait un regard, et d'autres aussitôt tant qu'un gros lot n'est pas fini ; une erreur
// de programmation est notée et n'arrête pas la surveillance.
func (w *watcher) cycle(ctx context.Context) {
	if w.manualReview {
		return
	}
	defer func() {
		if p := recover(); p != nil {
			w.fail("moteur", fmt.Errorf("Erreur inattendue du programme (%v).", p))
		}
	}()
	w.more = false
	w.look(ctx)
	for w.more && ctx.Err() == nil && !w.manualReview {
		w.look(ctx)
	}
}

// look regarde le dossier une fois et convertit les documents prêts.
func (w *watcher) look(ctx context.Context) {
	if w.manualReview {
		return
	}
	start := w.now()
	if !w.more {
		w.round = start
		if w.Options.OCR {
			w.Options.OCRBatch = &ocr.Batch{}
		}
		clear(w.tried)
	}
	w.more = false
	w.journal.flush()
	if w.retryRemoval != "" {
		w.removeNote(w.retryRemoval)
	}
	w.tellBadStop()
	if w.recoverNote(); !w.recovered || w.manualReview {
		return
	}
	files, seen := map[string]*pending{}, map[string]bool{}
	o := w.Options
	o.Skip = func(path string, info fs.FileInfo) bool {
		s := stampOf(info)
		seen[path] = true
		if w.converted(path, s) {
			return true
		}
		delete(w.done, path) // il a changé : c'est un nouveau fichier
		now := w.now()
		f := pending{waiting: now}
		if old := w.files[path]; old != nil {
			f = *old
		}
		if f.since.IsZero() || f.stamp != s {
			f.stamp, f.since = s, now
		}
		files[path] = &f
		return false
	}
	ignored, untold := map[string]bool{}, false
	o.Ignored = func(s run.Skipped) {
		seen[s.File], ignored[s.File] = true, true
		untold = untold || w.left[s.File].reason != s.Reason
	}
	ready, waiting := 0, 0
	docs, sending := map[string][]string{}, map[string][]string{}
	o.Ready = func(doc, incoming []run.Entry) bool {
		w.regroup(files, docs, doc)
		for _, e := range incoming {
			if settled(files, []run.Entry{e}, start, w.Settle) {
				continue // envoi abandonné : il ne retient plus rien
			}
			for _, page := range doc {
				sending[page.Path] = append(sending[page.Path], e.Path)
			}
		}
		if w.refused(doc) {
			for _, e := range doc {
				files[e.Path].waiting = start // il n'attend rien
			}
			return false
		}
		waiting++
		if len(sending[doc[0].Path]) > 0 || !settled(files, doc, start, w.Settle) {
			w.slow(files, doc, incoming, start)
			return false
		}
		for _, e := range doc {
			files[e.Path].waiting, files[e.Path].told = start, time.Time{}
		}
		if !w.inRound(files, doc) {
			return false
		}
		ready++
		return true
	}
	if _, _, err := run.Preview(o); err != nil {
		w.files, w.docs, w.sending = nil, nil, nil // on ne sait plus ce qui s'y passe : tout est à revoir
		w.fail("liste", err)
		return
	}
	w.ended("liste")
	if w.mute.Load() {
		w.fail("signe de vie", fmt.Errorf("Le fichier %s ne peut pas être rafraîchi : une autre surveillance pourrait démarrer sur ce dossier.", markerName))
	} else {
		w.ended("signe de vie")
	}
	w.files, w.docs, w.sending, w.ignored = files, docs, sending, ignored
	gone := func(path string) bool { return !seen[path] }
	maps.DeleteFunc(w.done, func(path string, _ stamp) bool { return gone(path) })
	maps.DeleteFunc(w.stuck, func(path string, _ stamp) bool { return gone(path) })
	maps.DeleteFunc(w.left, func(path string, _ leftFile) bool { return gone(path) })
	w.crashed = slices.DeleteFunc(w.crashed, func(name string) bool { return gone(filepath.Join(w.dir, name)) })
	if waiting == 0 {
		w.warned = nil
		w.ended("moteur") // plus rien ne peut échouer
	}
	// Un fichier ignoré et pas encore signalé : le moteur le dira, au journal et au suivi.
	if ready == 0 && !untold || ctx.Err() != nil {
		return
	}
	// Une machine mise en veille a pu être remplacée par une autre entre-temps.
	switch mine, err := w.marker.mine(); {
	case err != nil: // effacée, elle sera reposée au prochain signe de vie
		w.fail("marque", fmt.Errorf("Le fichier %s ne peut pas être relu.", markerName))
		return
	case !mine: // le prochain signe de vie arrêtera la surveillance
		return
	}
	w.ended("marque")
	w.convert(ctx)
}

// regroup note dans docs les pages du document. Si ce ne sont plus celles du dernier
// regard, toutes attendent à nouveau : une page retirée est peut-être en train d'être
// remplacée, et les autres seraient converties sans elle. Pareil si un fichier en cours
// d'envoi qui retenait le document a disparu : la page peut arriver l'instant d'après.
func (w *watcher) regroup(files map[string]*pending, docs map[string][]string, doc []run.Entry) {
	pages := paths(doc)
	changed, vanished := false, false
	for _, path := range pages {
		docs[path] = pages
		old, known := w.docs[path]
		changed = changed || known && !slices.Equal(old, pages)
		vanished = vanished || slices.ContainsFunc(w.sending[path], func(sent string) bool { return files[sent] == nil })
	}
	if !changed && !vanished {
		return
	}
	now := w.now()
	for _, path := range pages {
		files[path].since = now
		if changed { // Un envoi abandonné seul ne change pas les pages déjà converties.
			delete(w.stuck, path)
		}
	}
}

func paths(doc []run.Entry) []string {
	list := make([]string, len(doc))
	for i, e := range doc {
		list[i] = e.Path
	}
	return list
}

// settled dit si un document est prêt au moment at : chacun de ses fichiers est tel
// que le dernier regard l'a vu, et l'était déjà depuis au moins settle. Un fichier vu
// pour la première fois n'est jamais prêt, même avec un délai nul. La durée est
// arrondie à la seconde : les quelques millisecondes d'un regard feraient sinon
// attendre un regard de plus.
func settled(files map[string]*pending, doc []run.Entry, at time.Time, settle time.Duration) bool {
	for _, e := range doc {
		f := files[e.Path]
		if f == nil || f.stamp != stampOf(e.Info) || !f.since.Before(at) || at.Sub(f.since).Round(time.Second) < settle {
			return false
		}
	}
	return true
}

// slow signale au journal un document qui vient encore de changer, start étant le
// début du regard, et qui attend depuis longtemps.
func (w *watcher) slow(files map[string]*pending, doc, incoming []run.Entry, start time.Time) {
	first := files[doc[0].Path]
	since, told, changing := first.waiting, first.told, false
	for _, e := range doc {
		f := files[e.Path]
		if f.waiting.Before(since) {
			since = f.waiting
		}
		if f.told.After(told) {
			told = f.told
		}
		changing = changing || !f.since.Before(start)
	}
	for _, e := range incoming {
		changing = changing || !files[e.Path].since.Before(start)
	}
	wait := start.Sub(since)
	if !changing || wait <= slowAfter || !told.IsZero() && start.Sub(told) < slowAgain {
		return
	}
	for _, e := range doc {
		files[e.Path].told = start
	}
	w.journal.line("%s change encore depuis %d minutes : il sera converti quand il ne bougera plus.", filepath.Base(doc[0].Path), int(wait.Minutes()))
}

// converted dit si le fichier est déjà converti, tel qu'il est. Une version que le
// système ne donne pas n'est pas un changement.
func (w *watcher) converted(path string, s stamp) bool {
	old, ok := w.done[path]
	return ok && (!s.known || s == old)
}

// refused dit si tout le document a été refusé tel qu'il est, sans pouvoir être rangé. Une
// page changée, ajoutée ou retirée (regroup), et il est essayé à nouveau, entier.
func (w *watcher) refused(doc []run.Entry) bool {
	return !slices.ContainsFunc(doc, func(e run.Entry) bool {
		old, ok := w.stuck[e.Path]
		return !ok || e.Info != nil && stampOf(e.Info) != old
	})
}

// inRound dit si ce document est à prendre pendant ce tour.
func (w *watcher) inRound(files map[string]*pending, doc []run.Entry) bool {
	return !w.tried[doc[0].Path] && settled(files, doc, w.round, w.Settle)
}

// convert appelle le moteur une fois et note au journal ce qui est nouveau. Ce qui
// est prêt se juge au début du tour : pendant une longue conversion, personne ne regarde
// si d'autres pages arrivent.
func (w *watcher) convert(ctx context.Context) {
	o := w.Options
	o.Skip = func(path string, info fs.FileInfo) bool { return w.converted(path, stampOf(info)) }
	var first time.Time // début du premier document
	var noted []run.Entry
	var pos int
	o.BeforeMove = func(i int) error {
		if i == 0 {
			pos = 1
		} else {
			pos += 1 + len(filepath.Base(noted[i-1].Path))
		}
		return markDeparture(w.notePath(), pos)
	}
	refused := 0
	o.Ready = func(doc, incoming []run.Entry) bool {
		if w.refused(doc) {
			refused++
			return false
		}
		if len(w.sending[doc[0].Path]) > 0 || !slices.Equal(paths(doc), w.docs[doc[0].Path]) || !w.inRound(w.files, slices.Concat(doc, incoming)) {
			return false
		}
		if first.IsZero() {
			first = w.now()
		}
		w.more = w.now().Sub(first) >= batchTime
		w.tried[doc[0].Path] = !w.more
		if w.more {
			return false
		}
		// Un groupe ne doit pas commencer sans note complète sur disque.
		if len(doc) > 1 {
			if !w.begin(doc) {
				return false
			}
			noted, pos = doc, 0
		}
		return true
	}
	o.Noted = func(s run.Skipped) bool {
		old, ok := w.left[s.File]
		return ok && old.noted && old.reason == s.Reason
	}
	o.Begin = func(doc []run.Entry) {
		if len(doc) == 1 {
			noted = nil
			w.begin(doc)
		}
	}
	o.End = func() {
		if noted != nil {
			w.current.set("", time.Time{})
		} else {
			w.end()
		}
	}
	o.Finish = true
	res, err := w.execute(ctx, o)
	// Le moteur s'arrête au premier déplacement incertain. Sa note doit
	// survivre au redémarrage, même si une seule page est encore en entrée.
	if noted != nil {
		if res.ManualReview {
			w.recovered, w.expectNote = false, true
			if pos == 0 {
				w.markPartial(noted)
			}
		} else {
			w.end()
		}
	}
	if err == nil {
		w.ended("moteur")
	}
	res.Held -= refused // ceux-là n'attendent rien
	w.record(res)
	if err != nil && ctx.Err() == nil {
		w.fail("moteur", err)
	}
}

// record retient ce que le lancement laisse en place et écrit au journal ce qui
// n'y est pas encore.
func (w *watcher) record(res run.Result) {
	if res.ManualReview {
		w.manualReview = true
	}
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }

	for _, m := range res.Made {
		if m.OCR != nil {
			add("%s — %s", filepath.Base(m.PDF), m.OCR.String())
		}
		for _, path := range m.Sources {
			delete(w.files, path) // le même nom peut revenir : ce sera un nouveau fichier
			delete(w.stuck, path)
			if _, ok := w.left[path]; ok {
				add("Converti après attente : %s", filepath.Base(path))
				delete(w.left, path)
			}
		}
	}
	known := 0
	for _, s := range res.Skipped {
		// Le nom peut déjà être revenu. Seul le résultat de ce lancement
		// peut encore le retenir (res.Stuck, ci-dessous).
		delete(w.stuck, s.File)
		old, ok := w.left[s.File]
		if ok = ok && old.reason == s.Reason; ok {
			known++
		} else {
			add("Laissé de côté : %s (%s)", filepath.Base(s.File), s.Reason)
		}
		if _, err := os.Lstat(s.File); errors.Is(err, fs.ErrNotExist) && !w.ignored[s.File] {
			delete(w.left, s.File) // rangé dans « Erreurs » : le même nom peut revenir
			delete(w.files, s.File)
			continue
		}
		w.left[s.File] = leftFile{reason: s.Reason, noted: ok && old.noted || res.ReportWritten != ""}
	}
	// Sans PDF, le même avertissement dit la même chose qu'au lancement précédent.
	warned := map[string]bool{}
	for _, text := range res.Warnings {
		if len(res.Made) > 0 || !w.warned[text] {
			add("Attention : %s", text)
		}
		warned[text] = true
	}
	w.warned = warned
	for _, u := range res.Unmoved {
		// Une page signalée comme remplacée après la création du PDF peut
		// avoir la même taille et la même date que la version convertie.
		if _, skipped := w.left[u.Path]; skipped {
			delete(w.stuck, u.Path)
			continue
		}
		// Ne pas masquer les autres pages avant le regroupement. Si l'une
		// change, le moteur doit revoir le document entier.
		if len(w.docs[u.Path]) > 1 {
			w.stuck[u.Path] = stampOf(u.Info)
			continue
		}
		w.done[u.Path] = stampOf(u.Info)
		add("%s est converti mais reste dans le dossier : il ne sera pas converti à nouveau tant qu'il ne change pas. Rangez-le vous-même.", filepath.Base(u.Path))
	}

	for _, u := range res.Stuck {
		w.stuck[u.Path] = stampOf(u.Info)
		add("%s reste dans le dossier : il ne sera pas essayé à nouveau tant qu'il ne change pas. Rangez-le vous-même.", filepath.Base(u.Path))
	}

	if len(res.Made) == 0 && len(lines) == 0 {
		return
	}
	summary := []string{
		count(len(res.Made), "PDF créé", "PDF créés"),
		count(len(res.Skipped), "fichier laissé de côté", "fichiers laissés de côté"),
		count(len(res.Warnings), "avertissement", "avertissements"),
	}
	if known > 0 {
		summary[1] += fmt.Sprintf(" (dont %s)", count(known, "déjà signalé", "déjà signalés"))
	}
	if res.Held > 0 {
		summary = append(summary, count(res.Held, "document en attente", "documents en attente"))
	}
	w.journal.line("Conversion : %s.", strings.Join(summary, ", "))
	for _, line := range lines {
		w.journal.line("%s", line)
	}
}

func count(n int, one, many string) string {
	if n > 1 {
		return fmt.Sprintf("%d %s", n, many)
	}
	return fmt.Sprintf("%d %s", n, one)
}

// fail note une erreur : la première fois, puis au plus une fois par errorPause. Le
// prochain regard réessaiera.
func (w *watcher) fail(source string, err error) {
	now, text := w.now(), strings.TrimSuffix(err.Error(), ".")+"."
	maps.DeleteFunc(w.failed, func(_ string, f failure) bool { return !f.open && now.Sub(f.at) >= errorPause })
	if f, known := w.failed[text]; known && now.Sub(f.at) < errorPause {
		return
	}
	w.failed[text] = failure{source: source, at: now, open: true}
	w.journal.line("Erreur : %s Nouvel essai au prochain regard.", text)
}

// ended note la fin des erreurs de cette source : ce qui échouait vient de réussir.
func (w *watcher) ended(source string) {
	for _, text := range slices.Sorted(maps.Keys(w.failed)) {
		if f := w.failed[text]; f.open && f.source == source {
			f.open = false
			w.failed[text] = f
			w.journal.line("Fin de l'erreur : %s", text)
		}
	}
}
