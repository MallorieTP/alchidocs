package lecture

type boundary struct {
	vector
	evenOdd bool
	parent  *boundary
}

// Si le contour reste hors de la boîte, son indice au centre vaut pour toute la boîte.
func (a *Drawing) encloses(s state, b box) bool {
	if !s.rough {
		return true
	}
	for c := s.boundary; c != nil; c = c.parent {
		a.Charge(1+len(c.points), 0)
		if c.overflow || !a.inside(c, b) {
			return false
		}
	}
	return s.boundary != nil
}

func (a *Drawing) inside(c *boundary, b box) bool {
	var first, last point
	index := 0
	center := point{(b.l + b.r) / 2, (b.b + b.t) / 2}
	line := func(p, q point) bool {
		if p == q {
			return true
		}
		e := edge{a: p, b: q}
		if _, ok := clipEdge(e, b); ok {
			return false
		}
		if p.y <= center.y && q.y > center.y && side(e, center) > 0 {
			index++
		}
		if q.y <= center.y && p.y > center.y && side(e, center) < 0 {
			index--
		}
		return true
	}
	mid := func(p, q point) point { return point{(p.x + q.x) / 2, (p.y + q.y) / 2} }
	// La corde remplace l'arc seulement si son enveloppe ne touche pas la boîte.
	var arc func(point, point, point, point, int) bool
	arc = func(p, u, v, q point, depth int) bool {
		a.Charge(1, 0)
		if max(p.x, u.x, v.x, q.x) < b.l || min(p.x, u.x, v.x, q.x) > b.r || max(p.y, u.y, v.y, q.y) < b.b || min(p.y, u.y, v.y, q.y) > b.t {
			return line(p, q)
		}
		if depth == 8 {
			return false
		}
		l, m, r := mid(p, u), mid(u, v), mid(v, q)
		left, right := mid(l, m), mid(m, r)
		t := mid(left, right)
		return arc(p, l, left, t, depth+1) && arc(t, right, r, q, depth+1)
	}
	pt := func(i int) point { return point{c.points[i].X, c.points[i].Y} }
	for i := 0; i < len(c.points); i++ {
		p := pt(i)
		switch c.points[i].Op {
		case 'M':
			if !line(last, first) {
				return false
			}
			first = p
		case 'C':
			if !arc(last, p, pt(i+1), pt(i+2), 0) {
				return false
			}
			i += 2
			p = pt(i)
		default:
			if !line(last, p) {
				return false
			}
		}
		last = p
	}
	return line(last, first) && index != 0 && (!c.evenOdd || index%2 != 0)
}

// Rogner toute la bande d'encre. Une découpe en biseau peut être
// beaucoup plus mince que la plume, ou ne pas toucher son axe.
func (a *Drawing) bevelFill(s state, band box, ink color, alpha float64) {
	b := band.cut(s.clip)
	if b.empty() {
		return
	}
	var points []point
	for _, e := range s.bevel {
		points = append(points, e.a)
	}
	corners := [4]point{{b.l, b.b}, {b.r, b.b}, {b.r, b.t}, {b.l, b.t}}
	for i, p := range corners {
		if len(points) < 3 {
			return
		}
		limit := edge{a: p, b: corners[(i+1)%4]}
		var next []point
		prev := points[len(points)-1]
		u := side(limit, prev)
		for _, q := range points {
			v := side(limit, q)
			if (u < 0) != (v < 0) {
				t := u / (u - v)
				next = append(next, point{prev.x + t*(q.x-prev.x), prev.y + t*(q.y-prev.y)})
			}
			if v >= 0 {
				next = append(next, q)
			}
			prev, u = q, v
		}
		points = next
	}
	if len(points) < 3 {
		return
	}
	var path vector
	path.add('M', points[0])
	path.add('L', points[1:]...)
	path.add('Z', points[0])
	r, _ := outline(nil, points)
	if !r.empty() {
		a.Shapes = append(a.Shapes, Shape{X: r.l, Y: r.t, End: r.r, EndY: r.b, Path: path.points, Band: true, FillAlpha: min(alpha, 1), Color: ink.rgb(), Order: a.order})
	}
}
