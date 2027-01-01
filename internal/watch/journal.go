package watch

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"alchidocs/internal/plainfile"
	"alchidocs/internal/run"
)

// maxPending est le poids des lignes gardées tant que le fichier journal ne peut
// pas être écrit.
const maxPending = 1 << 20

// journal écrit une ligne par événement, à la fin d'un fichier s'il a un chemin, puis
// sur la sortie standard. Le fichier est ouvert à chaque écriture : il peut être renommé,
// ou se trouver sur un partage qui disparaît puis revient. Il n'est jamais écrit à travers
// un lien.
type journal struct {
	out  io.Writer
	path string
	now  func() time.Time

	mu       sync.Mutex // une longue conversion est signalée pendant qu'elle dure
	waiting  bool       // le dossier « Erreurs » doit revenir avant le contrôle du journal
	inErrors bool       // seul HoldLog peut alors préparer le dossier
	pending  []byte     // lignes pas encore dans le fichier
}

// errForeign : le fichier existe, et ce n'est pas un journal de ce programme.
var errForeign = errors.New("pas un journal")

// check crée le fichier s'il manque, et contrôle qu'il est vide ou commence par la date
// d'une ligne ; une erreur est un refus de démarrer.
func (j *journal) check() error {
	if j.path == "" {
		return nil
	}
	if !j.inErrors {
		if err := os.MkdirAll(filepath.Dir(j.path), 0o755); err != nil {
			return err
		}
	}
	f, err := j.open(os.O_RDWR)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, len(dateFormat)+2)
	switch n, err := io.ReadFull(f, head); {
	case n == 0 && err == io.EOF:
		return nil
	case err != nil && err != io.ErrUnexpectedEOF:
		return err
	}
	if _, err := time.Parse(dateFormat+"  ", string(head)); err != nil {
		return errForeign
	}
	return nil
}

// Le partage est revenu. Contrôler le journal avant de lui confier les lignes en attente.
func (w *watcher) resumeJournal() bool {
	j := w.journal
	release, wait, err := run.HoldLog(w.Options)
	if wait && err == nil {
		release()
		return false
	}
	if err == nil {
		err = j.check()
	}
	if err != nil {
		release()
		w.fail("journal", fmt.Errorf("Le journal %s ne peut pas être ouvert.", j.path))
		return false
	}
	w.release = release
	j.mu.Lock()
	j.waiting = false
	j.write()
	j.mu.Unlock()
	w.ended("journal")
	return true
}

func (j *journal) open(mode int) (*os.File, error) {
	return plainfile.OpenFile(j.path, mode|os.O_APPEND|os.O_CREATE, 0o644)
}

func (j *journal) line(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	// Sous Linux, un nom de fichier peut contenir une fin de ligne.
	text := run.Visible(fmt.Sprintf(format, args...))
	line := j.now().Format(dateFormat) + "  " + text + "\n"
	defer io.WriteString(j.out, line) // après le fichier ; une sortie fermée n'empêche rien
	if j.path == "" {
		return
	}
	j.pending = append(j.pending, line...)
	if over := len(j.pending) - maxPending; over > 0 { // les plus anciennes lignes entières
		j.pending = j.pending[over+bytes.IndexByte(j.pending[over:], '\n')+1:]
	}
	j.write()
}

// flush ajoute au fichier les lignes en attente.
func (j *journal) flush() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.write()
}

// write est flush, une fois mu pris ; en cas d'échec, les lignes attendent le prochain
// appel.
func (j *journal) write() {
	if j.waiting || len(j.pending) == 0 {
		return
	}
	f, err := j.open(os.O_WRONLY)
	if err != nil {
		return
	}
	n, _ := f.Write(j.pending)
	f.Close()
	j.pending = j.pending[n:]
	if len(j.pending) == 0 {
		j.pending = nil
	}
}
