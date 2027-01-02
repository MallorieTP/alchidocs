// Package tableau extrait les grilles dont le dessin permet de placer le texte.
package tableau

import (
	"context"
	"time"

	"alchidocs/internal/lecture"
)

type Options lecture.Options
type Issue lecture.Issue

type Result struct {
	Tables []Table
	Issues []Issue
	Empty  []int // Pages lues sans tableau lors de la conversion intégrale.
	Pages  int

	RepeatedRowsRemoved []int
}

type Table struct {
	FirstPage, LastPage int
	Rows                [][]Cell
	Merges              []Merge
	Header              int
}

type Kind int

const (
	Empty Kind = iota
	Text
	Number
	Date
)

type Cell struct {
	Kind             Kind
	Text, Number     string
	Decimals         int
	Grouped, Percent bool
	Date             time.Time
	Right            bool
	raised           bool
}

// Les indices de départ sont à base zéro.
type Merge struct{ Row, Col, Rows, Cols int }

var (
	ErrUnreadable = lecture.ErrUnreadable
	ErrEncrypted  = lecture.ErrEncrypted
	ErrTooBig     = lecture.ErrTooBig
	ErrPages      = lecture.ErrPages
)

const (
	MaxBytes    = lecture.MaxBytes
	maxCells    = lecture.MaxCells
	scan        = lecture.Scan
	uncertain   = lecture.Uncertain
	unsupported = lecture.Unsupported
	incomplete  = "tableau sans quadrillage complet"
	absent      = "aucun tableau détecté"
)

// Extract lit uniquement le dessin. Une erreur globale annule tout résultat partiel.
func Extract(ctx context.Context, pdf []byte, o Options) (out Result, err error) {
	var last *grid
	var done []*grid
	flush := func() {
		if last != nil {
			out.RepeatedRowsRemoved = append(out.RepeatedRowsRemoved, last.joinPages()...)
			done = append(done, last)
			last = nil
		}
	}

	monthFirstSeen := false
	err = lecture.Read(ctx, pdf, lecture.Options(o), false, func(page int, a *lecture.Drawing, end bool) {
		out.Pages++
		grids, chars := tables(a)
		monthFirstSeen = monthFirstSeen || mentionsMonthFirst(chars)
		empty := true
		drawingReported := false
		for _, g := range grids {
			if (g.hasDrawing || g.reason == lecture.DrawingReason) && !drawingReported {
				out.Issues = append(out.Issues, Issue{Page: page, Reason: lecture.DrawingReason})
				drawingReported = true
			}
			if g.reason == absent {
				continue
			}
			empty = false
			if g.reason != "" {
				if g.reason != lecture.DrawingReason {
					out.Issues = append(out.Issues, Issue{Page: page, Reason: g.reason})
				}
				flush()
				continue
			}
			g.FirstPage = page
			g.LastPage = page
			monthFirstSeen = monthFirstSeen || hasUSDate(g.Rows)
			g.columns = classify(ctx, &g.Table)
			// Avec plusieurs grilles sur une page, la suite est ambiguë.
			if len(grids) != 1 {
				flush()
				done = append(done, &g)
			} else if last == nil || !last.connect(g) {
				flush()
				last = &g
			}
		}
		if empty {
			flush()
		}
		if unruled(grids, chars) {
			out.Issues = append(out.Issues, Issue{Page: page, Reason: "tableau sans quadrillage non repris"})
		} else if empty {
			if len(o.Pages) == 0 {
				out.Empty = append(out.Empty, page)
			} else {
				out.Issues = append(out.Issues, Issue{Page: page, Reason: absent})
			}
		}
		if !end {
			return
		}
		// Ici, et non après la lecture : un arrêt demandé y est rattrapé.
		flush()
		// Une indication explicite reste valable même si les deux ordres coexistent.
		english, dayFirst := false, false
		for _, g := range done {
			for _, c := range g.columns {
				english = english || c.english
				dayFirst = dayFirst || c.dayFirst
			}
		}
		for _, g := range done {
			g.protectText(ctx, monthFirstSeen || english && !dayFirst)
			out.Tables = append(out.Tables, g.Table)
		}
	})
	if err != nil {
		return Result{}, err
	}
	return out, nil
}
