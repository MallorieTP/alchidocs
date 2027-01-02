package word

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"alchidocs/internal/lecture"
	"github.com/pdfcpu/pdfcpu/pkg/font"
	"golang.org/x/text/encoding/charmap"
)

type style struct {
	size         int // demi-points
	color        int
	bold, italic bool
}
type run struct {
	style
	text      string
	scale     int
	url, font string
	rise      int
	spacing   int
	gap       float64
	advance   float64 // largeur du morceau dans le PDF
	rtl       bool
	underline bool
}
type line struct {
	x, y, end, size float64
	runs            []run
	tabs            []float64
}

func (p *page) width(s style, text string) float64 {
	face := "Times-Roman"
	switch {
	case s.bold && s.italic:
		face = "Times-BoldItalic"
	case s.bold:
		face = "Times-Bold"
	case s.italic:
		face = "Times-Italic"
	}
	sum := 0
	for _, c := range text {
		if b, ok := charmap.Windows1252.EncodeRune(c); ok {
			if n, e := font.CharWidth(p.ctx, face, rune(b)); e == nil && n > 0 {
				sum += n
				continue
			}
		}
		// Une flèche ou un pictogramme peut déborder du cadratin.
		switch {
		case c >= 0x1f000:
			sum += 2000
		case c >= 0x2190 && c <= 0x2bff:
			sum += 1500
		default:
			sum += 1100
		}
	}
	return float64(sum) * float64(s.size) / 2000
}

func invalid(c rune) bool { return unicode.IsControl(c) || c == 0xfffe || c == 0xffff || c == '\uFFFD' }

// Un exposant a sa propre largeur. L'espace qui le suit appartient
// à la ligne de base et ne doit pas étirer ou comprimer ses lettres.
func (p *page) fragment(l *line, chars []glyph, limit float64) {
	lecture.LetterSpacing(chars)
	start := 0
	for i := 1; i < len(chars); i++ {
		a, b := chars[i-1], chars[i]
		if a.Rise == b.Rise {
			continue
		}
		p.fit(l, chars[start:i], b.X, true)
		if a.SpaceAfter || b.Spaced || a.Gap(b) > .19*min(a.Em, b.Em) {
			base := a
			if a.Rise != 0 {
				base = b
			}
			r := run{style: style{max(2, round(2*base.Height)), base.Color, base.Bold, base.Italic}, text: strings.Repeat(" ", max(1, b.Spaces))}
			r.scale = min(600, max(1, round(100*a.Gap(b)/p.width(r.style, r.text))))
			l.runs = append(l.runs, r)
		}
		start = i
	}
	p.fit(l, chars[start:], limit, false)
}

func (p *page) fit(l *line, chars []glyph, limit float64, adjacent bool) {
	// Quand le PDF émet de droite à gauche, le tri spatial inverse le texte logique.
	for i := 0; i < len(chars); {
		j := i + 1
		if strings.IndexFunc(chars[i].Text, rightToLeft) >= 0 {
			for j < len(chars) && chars[j].Order < chars[j-1].Order && chars[j].URL == chars[i].URL && strings.IndexFunc(chars[j].Text, rightToLeft) >= 0 {
				j++
			}
			for a, b := i, j-1; a < b; a, b = a+1, b-1 {
				chars[a].Text, chars[b].Text = chars[b].Text, chars[a].Text
			}
		}
		i = j
	}
	var text strings.Builder
	start := len(l.runs)
	var current style
	var measured, gaps, tracking, left, end float64
	var targetURL, fontName string
	var spacing int
	rise := round(2 * chars[0].Rise)
	var rtl, justify, underline bool
	for i := 1; i < len(chars); i++ {
		a, b := chars[i-1], chars[i]
		if a.Gap(b)-float64(b.Spaces)*a.Spacing > .36*min(a.Em, b.Em)*float64(max(1, b.Spaces)) {
			justify = true
			break
		}
	}
	flush := func() {
		if text.Len() == 0 {
			return
		}
		value := text.String()
		measured += p.width(current, value)
		l.runs = append(l.runs, run{style: current, text: value, scale: 100, url: targetURL, font: fontName, rise: rise, rtl: rtl, spacing: spacing, underline: underline, advance: end - left})
		text.Reset()
	}
	for i, c := range chars {
		if !(c.Height > 0 && c.Height <= 819) {
			panic(ErrTooBig)
		}
		if c.Bad && c.Text != "" {
			p.warn("découpe ou superposition incertaine")
		}
		if math.Abs(c.EndY-c.Y) > .5 || c.End <= c.X {
			p.warn("orientation du texte non reprise")
		}
		if i > 0 {
			prev := chars[i-1]
			gap := prev.Gap(c)
			tracking += float64(tw(prev.Spacing)) / 20
			if overlap(prev, c) {
				p.warn("textes superposés")
			}
			if c.Spaced || prev.SpaceAfter || gap > .19*min(c.Em, prev.Em) {
				spaces := strings.Repeat(" ", max(1, c.Spaces))
				if justify && gap > 0 || targetURL != c.URL {
					flush()
					r := run{style: current, text: spaces, scale: 100, advance: gap}
					if targetURL == c.URL {
						r.url = targetURL
						r.underline = underline && c.Underline
					}
					if justify && gap > 0 {
						r.gap = gap
						gaps += gap
					} else {
						w := p.width(current, spaces)
						measured += w
					}
					l.runs = append(l.runs, r)
				} else {
					tracking += float64(len(spaces)*spacing) / 20
					text.WriteString(spaces)
					end = c.X
				}
			}
		}
		st := style{max(2, round(2*c.Height)), c.Color, c.Bold, c.Italic}
		name := ""
		isRTL := false
		for _, r := range c.Text {
			switch {
			case rightToLeft(r):
				isRTL = true
				p.warn("écriture de droite à gauche à vérifier")
			case r >= 0x1f000:
				name = "Segoe UI Emoji"
			case r >= 0x2190 && r <= 0x2bff:
				name = "Segoe UI Symbol"
			}
		}
		if c.Height < 1 {
			p.warn("corps inférieur à un point")
		}
		if underline != c.Underline || spacing != tw(c.Spacing) || st != current || targetURL != c.URL || name != fontName || rtl != isRTL {
			flush()
			current = st
			underline = c.Underline
			spacing = tw(c.Spacing)
			targetURL = c.URL
			fontName = name
			rtl = isRTL
		}
		v := c.Text
		if v == "" || strings.IndexFunc(v, invalid) >= 0 {
			p.unknown()
			if v == "" {
				v = "□"
			} else {
				v = strings.Map(func(r rune) rune {
					if invalid(r) {
						return '□'
					}
					return r
				}, v)
			}
		}
		if text.Len() == 0 {
			left = c.X
		}
		end = c.End + c.Spacing
		text.WriteString(v)
	}
	flush()
	if p.pptx != nil {
		// Sans retour automatique, chaque morceau garde sa largeur et son corps.
		return
	}
	x := chars[0].X
	room := limit - x
	margin := max(1, .04*room)
	if justify || adjacent {
		margin = 0
	}
	target := min(chars[len(chars)-1].End-x, room-margin)
	target -= gaps + tracking
	if target <= 0 || measured <= 0 {
		p.warn("largeur de texte incertaine")
		target = max(.5, room*.9-gaps-tracking)
	}
	ratio := target / measured
	sizeRatio := min(1, max(.85, ratio))
	if chars[0].Rise != 0 {
		sizeRatio = 1
	}
	measured = 0
	for i := start; i < len(l.runs); i++ {
		r := &l.runs[i]
		if r.gap > 0 {
			continue
		}
		r.size = max(int(math.Ceil(.85*float64(r.size))), round(float64(r.size)*sizeRatio))
		w := p.width(r.style, r.text)
		measured += w
	}
	scale := int(math.Floor(100*target/measured + .00001))
	if scale < 1 || scale > 600 {
		p.warn("largeur de texte incertaine")
		scale = min(600, max(1, scale))
	}
	for i := start; i < len(l.runs); i++ {
		r := &l.runs[i]
		r.scale = scale
		if r.gap > 0 {
			// Répartir aussi le reliquat de l'arrondi du facteur des mots.
			w := p.width(r.style, r.text)
			r.scale = round(100 * r.gap * (1 + (target-measured*float64(scale)/100)/gaps) / w)
			if r.scale < 1 || r.scale > 600 {
				p.warn("espacement à vérifier")
				r.scale = max(1, min(600, r.scale))
			}
		}
	}
}

type glyph = lecture.Glyph

// Certains PDF déplacent le petit texte avec Tm ou Td au lieu de Ts.
// Chercher un voisin sur l'un des deux bords de la suite, jamais au milieu.
func (p *page) scripts(chars []glyph) {
	if len(chars) < 2 {
		return
	}
	lo, hi := chars[0].Height, chars[0].Height
	for _, c := range chars {
		lo, hi = min(lo, c.Height), max(hi, c.Height)
	}
	if lo == hi {
		return
	}
	sort.SliceStable(chars, func(i, j int) bool { return chars[i].Run < chars[j].Run })
	// Un producteur peut repositionner chaque lettre du petit texte.
	for i := 1; i < len(chars); i++ {
		a, b := chars[i-1], &chars[i]
		if a.Height < hi && a.Height == b.Height && a.Y == b.Y && a.Rise == b.Rise &&
			!a.SpaceAfter && !b.Spaced && math.Abs(a.End-b.X) <= .18*b.Height && !p.divider(a, *b) {
			b.Run = a.Run
		}
	}
	var spans []glyph
	for _, c := range chars {
		if len(spans) > 0 && spans[len(spans)-1].Run == c.Run {
			last := &spans[len(spans)-1]
			last.X = min(last.X, c.X)
			last.End = max(last.End, c.End)
			last.Height = max(last.Height, c.Height)
		} else {
			spans = append(spans, c)
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].Y < spans[j].Y })
	offsets := map[int]float64{}
	for _, s := range spans {
		if s.Rise != 0 || s.Height >= hi {
			continue
		}
		i := sort.Search(len(spans), func(i int) bool { return spans[i].Y >= s.Y-hi/2 })
		for _, base := range spans[i:] {
			if base.Y > s.Y+hi/2 {
				break
			}
			p.Charge(1, 0)
			dy := base.Y - s.Y
			if base.Rise != 0 || base.Height <= s.Height || math.Abs(dy) < .25 || math.Abs(dy) > base.Height/2 {
				continue
			}
			a, b := base, s
			if s.X < base.X {
				a, b = s, base
			}
			if math.Abs(b.X-a.End) > .18*s.Height || p.divider(a, b) {
				continue
			}
			if prior, ok := offsets[s.Run]; ok && math.Abs(prior-dy) > .25 {
				delete(offsets, s.Run)
				p.warn("position de l’exposant ou de l’indice incertaine")
				break
			}
			offsets[s.Run] = dy
		}
	}
	for i, c := range chars {
		if v, ok := offsets[c.Run]; ok && c.Rise == 0 {
			chars[i].Rise = v
		}
	}
}

func rows(chars []glyph) [][]glyph {
	for i := range chars {
		chars[i].Y += chars[i].Rise
		chars[i].EndY += chars[i].Rise
	}
	sort.SliceStable(chars, func(i, j int) bool { return chars[i].Y < chars[j].Y })
	var result [][]glyph
	for len(chars) > 0 {
		first := chars[0]
		n := 1
		for n < len(chars) && chars[n].Y-first.Y <= min(1.5, .18*min(first.Height, chars[n].Height)) {
			n++
		}
		row := chars[:n]
		sort.SliceStable(row, func(i, j int) bool { return row[i].X < row[j].X })
		result = append(result, row)
		chars = chars[n:]
	}
	return result
}

func overlap(a, b glyph) bool {
	return b.X-a.End < -min(.22*b.Height, .5*min(b.End-b.X, a.End-a.X))
}

// Deux nombres superposés ne doivent pas devenir un seul nombre.
func (p *page) separateRuns(rr [][]glyph) [][]glyph {
	var out [][]glyph
	for _, row := range rr {
		conflict := false
		for i := 1; i < len(row); i++ {
			if row[i].Run != row[i-1].Run && overlap(row[i-1], row[i]) {
				conflict = true
				break
			}
		}
		if !conflict {
			out = append(out, row)
			continue
		}
		p.warn("textes superposés")
		indices := map[int]int{}
		for _, c := range row {
			i, ok := indices[c.Run]
			if !ok {
				i = len(out)
				indices[c.Run] = i
				out = append(out, nil)
			}
			out[i] = append(out[i], c)
		}
	}
	return out
}

func separate(a, b glyph) bool { return a.Bullet || a.Gap(b) > max(6, 1.3*min(a.Height, b.Height)) }

// Même sans grille exploitable, le filet délimite les deux valeurs.
func (p *page) divider(a, b glyph) bool {
	i := sort.Search(len(p.vertical), func(i int) bool { return p.vertical[i].X >= a.End-1e-5 })
	for ; i < len(p.vertical) && p.vertical[i].X <= b.X+1e-5; i++ {
		p.Charge(1, 0)
		s := p.vertical[i]
		if min(s.Y, s.EndY) < a.Y && max(s.Y, s.EndY) > a.Y-.75*a.Height {
			return true
		}
	}
	return false
}

func (p *page) lines(rr [][]glyph, right float64) []line {
	return p.layoutLines(rr, right, false)
}

// Mesurer les mêmes tabulations avant de compter et d'écrire les lignes.
func (p *page) layoutLines(rr [][]glyph, right float64, measure bool) []line {
	out := make([]line, 0, len(rr))
	for _, row := range rr {
		p.Charge(len(row), 0)
		if !measure && p.cellNumbers == nil {
			p.result.Lines++
			p.number++
		} else if !measure {
			p.number = p.cellNumbers[row[0].Order]
		}
		l := line{x: row[0].X, y: row[0].Y, end: row[len(row)-1].End}
		start := 0
		for i, c := range row {
			l.size = max(l.size, c.Height)
			if i > 0 && (separate(row[i-1], c) || p.divider(row[i-1], c)) {
				l.tabs = append(l.tabs, c.X)
				if !measure {
					p.fragment(&l, row[start:i], c.X)
					l.runs = append(l.runs, run{})
				}
				start = i
			}
		}
		if !measure {
			p.fragment(&l, row[start:], right)
		}
		out = append(out, l)
	}
	return out
}

// Une colonne commence à une abscisse stable et contient plusieurs lignes de texte.
// Les courtes valeurs alignées d'un formulaire restent sur la ligne de leur libellé.
func (p *page) columns(rr [][]glyph) (left, right [][]glyph, split float64) {
	counts := map[int]int{}
	best := 1
	for _, row := range rr {
		for i, c := range row {
			if c.X < p.Width*.34 || c.X > p.Width*.72 || i != 0 && !separate(row[i-1], c) {
				continue
			}
			n := i + 1
			for n < len(row) && !separate(row[n-1], row[n]) {
				n++
			}
			if row[n-1].End-c.X < p.Width*.13 {
				continue
			}
			key := round(c.X)
			counts[key]++
			if counts[key] > best {
				best = counts[key]
				split = c.X
			}
		}
	}
	if split == 0 {
		return nil, nil, 0
	}
	for _, row := range rr {
		i := sort.Search(len(row), func(i int) bool { return row[i].X >= split-1 })
		if i > 0 && row[i-1].End > split-3 {
			continue
		}
		if i > 0 {
			left = append(left, row[:i])
		}
		if i < len(row) {
			right = append(right, row[i:])
		}
	}
	if len(left) < 2 || len(right) < 2 || left[len(left)-1][0].Y < right[0][0].Y || right[len(right)-1][0].Y < left[0][0].Y {
		return nil, nil, 0
	}
	return
}

func rightToLeft(r rune) bool {
	return unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana)
}
