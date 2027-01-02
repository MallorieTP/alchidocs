package lecture

import (
	"math"
	"strings"
)

// Une cubique commence par C, suivi des deux autres points.
type PathPoint struct {
	Op   byte
	X, Y float64
}

type vector struct {
	points   []PathPoint
	overflow bool
}

func (v *vector) add(op byte, ps ...point) {
	if len(v.points)+len(ps) > 4096 {
		v.overflow = true
		return
	}
	for _, p := range ps {
		v.points = append(v.points, PathPoint{op, p.x, p.y})
		op = 0
	}
}

func (a *Drawing) vector(s state, op string, v vector, path []edge, bends []point, starts []int) {
	fill := strings.ContainsAny(op, "fFBb") && s.alpha[0] > 0
	stroke := strings.ContainsAny(op, "SsBb") && s.alpha[1] > 0
	if !fill && !stroke || len(path)+len(bends) == 0 {
		return
	}
	if v.overflow {
		a.warn("dessin non repris : trop de points")
		return
	}
	if s.uncertain() || fill && s.fill == unknown || stroke && s.stroke == unknown || len(starts) == 0 {
		a.warn("dessin non repris")
		return
	}
	b, rect := outline(path, bends)
	rect = rect && len(starts) == 1
	width := s.width * max(math.Hypot(s.cm[0], s.cm[1]), math.Hypot(s.cm[2], s.cm[3]))
	if width == 0 {
		width = .05
	}
	if len(bends) == 0 && (!fill || rect) && (rect || len(path) == 1 || len(starts) > 1) {
		if fill {
			r := b.cut(s.clip)
			if !r.empty() {
				if len(s.bevel) > 0 {
					a.bevelFill(s, r, s.fill, s.alpha[0])
				} else if !a.encloses(s, r) {
					a.clippedLine(s, r, s.fill)
				} else {
					a.Shapes = append(a.Shapes, Shape{X: r.l, Y: r.t, End: r.r, EndY: r.b, Order: a.order, Color: s.fill.rgb(), FillAlpha: min(1, s.alpha[0])})
				}
			}
		}
		if stroke {
			for _, e := range path {
				dx, dy := e.b.x-e.a.x, e.b.y-e.a.y
				w := width
				if s.width > 0 {
					// Projeter la plume transformée sur la normale du trait.
					w = max(1.0/12700, s.width*math.Hypot(s.cm[0]*dy-s.cm[1]*dx, s.cm[2]*dy-s.cm[3]*dx)/math.Hypot(dx, dy))
				}
				if len(s.bevel) > 0 && (dx == 0 || dy == 0) {
					band := bounds(e.a, e.b)
					if dx == 0 {
						band.l -= w / 2
						band.r += w / 2
					} else {
						band.b -= w / 2
						band.t += w / 2
					}
					if dx == 0 && (band.l < s.clip.l || band.r > s.clip.r) || dy == 0 && (band.b < s.clip.b || band.t > s.clip.t) {
						a.bevelFill(s, band, s.stroke, s.alpha[1])
						continue
					}
				}
				q, ok := clipEdge(e, s.clip)
				if !ok {
					continue
				}
				if s.rough && !a.encloses(s, bounds(q.a, q.b)) {
					original := q
					if q, ok = clipBevel(q, s.bevel); !ok {
						if dy == 0 {
							r := bounds(original.a, original.b)
							r.b -= w / 2
							r.t += w / 2
							a.clippedLine(s, r, s.stroke)
						} else {
							a.warn("dessin non repris : découpe")
						}
						continue
					}
				}
				if q.a != q.b {
					a.Shapes = append(a.Shapes, Shape{X: q.a.x, Y: q.a.y, End: q.b.x, EndY: q.b.y, Width: w, StrokeAlpha: min(1, s.alpha[1]), Color: s.stroke.rgb(), Order: a.order})
				}
			}
		}
		return
	}
	sh := Shape{X: b.l, Y: b.t, End: b.r, EndY: b.b, Order: a.order, Path: v.points}
	if fill {
		sh.Color = s.fill.rgb()
		sh.FillAlpha = min(1, s.alpha[0])
	}
	if stroke {
		sh.Stroke = s.stroke.rgb()
		sh.StrokeAlpha = min(1, s.alpha[1])
		sh.Width = width
		w := width / 2
		b = box{b.l - w, b.b - w, b.r + w, b.t + w}
	}
	if b.cut(s.clip).empty() {
		return
	}
	if !a.encloses(s, b) || b.cut(s.clip) != b {
		a.warn("dessin non repris : découpe")
		return
	}
	if len(starts) > 1 && strings.HasSuffix(op, "*") {
		a.warn("remplissage pair-impair à vérifier")
	}
	a.Shapes = append(a.Shapes, sh)
}

// Vérifier les extrémités et les milieux des arcs, pas seulement la boîte carrée.
func roundDot(s Shape) bool {
	d := s.End - s.X
	if s.FillAlpha != 1 || s.Width != 0 || d < 1 || d > 9 || math.Abs(s.Y-s.EndY-d) > .08*d || len(s.Path) < 7 || s.Path[0].Op != 'M' {
		return false
	}
	cx, cy := s.X+d/2, (s.Y+s.EndY)/2
	onCircle := func(x, y float64) bool { return math.Abs(math.Hypot(x-cx, y-cy)-d/2) < .04*d }
	first := s.Path[0]
	if !onCircle(first.X, first.Y) {
		return false
	}
	prev := first
	for i := 1; i < len(s.Path); {
		if i == len(s.Path)-1 && s.Path[i].Op == 'Z' {
			break
		}
		if s.Path[i].Op != 'C' {
			return false
		}
		a, b, c := s.Path[i], s.Path[i+1], s.Path[i+2]
		if !onCircle(c.X, c.Y) || !onCircle((prev.X+3*a.X+3*b.X+c.X)/8, (prev.Y+3*a.Y+3*b.Y+c.Y)/8) {
			return false
		}
		prev = c
		i += 3
	}
	return math.Hypot(first.X-prev.X, first.Y-prev.Y) < .02*d
}

func (a *Drawing) bullets() {
	keep := a.Shapes[:0]
	for _, s := range a.Shapes {
		if roundDot(s) && a.bullet(s) {
			continue
		}
		keep = append(keep, s)
	}
	a.Shapes = keep
}

func (a *Drawing) bullet(s Shape) bool {
	a.Charge(len(a.letters), 0)
	var next letter
	for _, c := range a.letters {
		gap := c.a.x - s.End
		if c.b.x <= c.a.x || math.Abs(c.b.y-c.a.y) > .01 || math.Abs((s.Y+s.EndY)/2-c.a.y-.35*c.h) > .21*c.h {
			continue
		}
		if c.a.x < s.End && c.b.x > s.X-2*c.h {
			return false
		}
		if gap >= .15*c.h && gap <= 2*c.h && (next.h == 0 || gap < next.a.x-s.End) {
			next = c
		}
	}
	d := s.End - s.X
	if next.h == 0 || d > .65*next.h || d < .14*next.h {
		return false
	}
	h := min(next.h, d/.35)
	y := next.a.y
	a.runLengths = append(a.runLengths, 1)
	a.letters = append(a.letters, letter{a: point{s.X, y}, b: point{s.End, y}, up: point{s.X, y + h}, h: h, em: h, text: "•", order: s.Order, run: len(a.runLengths) - 1, ink: color{float64(s.Color>>16) / 255, float64(s.Color>>8&255) / 255, float64(s.Color&255) / 255}, bullet: true})
	return true
}
