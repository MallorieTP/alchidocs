package word

import (
	"math"
	"sort"

	"alchidocs/internal/lecture"
	"alchidocs/internal/tableau"
)

// Même tolérance que tableau.borders, en points. Les aplats, eux, doivent
// coïncider avec les cases, aux seuls arrondis de calcul près.
const gridTolerance = 1.5

type border struct {
	band        *lecture.Shape
	pieces      []piece
	conflict    bool
	width       float64 // points avant arrondi
	size, color int     // huitièmes de point, -1 à l'intérieur d'une fusion
}

type piece struct {
	lo, hi, width float64
	color         int
}

// L'ordre de dessin n'est pas forcément l'ordre le long du côté.
func (b border) covered(start, end float64) bool {
	if b.conflict {
		return false
	}
	if len(b.pieces) == 0 {
		return true
	}
	sort.Slice(b.pieces, func(i, j int) bool { return b.pieces[i].lo < b.pieces[j].lo })
	for _, p := range b.pieces {
		if p.lo > start+1e-5 || p.color != b.color || math.Abs(p.width-b.pieces[0].width) > 1e-5 {
			return false
		}
		start = max(start, p.hi)
	}
	return start >= end-1e-5
}

// Un seul emplacement par côté commun, y compris au pied et à droite.
type tablePaint [][]cellInk

type cellInk struct {
	top, left border
	fill      int // RVB + 1 pour distinguer le noir de l'absence de fond
}

func newTablePaint(g tableau.Grid) tablePaint {
	paint := make(tablePaint, len(g.Y))
	for i := range paint {
		paint[i] = make([]cellInk, len(g.X))
	}
	for _, m := range g.Merges {
		for y := m.Row; y < m.Row+m.Rows; y++ {
			for x := m.Col; x < m.Col+m.Cols; x++ {
				if x > m.Col {
					paint[y][x].left.size = -1
				}
				if y > m.Row {
					paint[y][x].top.size = -1
				}
			}
		}
	}
	return paint
}

func gridIndex(axis []float64, v, tolerance float64) int {
	i := sort.SearchFloat64s(axis, v)
	if i > 0 && (i == len(axis) || v-axis[i-1] < axis[i]-v) {
		i--
	}
	if math.Abs(axis[i]-v) > tolerance {
		return -1
	}
	return i
}

// Un côté de case fusionnée n'accepte qu'une encre. En cas de conflit,
// conserver les dessins de la grille entière dans leur ordre d'origine.
func (t tableLayout) uniformBorders(odt bool) bool {
	for y, row := range t.paint {
		for x, c := range row {
			if x+1 < len(row) && !c.top.covered(t.grid.X[x], t.grid.X[x+1]) || y+1 < len(t.paint) && !c.left.covered(t.grid.Y[y], t.grid.Y[y+1]) {
				return false
			}
		}
	}
	for _, m := range t.grid.Merges {
		// L'ODT décrit chaque côté une seule fois. Le DOCX garde une
		// bordure par rangée, sauf si l'arrondi efface la différence.
		for _, x := range []int{m.Col, m.Col + m.Cols} {
			for y := m.Row + 1; y < m.Row+m.Rows; y++ {
				a, b := t.paint[y-1][x].left, t.paint[y][x].left
				if odt && (a.color != b.color || a.size != b.size) {
					return false
				}
				if (odt || a.size == b.size) && math.Abs(a.width-b.width) > 1e-5 {
					return false
				}
			}
		}
		for _, y := range []int{m.Row, m.Row + m.Rows} {
			for x := m.Col + 1; x < m.Col+m.Cols; x++ {
				a, b := t.paint[y][x].top, t.paint[y][m.Col].top
				if a.size != b.size || a.color != b.color {
					return false
				}
			}
		}
	}
	return true
}

func (p *page) shade(t tableLayout, s lecture.Shape, later []int) bool {
	const epsilon = 1e-5
	x, u := gridIndex(t.grid.X, s.X, epsilon), gridIndex(t.grid.X, s.End, epsilon)
	y, v := gridIndex(t.grid.Y, p.Height-s.Y, epsilon), gridIndex(t.grid.Y, p.Height-s.EndY, epsilon)
	if x < 0 || y < 0 || u <= x || v <= y {
		return false
	}
	// Un ombrage Word masquerait les dessins ancrés derrière le texte.
	for _, k := range later {
		p.Charge(1, 0)
		d := p.Shapes[k]
		if max(d.X, d.End) > s.X && min(d.X, d.End) < s.End &&
			max(d.Y, d.EndY) > s.EndY && min(d.Y, d.EndY) < s.Y {
			return false
		}
	}
	p.Charge(u-x+v-y, 0)
	for i := x; i < u; i++ {
		if t.paint[y][i].top.size < 0 || t.paint[v][i].top.size < 0 {
			return false
		}
	}
	for j := y; j < v; j++ {
		if t.paint[j][x].left.size < 0 || t.paint[j][u].left.size < 0 {
			return false
		}
	}
	p.Charge((u-x)*(v-y), 0)
	for j := y; j < v; j++ {
		for i := x; i < u; i++ {
			if t.paint[j][i].fill == 0 {
				t.paint[j][i].fill = s.Color + 1
			}
		}
	}
	return true
}

func (p *page) tableShape(t tableLayout, s lecture.Shape, later []int) bool {
	if s.Data != nil || s.Path != nil && !s.Band {
		return false
	}
	var band *lecture.Shape
	if s.Width == 0 && s.FillAlpha == 1 {
		if !s.Band && p.shade(t, s, later) {
			return true
		}
		// La lecture reconnaît aussi les rectangles minces comme filets.
		w, h := s.End-s.X, s.Y-s.EndY
		if min(w, h) > 3 || s.Color == 0xffffff {
			return false
		}
		original := s
		band = &original
		s.Width = min(w, h)
		if w < h {
			s.X, s.End = s.X+w/2, s.X+w/2
		} else {
			s.Y, s.EndY = s.Y-h/2, s.Y-h/2
		}
	} else if s.StrokeAlpha != 1 {
		return false
	}
	// Garder en dessin les épaisseurs hors des limites de Word.
	if s.Width < .25-1e-5 || s.Width > 12 {
		return false
	}
	axis, cross := t.grid.Y, t.grid.X
	at, end := p.Height-s.Y, p.Height-s.EndY
	lo, hi := s.X, s.End
	vertical := math.Abs(lo-hi) < math.Abs(at-end)
	if vertical {
		axis, cross = cross, axis
		at, end, lo, hi = lo, hi, at, end
	}
	i := gridIndex(axis, (at+end)/2, gridTolerance)
	if i < 0 || math.Abs(at-end) > .6 || math.Abs(at-axis[i]) > gridTolerance || math.Abs(end-axis[i]) > gridTolerance {
		return false
	}
	lo, hi = min(lo, hi), max(lo, hi)
	if lo < cross[0]-gridTolerance || hi > cross[len(cross)-1]+gridTolerance {
		return false
	}
	// Un côté peut être composé de plusieurs morceaux.
	first := sort.Search(len(cross), func(k int) bool { return cross[k] > lo+gridTolerance }) - 1
	last := sort.SearchFloat64s(cross, hi-gridTolerance)
	if first < 0 || last >= len(cross) || last <= first {
		return false
	}
	edge := func(k int) *border {
		if vertical {
			return &t.paint[k][i].left
		}
		return &t.paint[i][k].top
	}
	p.Charge(last-first, 0)
	for k := first; k < last; k++ {
		if edge(k).size < 0 {
			return false
		}
	}
	// Seul un passage complet peut remplacer à lui seul les précédents.
	for k := first; k < last; k++ {
		b := edge(k)
		if b.size == 0 {
			*b = border{width: s.Width, size: round(8 * s.Width), color: s.Color, band: band}
			if lo > cross[k]+1e-5 || hi < cross[k+1]-1e-5 {
				b.pieces = []piece{{lo, hi, s.Width, s.Color}}
			}
		} else if len(b.pieces) > 0 {
			b.pieces = append(b.pieces, piece{lo, hi, s.Width, s.Color})
		} else if band != nil && b.band != nil {
			// Les demi-filets se touchent sur toute leur longueur, sans se recouvrir.
			a, c := b.band, band
			close := func(x, y float64) bool { return math.Abs(x-y) < 1e-5 }
			if vertical && close(a.Y, c.Y) && close(a.EndY, c.EndY) && (close(a.X, c.End) || close(a.End, c.X)) {
				b.conflict = b.color != s.Color || !close(a.End-a.X, s.Width)
				b.width = a.End - a.X + s.Width
				b.size = round(8 * b.width)
				b.band = nil
			} else if !vertical && close(a.X, c.X) && close(a.End, c.End) && (close(a.Y, c.EndY) || close(a.EndY, c.Y)) {
				b.conflict = b.color != s.Color || !close(a.Y-a.EndY, s.Width)
				b.width = a.Y - a.EndY + s.Width
				b.size = round(8 * b.width)
				b.band = nil
			}
		}
	}
	return true
}

func (p *page) cellPaint(paint tablePaint, x, next, y int) {
	if paint == nil {
		return
	}
	c := paint[y][x]
	bottom := paint[y+1][x].top
	right := paint[y][next].left
	if c.top.size > 0 || c.left.size > 0 || bottom.size > 0 || right.size > 0 {
		p.body.WriteString("<w:tcBorders>")
		write := func(name string, b border) {
			if b.size > 0 {
				p.print(`<w:%s w:val="single" w:sz="%d" w:color="%06X"/>`, name, b.size, b.color)
			}
		}
		write("top", c.top)
		write("left", c.left)
		write("bottom", bottom)
		write("right", right)
		p.body.WriteString("</w:tcBorders>")
	}
	if c.fill != 0 {
		p.print(`<w:shd w:val="clear" w:fill="%06X"/>`, c.fill-1)
	}
}

// Word partage les bordures intérieures entre les deux rangées.
func (t tableLayout) halfBorders() []int {
	half := make([]int, len(t.grid.Y))
	for y, row := range t.paint {
		for _, c := range row {
			half[y] = max(half[y], round(1.25*float64(c.top.size)))
		}
	}
	return half
}
