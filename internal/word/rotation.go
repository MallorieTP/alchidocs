package word

import (
	"math"
	"sort"

	"alchidocs/internal/lecture"
)

type turnedLine struct {
	line
	order, q int
}

// Appliquer au texte et aux filets le même changement de repère.
func (p *page) orient(x, y float64, q int) (float64, float64) {
	switch q {
	case 1:
		return y, p.Width - x
	case 2:
		return p.Width - x, p.Height - y
	case 3:
		return p.Height - y, x
	}
	return x, y
}

func (p *page) dividers(segments []lecture.Segment, q int) {
	p.vertical = p.vertical[:0]
	for _, s := range segments {
		s.X, s.Y = p.orient(s.X, s.Y, q)
		s.End, s.EndY = p.orient(s.End, s.EndY, q)
		if math.Abs(s.X-s.End) < .01 && s.Y != s.EndY {
			p.vertical = append(p.vertical, s)
		}
	}
	sort.Slice(p.vertical, func(i, j int) bool { return p.vertical[i].X < p.vertical[j].X })
}

// Ramener chaque orientation dans un repère horizontal avant de grouper les lignes.
func (p *page) rotated(chars []glyph, segments []lecture.Segment) ([]glyph, []turnedLine) {
	var turned []turnedLine
	var groups [4][]glyph
	for _, c := range chars {
		dx, dy := c.End-c.X, c.EndY-c.Y
		if math.Abs(dx) > 1e-5 && math.Abs(dy) > 1e-5 {
			p.warn("orientation du texte non reprise")
			continue
		}
		q := 0
		switch {
		case dy > 1e-5:
			q = 1
		case dx < 0:
			q = 2
		case dy < -1e-5:
			q = 3
		}
		c.X, c.Y = p.orient(c.X, c.Y, q)
		c.End, c.EndY = p.orient(c.End, c.EndY, q)
		groups[q] = append(groups[q], c)
	}
	for q := 1; q <= 3; q++ {
		if len(groups[q]) == 0 {
			continue
		}
		p.dividers(segments, q)
		limit := p.Height
		if q == 2 {
			limit = p.Width
		}
		p.scripts(groups[q])
		rr := p.separateRuns(rows(groups[q]))
		for i, l := range p.lines(rr, limit) {
			first, last := rr[i][0].Order, rr[i][0].Order
			for _, c := range rr[i] {
				first, last = min(first, c.Order), max(last, c.Order)
			}
			// Une ligne réunie ne peut plus entourer un objet intercalé.
			if last-first+1 > len(rr[i]) {
				p.warn("ordre des superpositions incertain")
			}
			turned = append(turned, turnedLine{l, first, q})
		}
	}
	sort.SliceStable(turned, func(i, j int) bool { return turned[i].order < turned[j].order })
	return groups[0], turned
}
func (p *page) unorient(x, y float64, q int) (float64, float64) {
	switch q {
	case 1:
		return p.Width - y, x
	case 2:
		return p.Width - x, p.Height - y
	case 3:
		return y, p.Height - x
	}
	return x, y
}

// Le cadre tourné occupe le premier plan dans les trois formats.
func (p *page) turnedBox(l turnedLine) lecture.Shape {
	h := 1.13 * l.size
	x, y := p.unorient(l.x, l.y-.8*h, l.q)
	u, v := p.unorient(l.end+2, l.y+.2*h, l.q)
	return lecture.Shape{X: min(x, u), End: max(x, u), Y: p.Height - min(y, v), EndY: p.Height - max(y, v), Order: l.order}
}

func (p *page) turn(l turnedLine) {
	if p.pptx != nil {
		p.body, p.pptx.front = p.pptx.front, p.body
		p.slideText([]line{l.line}, 1.13*l.size, l.q)
		p.body, p.pptx.front = p.pptx.front, p.body
		return
	}
	q := l.q
	w, h := max(1, l.end-l.x+2), 1.13*l.size
	x, y := p.unorient(l.x+w/2, l.y-.3*h, q)
	cx, cy := round(12700*w), max(1, round(12700*h))
	p.id++
	if p.odt != nil {
		p.odtTurn(l, x, y, w, h)
		return
	}
	p.anchor(round(12700*(x-w/2)), round(12700*(y-h/2)), cx, cy, false, true)
	p.print(shapeStart+`<a:xfrm rot="%d"><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln><a:noFill/></a:ln></wps:spPr><wps:txbx><w:txbxContent><w:p><w:pPr>`, q*5400000, cx, cy)
	if len(l.tabs) > 0 {
		p.print("<w:tabs>")
		for _, t := range l.tabs {
			p.print(`<w:tab w:val="left" w:pos="%d"/>`, tw(t-l.x))
		}
		p.print("</w:tabs>")
	}
	p.print(`<w:spacing w:before="0" w:after="0" w:line="%d" w:lineRule="exact"/></w:pPr>`, max(1, tw(h)))
	for _, r := range l.runs {
		p.run(r)
	}
	p.print(`</w:p></w:txbxContent></wps:txbx><wps:bodyPr wrap="none" lIns="0" tIns="0" rIns="0" bIns="0" anchor="t"><a:noAutofit/></wps:bodyPr>` + shapeEnd)
}
