package tableau

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Les signes projetés sont déjà triés par ligne de base. Écarter aussi
// l'intérieur des grilles refusées, qui n'ont pas forcément de cases.
func unruled(grids []grid, chars []letter) bool {
	found := false
	budget := 128 * len(chars) // borner les passages sur les grilles côte à côte
	for _, g := range grids {
		if len(g.x) < 2 || len(g.y) < 2 {
			continue
		}
		found = true
		start := sort.Search(len(chars), func(i int) bool { return chars[i].Y >= g.y[0] })
		for i := start; i < len(chars) && chars[i].Y <= g.y[len(g.y)-1]; i++ {
			budget--
			if budget < 0 {
				return false
			}
			if chars[i].End > g.x[0] && chars[i].X < g.x[len(g.x)-1] {
				chars[i].Text = ""
			}
		}
	}
	if !found {
		return false
	}
	chars = slices.DeleteFunc(chars, func(c letter) bool { return c.Text == "" })
	var a, b []fragment
	var y0, y1 float64
	for len(chars) > 0 {
		first := chars[0]
		n := 1
		for n < len(chars) && chars[n].Y-first.Y <= .28*min(first.Height, chars[n].Height) {
			n++
		}
		c := fragments(chars[:n])
		step := first.Y - y1
		if step >= .8*first.Height && step <= 4*first.Height && math.Abs(step-(y1-y0)) <= tol && alignedRows(a, b, c) {
			return true
		}
		a, b = b, c
		y0, y1 = y1, first.Y
		chars = chars[n:]
	}
	return false
}

type fragment struct {
	left, right float64
	short       bool
}

var listMarker = regexp.MustCompile(`^([-•–*]|[0-9]+[.)]|[a-zA-Z][.)])$`)

func shortValue(s string) bool {
	i := strings.LastIndexByte(s, ' ')
	if i < 0 {
		return true
	}
	unit := s[i+1:]
	if !currency.MatchString(unit) && !strings.ContainsAny(unit, "€$£¥") {
		return false
	}
	n, _ := parseNumber(strings.TrimSpace(s[:i]), 0)
	return n.Kind == Number && !n.Percent
}

func fragments(line []letter) []fragment {
	sort.Slice(line, func(i, j int) bool { return line[i].X < line[j].X })
	var row []fragment
	start := 0
	for i, c := range line {
		if c.Bad || c.Bullet || c.End <= c.X || math.Abs(c.EndY-c.Y) > .2*c.Height {
			return nil
		}
		if i+1 < len(line) && line[i+1].X-c.End <= 1.5*max(c.Height, line[i+1].Height) {
			continue
		}
		if start == 0 && i == len(line)-1 {
			return nil
		}
		cell, reason := assemble(line[start:i+1], line[start].X, c.End)
		if reason != "" || start == 0 && listMarker.MatchString(cell.Text) {
			return nil
		}
		row = append(row, fragment{line[start].X, c.End, shortValue(cell.Text)})
		start = i + 1
	}
	return row
}

func alignedRows(a, b, c []fragment) bool {
	if len(a) < 2 || len(a) != len(b) || len(a) != len(c) {
		return false
	}
	close := func(x, y, z float64) bool { return max(x, y, z)-min(x, y, z) <= tol }
	// Face à deux colonnes de texte, chercher au moins une colonne
	// de valeurs courtes sur deux lignes, sans l'imposer au titre.
	compact := false
	for i, p := range a {
		q, r := b[i], c[i]
		if p.short && q.short || p.short && r.short || q.short && r.short {
			compact = true
		}
		if !close(p.left, q.left, r.left) && !close(p.right, q.right, r.right) &&
			!close((p.left+p.right)/2, (q.left+q.right)/2, (r.left+r.right)/2) {
			return false
		}
	}
	return len(a) > 2 || compact
}
