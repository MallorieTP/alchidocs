package watch

import (
	"fmt"
	"io"
	"slices"
	"time"
)

// maxWaiting est le nombre de lignes gardées pour une sortie standard qui ne se vide pas.
const maxWaiting = 20_000

// output écrit les lignes du journal sur la sortie standard sans jamais l'attendre : si
// elle est reliée à un tube que personne ne lit, une écriture peut durer toujours. Quand
// trop de lignes attendent, les suivantes manquent, et la première qui passe ensuite le
// dit. Une seule goroutine à la fois appelle Write.
type output struct {
	lines chan []byte
	done  chan struct{} // fermé quand tout est écrit, après close
	lost  int
}

func newOutput(w io.Writer) *output {
	o := &output{lines: make(chan []byte, maxWaiting), done: make(chan struct{})}
	go func() {
		defer close(o.done)
		for line := range o.lines {
			w.Write(line) // la sortie a pu être fermée : le fichier reste
		}
	}()
	return o
}

// Write reçoit une ligne entière du journal, avec sa date.
func (o *output) Write(line []byte) (int, error) {
	text := slices.Clone(line)
	if o.lost > 0 {
		text = fmt.Appendf(nil, "%sSortie non lue : %s ici.\n%s", line[:len(dateFormat)+2],
			count(o.lost, "ligne du journal manque", "lignes du journal manquent"), line)
	}
	select {
	case o.lines <- text:
		o.lost = 0
	default:
		o.lost++
	}
	return len(line), nil
}

// close laisse aux dernières lignes le temps de sortir, most au plus.
func (o *output) close(most time.Duration) {
	close(o.lines)
	select {
	case <-o.done:
	case <-time.After(most):
	}
}
