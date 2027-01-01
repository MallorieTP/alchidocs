package run

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

var errMovePanic = fmt.Errorf("Erreur inattendue pendant le rangement du groupe (%w)", errMoveResidual)

// Un refus avant le départ d'une page ne doit laisser aucun autre original
// dans le dossier d'arrivée. Un déplacement incertain interdit toute relance.
func moveGroup(paths []string, before []fs.FileInfo, dir string, note func(int) error) (failed int, err error) {
	moved := make([]Entry, len(paths))
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("%w. Vérifiez aussi le dossier %s", errMovePanic, dir)
		}
		if needsReview(err) {
			var names []string
			for i, page := range moved {
				names = append(names, paths[i])
				if page.Path != "" {
					names = append(names, page.Path)
				}
			}
			err = fmt.Errorf("%w. Vérifiez ces emplacements : %s.", err, strings.Join(names, ", "))
		}
	}()
	for i, path := range paths {
		failed = i
		if before[i] == nil || changed(path, before[i]) {
			return i, errChanged
		}
		if err := probe(path); inUse(err) || errors.Is(err, fs.ErrPermission) {
			return i, err
		}
		if err := checkStreams(path, dir); err != nil {
			return i, err
		}
	}
	for i, path := range paths {
		failed = i
		if note != nil {
			if e := note(i); e != nil {
				return i, fmt.Errorf("La mise à jour de la note a échoué (%v). Vérifiez aussi %s (%w).", e, dir, errMoveResidual)
			}
		}
		moved[i], err = movePage(path, dir, before[i])
		if err == nil {
			continue
		}
		if needsReview(err) {
			return i, err
		}
		for j := i - 1; j >= 0; j-- {
			page := moved[j]
			if _, e := os.Lstat(paths[j]); !errors.Is(e, fs.ErrNotExist) {
				return i, &moveResidual{src: page.Path, dst: paths[j]}
			}
			// Une copie de retour peut avoir une nouvelle identité et une date arrondie.
			if e := moveExact(page.Path, paths[j], page.Info, &before[j]); e != nil {
				return i, errors.Join(&moveResidual{src: page.Path, dst: paths[j]}, e)
			}
		}
		return i, err
	}
	return -1, nil
}

// Les deux destinations suivent la même règle. Seuls les refus dus aux droits
// de l'original restent bloqués quand le dossier d'arrivée redevient accessible.
func (r *Result) tidyGroup(paths []string, before []fs.FileInfo, o Options, converted bool) {
	dir := o.Errors
	if converted {
		dir = o.Done
	}
	if dir == "" || len(paths) == 0 {
		return
	}
	var i int
	var err error
	if len(paths) == 1 && !o.resuming() {
		err = tidy(paths[0], dir, before[0])
	} else {
		i, err = moveGroup(paths, before, dir, o.BeforeMove)
	}
	if err == nil {
		return
	}
	msg := moveWarning(paths[i], err)
	if converted {
		msg = "PDF créé, mais " + msg
	}
	if !errors.Is(err, errMovePanic) {
		r.Warnings = append(r.Warnings, msg)
	}
	if needsReview(err) {
		r.review(err)
	}
	if errors.Is(err, errChanged) {
		if converted {
			r.Skipped = append(r.Skipped, Skipped{File: paths[i], Reason: changing})
		} else {
			r.Skipped[len(r.Skipped)-len(paths)+i].Reason = changing
		}
	}
	blocked := errors.Is(err, fs.ErrPermission) && !r.ManualReview && errors.Is(probe(paths[i]), fs.ErrPermission)
	if !converted && !r.ManualReview && !blocked {
		return
	}
	for j, path := range paths {
		if r.ManualReview && j < i {
			if _, e := os.Lstat(path); errors.Is(e, fs.ErrNotExist) {
				continue
			}
		}
		u := Unmoved{Path: path, Info: before[j]}
		if converted {
			r.Unmoved = append(r.Unmoved, u)
		} else {
			r.Stuck = append(r.Stuck, u)
		}
	}
}
