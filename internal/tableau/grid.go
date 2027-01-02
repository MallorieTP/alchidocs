package tableau

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"alchidocs/internal/lecture"
)

const tol = 1.5

type grid struct {
	Table
	columns              []columnInfo
	x, y                 []float64
	reason               string
	aligned              bool
	owners               map[int]int
	headerFont, dataFont string
	continuations        []Table
	hasDrawing           bool
	keepTitles           bool // au moins une page sans titre prouvé par sa police
}

type rule struct {
	vertical          bool
	at, lo, hi, width float64
	order             int
}

func (r rule) span(x bool) (float64, float64) {
	if r.vertical == x {
		return r.at, r.at
	}
	return r.lo, r.hi
}

type letter = lecture.Glyph
type drawing struct {
	*lecture.Drawing
	letters    []letter
	maxHeight  float64
	candidates int
	marks      []lecture.Segment
}

func tables(page *lecture.Drawing) ([]grid, []letter) {
	if page.Reason != "" {
		return []grid{{reason: page.Reason}}, nil
	}
	chars, edges, aligned := page.Project(true)
	a := drawing{Drawing: page, letters: chars, marks: page.Curves}
	var rules []rule
	for _, e := range edges {
		if math.Abs(e.X-e.End) <= .6 && math.Abs(e.Y-e.EndY) > tol {
			rules = append(rules, rule{true, (e.X + e.End) / 2, min(e.Y, e.EndY), max(e.Y, e.EndY), e.Width, e.Order})
		} else if math.Abs(e.Y-e.EndY) <= .6 && math.Abs(e.X-e.End) > tol {
			rules = append(rules, rule{false, (e.Y + e.EndY) / 2, min(e.X, e.End), max(e.X, e.End), e.Width, e.Order})
		} else if math.Abs(e.X-e.End) > .6 && math.Abs(e.Y-e.EndY) > .6 {
			a.marks = append(a.marks, e)
		}
	}

	for _, c := range a.letters {
		a.maxHeight = max(a.maxHeight, c.Height)
	}
	sort.SliceStable(a.letters, func(i, j int) bool { return a.letters[i].Y < a.letters[j].Y })
	var out []grid
	a.candidates = 128 * (len(a.letters) + len(rules))
	a.split(rules, false, 0, &out)
	for i := range out {
		out[i].aligned = aligned
	}
	if len(out) == 0 {
		if page.Scan {
			return []grid{{reason: scan}}, nil
		}
		var xs, ys []float64
		for _, r := range rules {
			if r.vertical {
				xs = append(xs, r.at)
			} else {
				ys = append(ys, r.at)
			}
		}
		if len(coordinates(xs)) >= 3 || len(coordinates(ys)) >= 3 {
			return []grid{{reason: incomplete}}, chars
		}
	}
	return out, chars
}

// Séparer d'abord par les bandes vides. Aucun croisement trait par trait.
func (a *drawing) split(r []rule, x bool, depth int, out *[]grid) {
	if len(r) < 3 {
		return
	}
	if depth > 20 {
		panic(ErrTooBig)
	}
	a.Charge(len(r), 0)
	sort.Slice(r, func(i, j int) bool { u, _ := r[i].span(x); v, _ := r[j].span(x); return u < v })
	start := 0
	_, end := r[0].span(x)
	for i, line := range r {
		lo, hi := line.span(x)
		if lo > end+tol {
			a.split(r[start:i], !x, depth+1, out)
			start = i
		}
		end = max(end, hi)
	}
	if start > 0 || !x && depth == 0 {
		a.split(r[start:], !x, depth+1, out)
		return
	}
	var g grid
	for _, v := range r {
		if v.vertical {
			g.x = append(g.x, v.at)
		}
	}
	g.x = coordinates(g.x)
	// Un soulignement commence et finit sous le texte, à l'intérieur d'une colonne.
	kept := r[:0]
	for _, line := range r {
		if !line.vertical {
			i := sort.SearchFloat64s(g.x, line.lo-tol)
			if i > 0 && i < len(g.x) && line.hi < g.x[i]-tol && a.underlines(line) {
				continue
			}
			g.y = append(g.y, line.at)
		}
		kept = append(kept, line)
	}
	g.y = coordinates(g.y)
	if len(g.x) < 3 && len(g.y) < 3 {
		return
	}
	g.reason = incomplete
	if len(g.x) >= 3 && len(g.y) >= 3 {
		g.build(a, kept)
	}
	*out = append(*out, g)
}

func (a *drawing) underlines(line rule) bool {
	start := sort.Search(len(a.letters), func(i int) bool { return a.letters[i].Y >= line.at-.3*a.maxHeight })
	left, right := line.hi, line.lo
	for _, c := range a.letters[start:] {
		a.Charge(1, 0)
		if c.Y >= line.at {
			break
		}
		if line.at-c.Y <= .3*c.Height && line.width <= .15*c.Height && c.End > line.lo && c.X < line.hi {
			left, right = min(left, c.X), max(right, c.End)
		}
	}
	return right > left && math.Abs(left-line.lo) <= tol && math.Abs(right-line.hi) <= tol
}

func coordinates(v []float64) []float64 {
	sort.Float64s(v)
	out := v[:0]
	for i := 0; i < len(v); {
		j := i + 1
		for j < len(v) && v[j]-v[i] <= tol {
			j++
		}
		out = append(out, (v[i]+v[j-1])/2)
		i = j
	}
	return out
}

// Chaque intervalle de bord doit être couvert d'un bout à l'autre ou absent.
func (a *drawing) borders(r []rule, vertical bool, axis, cross []float64) [][]bool {
	n := len(cross) - 1
	b := make([][]bool, len(axis))
	by := make([][]rule, len(axis))
	for _, v := range r {
		if v.vertical != vertical {
			continue
		}
		i := sort.SearchFloat64s(axis, v.at-tol/2)
		if i == len(axis) || math.Abs(axis[i]-v.at) > tol {
			return nil
		}
		by[i] = append(by[i], v)
	}
	for i, parts := range by {
		a.Charge(0, 0)
		b[i] = make([]bool, n)
		sort.Slice(parts, func(i, j int) bool { return parts[i].lo < parts[j].lo })
		var merged []rule
		for _, v := range parts {
			if len(merged) > 0 && merged[len(merged)-1].hi+tol >= v.lo {
				last := &merged[len(merged)-1]
				last.hi = max(last.hi, v.hi)
			} else {
				merged = append(merged, v)
			}
		}
		for _, v := range merged {
			lo := sort.SearchFloat64s(cross, v.lo-tol)
			hi := sort.SearchFloat64s(cross, v.hi-tol)
			if hi >= len(cross) || lo >= hi || math.Abs(cross[lo]-v.lo) > tol || math.Abs(cross[hi]-v.hi) > tol {
				return nil
			}
			for k := lo; k < hi; k++ {
				b[i][k] = true
			}
		}
		if i == 0 || i == len(axis)-1 {
			for _, on := range b[i] {
				if !on {
					return nil
				}
			}
		}
	}
	return b
}

func (g *grid) build(a *drawing, r []rule) {
	cols, rows := len(g.x)-1, len(g.y)-1
	if cols > 16384 || rows > maxCells/cols {
		panic(ErrTooBig)
	}
	a.Charge(0, cols*rows)
	v := a.borders(r, true, g.x, g.y)
	h := a.borders(r, false, g.y, g.x)
	if v == nil || h == nil {
		return
	}
	first := math.MaxInt
	for _, line := range r {
		first = min(first, line.order)
	}
	backgroundImage, reason := a.CheckGrid(g.x[0], g.y[0], g.x[cols], g.y[rows], first)
	if reason != "" {
		g.reason = reason
		return
	}
	// Le milieu d'un filet épais n'est pas le début de la zone lisible.
	inset := make([]float64, cols+1)
	for _, line := range r {
		if line.vertical {
			i := sort.SearchFloat64s(g.x, line.at-tol/2)
			inset[i] = max(inset[i], line.width/2-.5)
		}
	}
	owners := make([]int, rows*cols)
	sizes := make(map[int]Merge)
	g.Rows = make([][]Cell, rows)
	for y := range rows {
		a.Charge(0, 0)
		g.Rows[y] = make([]Cell, cols)
		for x := range cols {
			id := y*cols + x
			if owners[id] != 0 {
				continue
			}
			right, bottom := x+1, y+1
			for !v[right][y] {
				right++
			}
			for !h[bottom][x] {
				bottom++
			}
			for j := y; j < bottom; j++ {
				for i := x; i < right; i++ {
					a.Charge(1, 0)
					if owners[j*cols+i] != 0 || v[i][j] != (i == x) || v[i+1][j] != (i+1 == right) || h[j][i] != (j == y) || h[j+1][i] != (j+1 == bottom) {
						return
					}
					owners[j*cols+i] = id + 1
				}
			}
			if right > x+1 || bottom > y+1 {
				m := Merge{y, x, bottom - y, right - x}
				g.Merges = append(g.Merges, m)
				sizes[id] = m
			}
		}
	}
	g.reason = ""
	// Un trait de mise en page traversant la grille n'est pas une marque de case.
	for _, mark := range a.marks {
		a.Charge(1, 0)
		x := sort.SearchFloat64s(g.x, min(mark.X, mark.End)) - 1
		y := sort.SearchFloat64s(g.y, min(mark.Y, mark.EndY)) - 1
		if x < 0 || y < 0 || x >= cols || y >= rows {
			continue
		}
		id := owners[y*cols+x] - 1
		m := sizes[id]
		if max(mark.X, mark.End) < g.x[id%cols+max(1, m.Cols)] && max(mark.Y, mark.EndY) < g.y[id/cols+max(1, m.Rows)] {
			g.hasDrawing = true
			break
		}
	}
	by := map[int][]letter{}
	g.owners = map[int]int{}
	type placement struct{ owner, count int }
	runs := map[int]placement{}
	// Les signes arrivent par ligne de base croissante, même après un Td.
	type sides struct{ left, right letter }
	near := make([]sides, cols+1)
	crosses := func(c letter, i int, left bool) bool {
		if strings.IndexFunc(c.Text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
			return false
		}
		p := &near[i]
		l, r := p.left, p.right
		if left {
			if g.x[i]-c.End > .3*c.Height {
				return false
			}
			l = c
			if c.Y != p.left.Y || c.End > p.left.End {
				p.left = c
			}
		} else {
			if c.X-g.x[i] > .3*c.Height {
				return false
			}
			r = c
			if c.Y != p.right.Y || c.X < p.right.X || p.right.Height == 0 {
				p.right = c
			}
		}
		h := min(l.Height, r.Height)
		return h > 0 && math.Abs(l.Y-r.Y) <= .2*h && r.X-l.End <= .3*h
	}
	start := sort.Search(len(a.letters), func(i int) bool { return a.letters[i].Y >= g.y[0]-2 })
	for _, c := range a.letters[start:] {
		a.Charge(1, 0)
		a.candidates--
		if a.candidates < 0 {
			panic(ErrTooBig)
		}
		if c.Y > g.y[rows]+a.maxHeight {
			break
		}
		if c.Y <= g.y[0] || c.Y-c.Height*.7 >= g.y[rows] {
			continue
		}
		if max(c.X, c.End) <= g.x[0] || min(c.X, c.End) >= g.x[cols] {
			if c.End > c.X && (c.End <= g.x[0] && crosses(c, 0, true) || c.X >= g.x[cols] && crosses(c, cols, false)) {
				g.reason = "texte à cheval sur un trait"
				return
			}
			continue
		}
		y := sort.SearchFloat64s(g.y, c.Y-.32*c.Height) - 1
		x := sort.SearchFloat64s(g.x, (c.X+c.End)/2) - 1
		if c.Order < backgroundImage {
			g.reason = lecture.ImageReason
			return
		}
		if c.Bad || c.End <= c.X || math.Abs(c.EndY-c.Y) > .2*c.Height {
			g.reason = uncertain
			return
		}
		if x < 0 || y < 0 || x >= cols || y >= rows {
			g.reason = "caractère hors des cases"
			return
		}
		id := owners[y*cols+x] - 1
		p := runs[c.Run]
		if p.count > 0 && p.owner != id {
			g.reason = "texte à cheval sur un trait"
			return
		}
		runs[c.Run] = placement{id, p.count + 1}
		m := sizes[id]
		x0, y0 := id%cols, id/cols
		last := x0 + max(1, m.Cols)
		if c.X < g.x[x0]+inset[x0]-.2 || c.End > g.x[last]-inset[last]+.2 || c.Y > g.y[y0+max(1, m.Rows)]+.2 || c.Y-.7*c.Height < g.y[y0]-.2 {
			g.reason = "texte à cheval sur un trait"
			return
		}
		if crosses(c, x0, false) || crosses(c, last, true) {
			g.reason = "texte à cheval sur un trait"
			return
		}
		// Regrouper sur la ligne de base d'origine après contrôle de la case réelle.
		c.Y += c.Rise
		g.owners[c.Order] = id
		by[id] = append(by[id], c)
	}
	// Le reste de la suite peut aussi être entièrement hors de la grille.
	for run, p := range runs {
		if p.count != a.RunLength(run) {
			g.reason = "texte à cheval sur un trait"
			return
		}
	}
	if len(by) == 0 {
		g.reason = absent
		return
	}
	for id := range owners {
		group := by[id]
		if len(group) == 0 {
			continue
		}
		a.Charge(0, 0)
		x, y := id%cols, id/cols
		if !a.positionExponents(group) {
			g.reason = "exposant incertain dans la case " + ref(y, x)
			return
		}
		cell, reason := assemble(group, g.x[x], g.x[x+max(1, sizes[id].Cols)])
		if reason != "" {
			g.reason = reason
			return
		}
		g.Rows[y][x] = cell
	}
	g.findHeader(cols)
	// Une même police doit distinguer tout le titre de toutes les données. Une première
	// ligne de montants en gras reste une donnée.
	n := max(1, g.Header) * cols
	for _, row := range g.Rows[:max(1, g.Header)] {
		for _, c := range row {
			if looksLikeData(c.Text) {
				return
			}
		}
	}
	var font string
	for id, group := range by {
		if id >= n {
			continue
		}
		for _, c := range group {
			if c.FontName == "" || font != "" && font != c.FontName {
				return
			}
			font = c.FontName
		}
	}
	var dataFont string
	for id, group := range by {
		if id < n {
			continue
		}
		for _, c := range group {
			if c.FontName == "" || c.FontName == font || dataFont != "" && c.FontName != dataFont {
				return
			}
			dataFont = c.FontName
		}
	}
	if dataFont != "" && font != "" {
		g.headerFont, g.dataFont = font, dataFont
		g.Header = max(1, g.Header)
	}
}

func (g *grid) findHeader(cols int) {
	header := 0
	for _, c := range g.Rows[0] {
		if c.Text == "" {
			continue
		}
		if strings.IndexFunc(c.Text, unicode.IsLetter) < 0 {
			return
		}
		header = 1
	}
	g.Header = header
	// Un titre fusionné peut précéder les libellés de colonnes.
	if header == 1 && len(g.Rows) > 2 && len(g.Merges) > 0 && g.Merges[0].Row == 0 && g.Merges[0].Cols == cols && g.Merges[0].Rows == 1 {
		for _, c := range g.Rows[1] {
			if strings.IndexFunc(c.Text, unicode.IsLetter) < 0 {
				return
			}
		}
		g.Header = 2
	}
}

var exponentText = regexp.MustCompile(`^([0-9+*()−–-]{1,4}|e|er|re|ère|è|ème|nd|nde|o|os|st|rd|th)$`)

// Reconstituer le décalage Ts d'un exposant placé par ses coordonnées. Un petit libellé
// au-dessus d'un nombre (« Nb », « Prix HT ») n'en est pas un : sa ligne reste intacte.
func (a *drawing) positionExponents(chars []letter) bool {
	var height float64
	for _, c := range chars {
		height = max(height, c.Height)
	}
	seen := make([]bool, len(chars))
	for i, first := range chars {
		if seen[i] || first.Rise != 0 || first.Height > .9*height {
			continue
		}
		var line []int
		for j := i; j < len(chars) && chars[j].Y-chars[j].Rise-first.Y <= .28*first.Height; j++ {
			a.Charge(1, 0)
			if c := chars[j]; !seen[j] && c.Rise == 0 && math.Abs(c.Height-first.Height) <= .05*first.Height {
				seen[j] = true
				line = append(line, j)
			}
		}
		sort.Slice(line, func(x, y int) bool { return chars[line[x]].X < chars[line[y]].X })
		var parts [][]int
		for k, j := range line {
			if k == 0 || chars[j].X-chars[line[k-1]].End > .3*first.Height {
				parts = append(parts, nil)
			}
			parts[len(parts)-1] = append(parts[len(parts)-1], j)
		}
		if slices.ContainsFunc(parts, func(part []int) bool {
			var text strings.Builder
			for _, j := range part {
				text.WriteString(strings.TrimSpace(chars[j].Text))
			}
			return !exponentText.MatchString(text.String())
		}) {
			continue
		}
		for _, part := range parts {
			c := chars[part[0]]
			var base letter
			for _, b := range chars[i+1:] {
				a.Charge(1, 0)
				dy := b.Y - b.Rise - c.Y
				// Plus haut, c'est une ligne au-dessus, pas un exposant.
				if dy > .65*height {
					break
				}
				if b.Rise == 0 && c.Height <= .9*b.Height && dy > .28*c.Height && dy <= .65*b.Height && b.X < c.X && (base.Height == 0 || b.X > base.X) {
					base = b
				}
			}
			if base.Height == 0 {
				continue
			}
			gap := c.X - base.End
			if gap < -.1*c.Height || gap > .25*base.Height || strings.IndexFunc(base.Text, func(r rune) bool {
				return unicode.IsLetter(r) || unicode.IsDigit(r)
			}) < 0 {
				return false
			}
			for _, j := range part {
				chars[j].Y, chars[j].Rise = base.Y, base.Y-c.Y
			}
		}
	}
	return true
}

func assemble(chars []letter, left, right float64) (Cell, string) {
	var b strings.Builder
	raised := false
	sort.SliceStable(chars, func(i, j int) bool { return chars[i].Y < chars[j].Y })
	lo, hi := right, left
	for len(chars) > 0 {
		first := chars[0]
		end := 1
		for end < len(chars) && chars[end].Y-first.Y <= .28*min(first.Height, chars[end].Height) {
			end++
		}
		line := chars[:end]
		chars = chars[end:]
		if len(chars) > 0 && chars[0].Y-first.Y < .6*min(first.Height, chars[0].Height) {
			return Cell{}, "textes superposés"
		}
		sort.SliceStable(line, func(i, j int) bool { return line[i].X < line[j].X })
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		lecture.LetterSpacing(line)
		var prev letter
		for i, c := range line {
			if i > 0 {
				gap := c.X - prev.End
				eps := min(.5, .2*min(c.End-c.X, prev.End-prev.X))
				dy := math.Abs((c.Y - c.Rise) - (prev.Y - prev.Rise))
				if c.Run != prev.Run && math.Abs(c.X-prev.X) <= eps && dy <= eps && math.Abs(c.End-prev.End) <= eps {
					prev.SpaceAfter = prev.SpaceAfter || c.SpaceAfter
					if c.Text != prev.Text {
						return Cell{}, "textes superposés"
					}
					continue
				}
				// Des lettres comme « To » se rapprochent ; deux textes superposés se recouvrent bien plus.
				if gap < -min(.2*c.Height, .5*min(c.End-c.X, prev.End-prev.X)) {
					return Cell{}, "textes superposés"
				}
				shifted := dy > .1*min(c.Height, prev.Height) || math.Abs(c.Rise-prev.Rise) > .01*min(c.Height, prev.Height)
				raised = raised || shifted
				gap = prev.Gap(c)
				if gap > 1.5*max(c.Height, prev.Height) {
					b.WriteString("  ")
				} else if shifted || c.Spaced || prev.SpaceAfter || gap > .19*min(c.Em, prev.Em) {
					b.WriteByte(' ')
				}
			}
			b.WriteString(c.Text)
			prev = c
			lo = min(lo, c.X)
			hi = max(hi, c.End)
		}
	}
	return Cell{Kind: Text, Text: b.String(), Right: right-hi+1 < lo-left, raised: raised}, ""
}

var (
	yearTitle = regexp.MustCompile(`^\pL{4,}[\pL '’-]* (?:19|20)[0-9]{2}$`)
	// Trois capitales peuvent être le code de n'importe quelle monnaie.
	currency = regexp.MustCompile(`\b[A-Z]{3}\b|(?i:\b(?:euros?|dollars?|francs?|livres?|yens?|eur|usd|cad|chf|gbp)\b)`)
)

// Dans un titre de colonne, le seul chiffre ordinaire est une année après un vrai mot,
// comme dans « Prêts 2026 ». « 2000 EUR » ou « ABC123 » peuvent être des données.
func looksLikeData(s string) bool {
	if strings.IndexFunc(s, unicode.IsLetter) < 0 {
		return s != ""
	}
	return strings.IndexFunc(s, unicode.IsDigit) >= 0 && (!yearTitle.MatchString(s) || currency.MatchString(s))
}

func (t *grid) connect(g grid) bool {
	if t.LastPage+1 != g.FirstPage || len(t.x) != len(g.x) || t.Header == 0 || t.Header != g.Header {
		return false
	}
	for i, v := range t.x {
		if math.Abs(v-g.x[i]) > tol {
			return false
		}
	}
	sameFont := t.headerFont != "" && g.headerFont == t.headerFont
	for row := range g.Header {
		for i, c := range g.Rows[row] {
			if c.Text != t.Rows[row][i].Text || looksLikeData(c.Text) {
				return false
			}
		}
	}
	var j int
	for _, m := range g.Merges {
		if m.Row >= g.Header {
			break
		}
		if m.Row+m.Rows > g.Header || j >= len(t.Merges) || t.Merges[j] != m {
			return false
		}
		j++
	}
	if j < len(t.Merges) && t.Merges[j].Row < g.Header {
		return false
	}
	// La même colonne doit confirmer le libellé sur toutes les pages du relevé.
	proved := sameFont
	var separator byte
	for i, c := range t.columns {
		proved = proved || c.evidence && g.columns[i].evidence
		for _, sep := range [2]byte{c.decimal, g.columns[i].decimal} {
			if sep == 0 {
				continue
			}
			if sep == '?' || separator != 0 && separator != sep {
				return false
			}
			separator = sep
		}
	}
	if !proved {
		return false
	}
	// Une page tardive peut encore employer la police du titre pour des données.
	if !sameFont || g.dataFont != t.dataFont {
		t.keepTitles = true
	}
	for i, c := range g.columns {
		p := &t.columns[i]
		p.evidence = p.evidence && c.evidence
		p.keepText = p.keepText || c.keepText
		p.english = p.english || c.english
		p.slashes = p.slashes || c.slashes
		p.dayFirst = p.dayFirst || c.dayFirst
		if c.decimal != 0 {
			p.decimal = c.decimal
		}
	}
	t.continuations = append(t.continuations, g.Table)
	t.LastPage = g.LastPage
	return true
}

func (t *grid) joinPages() []int {
	var removed []int
	for _, page := range t.continuations {
		skip := 0
		if !t.keepTitles {
			skip = t.Header
			removed = append(removed, page.FirstPage)
		}
		for _, m := range page.Merges {
			if m.Row >= skip {
				m.Row += len(t.Rows) - skip
				t.Merges = append(t.Merges, m)
			}
		}
		t.Rows = append(t.Rows, page.Rows[skip:]...)
	}
	t.continuations = nil
	return removed
}

// Grid garde les coordonnées et l'attribution vérifiée des signes, avant typage des valeurs.
type Grid struct {
	X, Y   []float64
	Owners map[int]int
	Merges []Merge
}

// HasTable utilise les mêmes critères qu'Extract, avant les limites propres à Word.
func HasTable(page *lecture.Drawing) bool {
	grids, _ := tables(page)
	for _, g := range grids {
		if g.reason == "" {
			return true
		}
	}
	return false
}

func Grids(page *lecture.Drawing) (out []Grid, doubt bool) {
	grids, _ := tables(page)
	for _, g := range grids {
		if g.reason != "" || !g.aligned || len(g.x) > 64 {
			doubt = true
			continue
		}
		for i := range g.y {
			g.y[i] += page.Height
		}
		out = append(out, Grid{g.x, g.y, g.owners, g.Merges})
	}
	return
}
