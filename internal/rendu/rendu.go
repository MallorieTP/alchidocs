// Package rendu transforme les pages d'un PDF en images dans un processus isolé.
package rendu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"runtime"
	"time"

	"alchidocs/internal/lecture"
	"alchidocs/internal/pdfout"
)

const (
	MaxBytes  = lecture.MaxBytes
	maxPages  = 200
	MaxPixels = 40_000_000 // une feuille A4 à 600 ppp
	timeout   = 30 * time.Second
)

var (
	ErrUnsupported = errors.New("rendu en image disponible seulement sous Windows")
	ErrUnreadable  = lecture.ErrUnreadable
	ErrEncrypted   = lecture.ErrEncrypted
	ErrTooBig      = lecture.ErrTooBig
	ErrPages       = lecture.ErrPages
	ErrMissing     = errors.New("page absente du PDF")
	ErrPixels      = errors.New("page trop grande à cette résolution")
	ErrOptions     = errors.New("options de rendu invalides")
	ErrTimeout     = errors.New("délai de rendu dépassé")
	ErrInterrupted = errors.New("auxiliaire de rendu interrompu")
)

// Pages vide désigne toutes les pages. Sinon les numéros croissent à partir de 1.
// Les valeurs nulles donnent 150 ppp, PNG et une qualité JPEG de 90.
type Options struct {
	Pages   []int
	DPI     int
	Format  string
	Quality int
	OnCount func(int)        // après validation de la sélection
	OnError func(int, error) // par page, même si la suite est interrompue
}

type Result struct {
	Pages    int   // nombre de pages du PDF
	Rendered int   // images acceptées par le destinataire
	Failed   []int // pages dont le rendu a échoué
}

func (o *Options) defaults() error {
	if o.DPI == 0 {
		o.DPI = 150
	}
	if o.Format == "" {
		o.Format = "png"
	}
	if o.Quality == 0 {
		o.Quality = 90
	}
	if o.DPI < 72 || o.DPI > 600 || o.Quality < 1 || o.Quality > 100 || o.Format != "png" && o.Format != "jpeg" {
		return ErrOptions
	}
	return nil
}

// Render attend le retour de visit avant de lancer la page suivante.
// Un échec de rendu est signalé à la fin, une erreur de visit arrête la série.
func Render(ctx context.Context, pdf []byte, o Options, visit func(int, []byte) error) (r Result, err error) {
	if runtime.GOOS != "windows" {
		return r, ErrUnsupported
	}
	if err = ctx.Err(); err != nil {
		return r, err
	}
	if len(pdf) > MaxBytes || len(o.Pages) > maxPages {
		return r, ErrTooBig
	}
	if visit == nil || o.defaults() != nil {
		return r, ErrOptions
	}
	for i, n := range o.Pages {
		if n < 1 || i > 0 && n <= o.Pages[i-1] {
			return r, ErrPages
		}
	}
	if !bytes.Contains(pdf[:min(len(pdf), 1024)], []byte("%PDF-")) || !bytes.Contains(pdf[max(0, len(pdf)-1024):], []byte("%%EOF")) {
		return r, ErrUnreadable
	}

	// Windows peut ouvrir un document chiffré sans mot de passe de lecture.
	if pdfout.Encrypted(pdf) {
		return r, ErrEncrypted
	}

	// La page zéro compte les pages une seule fois, avant toute publication.
	pages := o.Pages
	var failures []error
	var stopped error
	n := 0
	accept := func(data []byte, problem error) int {
		if ctx.Err() != nil {
			return 0
		}
		if n == 0 {
			if problem != nil {
				stopped = problem
				return 0
			}
			if len(data) != 1 || data[0] == 0 || data[0] > maxPages {
				stopped = ErrInterrupted
				return 0
			}
			r.Pages = int(data[0])
			if len(pages) == 0 {
				pages = make([]int, r.Pages)
				for i := range pages {
					pages[i] = i + 1
				}
			} else if pages[len(pages)-1] > r.Pages {
				stopped = ErrMissing
				return 0
			}
			if o.OnCount != nil {
				o.OnCount(r.Pages)
			}
		} else {
			if problem != nil {
				if o.OnError != nil {
					o.OnError(n, problem)
				}
				r.Failed = append(r.Failed, n)
				failures = append(failures, fmt.Errorf("page %d : %w", n, problem))
			} else {
				if stopped = visit(n, data); stopped != nil {
					return 0
				}
				r.Rendered++
			}
			pages = pages[1:]
		}
		if len(pages) == 0 || ctx.Err() != nil {
			return 0
		}
		n = pages[0]
		return n
	}
	retried := 0
	for {
		err = session(ctx, pdf, o, n, accept)
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		if stopped != nil {
			return r, stopped
		}
		if err == nil {
			break
		}
		if n == 0 || len(pages) == 0 {
			return r, err
		}
		if err == errNotSent {
			if retried != n {
				retried = n
				continue
			}
			err = ErrInterrupted
		}
		if accept(nil, err) == 0 {
			break
		}
	}
	return r, errors.Join(failures...)
}

// Scans garde le PDF ouvert entre deux pages de secours. La lecture du PDF
// décide des numéros au fil de l'eau. Un canal rompu ne sera pas rouvert.
func Scans(ctx context.Context, pdf []byte) (render func(int) []byte, closeSession func()) {
	page := 0
	next, stop := iter.Pull(func(yield func([]byte) bool) {
		if runtime.GOOS != "windows" || ctx.Err() != nil || len(pdf) > MaxBytes || pdfout.Encrypted(pdf) {
			return
		}
		o := Options{DPI: lecture.ScanDPI, Format: "png", Quality: 90}
		count := 0
		session(ctx, pdf, o, 0, func(data []byte, problem error) int {
			if count == 0 {
				if problem != nil || len(data) != 1 || data[0] == 0 || data[0] > maxPages {
					return 0
				}
				count = int(data[0])
			} else if !yield(data) {
				return 0
			}
			if page > count || ctx.Err() != nil {
				return 0
			}
			return page
		})
	})
	return func(n int) []byte {
		if n <= page || ctx.Err() != nil {
			return nil
		}
		page = n
		data, _ := next()
		return data
	}, stop
}
