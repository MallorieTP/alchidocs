package word

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"

	"alchidocs/internal/lecture"
)

// Le fond reste écrit, même quand il est le seul dessin de la page.
func (p *page) whiteBackgroundOnly() bool {
	for _, s := range p.Shapes {
		if s.Path != nil || s.Data != nil || s.Width != 0 || s.Color != 0xffffff ||
			s.X > 0 || s.Y < p.Height || s.End < p.Width || s.EndY > 0 {
			return false
		}
	}
	return len(p.Shapes) > 0
}

// Deux traits opaques consécutifs peuvent partager le même dessin.
func joinLines(a *lecture.Shape, b lecture.Shape) bool {
	if a.Path != nil || b.Path != nil || a.Width == 0 || a.Width != b.Width || a.Color != b.Color ||
		a.StrokeAlpha != 1 || b.StrokeAlpha != 1 {
		return false
	}
	dx, dy := a.End-a.X, a.EndY-a.Y
	if (b.X-a.X)*dy != (b.Y-a.Y)*dx || (b.End-a.X)*dy != (b.EndY-a.Y)*dx {
		return false
	}
	// Projeter sur l'axe du premier trait, quel que soit le sens du second.
	start, end := (b.X-a.X)*dx+(b.Y-a.Y)*dy, (b.End-a.X)*dx+(b.EndY-a.Y)*dy
	if start > end {
		start, end = end, start
		b.X, b.Y, b.End, b.EndY = b.End, b.EndY, b.X, b.Y
	}
	length := dx*dx + dy*dy
	if end < 0 || start > length {
		return false
	}
	if start < 0 {
		a.X, a.Y = b.X, b.Y
	}
	if end > length {
		a.End, a.EndY = b.End, b.EndY
	}
	return true
}

func (p *page) collectShapes(tables []tableLayout, turned []turnedLine) {
	// Remonter les plans pour savoir ce qui reste visible sur chaque fond.
	owner := make([]int, len(p.Shapes)) // 0 hors tableau, -1 dessin à conserver
	var later []int
	for i := len(p.Shapes) - 1; i >= 0 && len(tables) > 0; i-- {
		s := p.Shapes[i]
		for j, t := range tables {
			p.Charge(1, 0)
			x, y := t.grid.X, t.grid.Y
			if max(s.X, s.End) < x[0]-gridTolerance || min(s.X, s.End) > x[len(x)-1]+gridTolerance ||
				p.Height-min(s.Y, s.EndY) < y[0]-gridTolerance || p.Height-max(s.Y, s.EndY) > y[len(y)-1]+gridTolerance {
				continue
			}
			owner[i] = -1
			if p.tableShape(t, s, later) {
				owner[i] = j + 1
				break
			}
		}
		if owner[i] <= 0 {
			later = append(later, i)
		}
	}
	for i, t := range tables {
		if !t.uniformBorders(p.odt != nil || p.pptx != nil) {
			tables[i].paint = nil
			continue
		}
		// Un fond absorbé dans une case ne pourrait plus couvrir un texte tourné.
		x, y := t.grid.X, t.grid.Y
		for _, l := range turned {
			p.Charge(1, 0)
			b := p.turnedBox(l)
			if b.End >= x[0] && b.X <= x[len(x)-1] && p.Height-b.EndY >= y[0] && p.Height-b.Y <= y[len(y)-1] {
				tables[i].paint = nil
				break
			}
		}
	}
	n := len(p.Shapes)
	stop := n
	for i := n - 1; i >= 0; i-- {
		s := p.Shapes[i]
		if owner[i] == 0 {
			// Même sans dessin, un signe intercalé sépare les plans.
			if n < stop && p.Shapes[n].Order > s.Order+1 {
				stop = n
			}
			for n < stop && joinLines(&s, p.Shapes[n]) {
				n++
			}
		}
		if owner[i] <= 0 || tables[owner[i]-1].paint == nil {
			n--
			p.Shapes[n] = s
		}
		if owner[i] != 0 {
			stop = n
		}
	}
	p.Shapes = p.Shapes[n:]
}

// Une image peut précéder certains mots et en recouvrir d'autres.
// Word ne propose que deux plans par rapport au texte.
func (p *page) shapes(chars []glyph, turned []turnedLine, tables []tableLayout) {
	p.collectShapes(tables, turned)
	// Un objet de premier plan doit rester sous tout dessin ultérieur
	// qui le recouvre, même si ce dessin ne touche aucun caractère.
	var foreground []lecture.Shape
	// Un relevé peut avoir des milliers de filets : ne comparer chacun qu'aux lettres
	// de sa hauteur.
	chars = slices.Clone(chars)
	slices.SortFunc(chars, func(a, b glyph) int { return cmp.Compare(a.Y, b.Y) })
	tallest := 0.
	for _, c := range chars {
		tallest = max(tallest, .75*c.Height)
	}
	overlap := func(s lecture.Shape) (behind, front bool) {
		x, y, u, v := s.X, p.Height-s.Y, s.End, p.Height-s.EndY
		if math.Abs(s.Width) > 1584 {
			panic(ErrTooBig)
		}
		first := sort.Search(len(chars), func(i int) bool { return chars[i].Y >= min(y, v) })
		for _, c := range chars[first:] {
			p.Charge(1, 0)
			if c.Y > max(y, v)+tallest {
				break
			}
			if c.End < min(x, u) || c.X > max(x, u) || c.Y < min(y, v) || c.Y-.75*c.Height > max(y, v) {
				continue
			}
			behind = behind || s.Order < c.Order
			front = front || s.Order > c.Order
		}
		return behind, front
	}
	drawTurned := func(l turnedLine) {
		box := p.turnedBox(l)
		if behind, _ := overlap(box); behind {
			p.warn("ordre des superpositions incertain")
		}
		foreground = append(foreground, box)
		p.turn(l)
	}
	for _, s := range p.Shapes {
		for len(turned) > 0 && turned[0].order < s.Order {
			drawTurned(turned[0])
			turned = turned[1:]
		}
		behind, front := overlap(s)
		if !front {
			for _, prior := range foreground {
				p.Charge(1, 0)
				pad := (s.Width + prior.Width) / 2
				if max(s.X, s.End)+pad >= min(prior.X, prior.End) && min(s.X, s.End)-pad <= max(prior.X, prior.End) &&
					max(s.Y, s.EndY)+pad >= min(prior.Y, prior.EndY) && min(s.Y, s.EndY)-pad <= max(prior.Y, prior.EndY) {
					front = true
					break
				}
			}
		}
		if front {
			foreground = append(foreground, s)
		}
		if behind && front {
			p.warn("ordre des superpositions incertain")
		}
		p.id++
		if p.odt != nil {
			p.odtShape(s, !front)
			continue
		}
		if s.Data == nil && s.Path == nil && s.Width > 0 {
			s.Path = []lecture.PathPoint{{Op: 'M', X: s.X, Y: s.Y}, {Op: 'L', X: s.End, Y: s.EndY}}
			s.X, s.End = min(s.X, s.End), max(s.X, s.End)
			s.Y, s.EndY = max(s.Y, s.EndY), min(s.Y, s.EndY)
			s.Stroke = s.Color
		}
		if p.pptx != nil {
			p.slideShape(s, front)
		} else if s.Data != nil {
			p.picture(s, !front)
		} else {
			p.freeform(s, !front)
		}
	}
	for _, l := range turned {
		drawTurned(l)
	}
}

func (p *page) picture(s lecture.Shape, behind bool) {
	name := fmt.Sprintf("media/image%d.%s", p.id, s.Format)
	p.part("word/"+name, s.Data)
	fmt.Fprintf(&p.links, `<Relationship Id="rId%d" Type="%s/image" Target="%s"/>`, p.id, rel, name)
	x, y := round(12700*s.X), round(12700*(p.Height-s.Y))
	cx, cy := max(1, round(12700*(s.End-s.X))), max(1, round(12700*(s.Y-s.EndY)))
	p.anchor(x, y, cx, cy, behind, false)
	p.print(`<a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="rId%d"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:anchor></w:drawing></w:r>`, 20000+p.id, name, p.id, cx, cy)
}

func (p *page) anchor(x, y, cx, cy int, behind, shape bool) {
	p.print("<w:r>")
	if shape {
		p.print(`<mc:AlternateContent><mc:Choice Requires="wps">`)
	}
	// Comme Word : avec de petits numéros, LibreOffice inverse des dessins superposés.
	p.print(`<w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="%d" behindDoc="%t" locked="0" layoutInCell="0" allowOverlap="1"><wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="page"><wp:posOffset>%d</wp:posOffset></wp:positionH><wp:positionV relativeFrom="page"><wp:posOffset>%d</wp:posOffset></wp:positionV><wp:extent cx="%d" cy="%d"/><wp:wrapNone/><wp:docPr id="%d" name="Objet %d"/><a:graphic>`, 251658240+1024*p.id, behind, x, y, cx, cy, p.id, p.id)
}

const shapeStart = `<a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr/><wps:spPr>`
const shapeEnd = `</wps:wsp></a:graphicData></a:graphic></wp:anchor></w:drawing></mc:Choice><mc:Fallback/></mc:AlternateContent></w:r>`

func (p *page) ink(color int, alpha float64) {
	if alpha == 0 {
		p.print("<a:noFill/>")
		return
	}
	p.print(`<a:solidFill><a:srgbClr val="%06X"><a:alpha val="%d"/></a:srgbClr></a:solidFill>`, color, round(100000*alpha))
}

func (p *page) freeform(s lecture.Shape, behind bool) {
	cx, cy := max(1, round(12700*(s.End-s.X))), max(1, round(12700*(s.Y-s.EndY)))
	p.anchor(round(12700*s.X), round(12700*(p.Height-s.Y)), cx, cy, behind, true)
	p.print(shapeStart+`<a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, cx, cy)
	p.geometry(s, cx, cy, 12700)
	p.print("</wps:spPr><wps:bodyPr/>" + shapeEnd)
}

func (p *page) geometry(s lecture.Shape, cx, cy int, unit float64) {
	if s.Path == nil {
		p.print(`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>`)
	} else {
		p.print(`<a:custGeom><a:avLst/><a:gdLst/><a:ahLst/><a:cxnLst/><a:rect l="l" t="t" r="r" b="b"/><a:pathLst><a:path w="%d" h="%d">`, cx, cy)
		for i := 0; i < len(s.Path); {
			tag, n := "lnTo", 1
			switch s.Path[i].Op {
			case 'M':
				tag = "moveTo"
			case 'C':
				tag, n = "cubicBezTo", 3
			case 'Z':
				p.print("<a:close/>")
				i++
				continue
			}
			p.print("<a:%s>", tag)
			for _, pt := range s.Path[i : i+n] {
				p.print(`<a:pt x="%d" y="%d"/>`, round(unit*(pt.X-s.X)), round(unit*(s.Y-pt.Y)))
			}
			p.print("</a:%s>", tag)
			i += n
		}
		p.print("</a:path></a:pathLst></a:custGeom>")
	}
	p.ink(s.Color, s.FillAlpha)
	p.print(`<a:ln w="%d">`, round(unit*s.Width))
	p.ink(s.Stroke, s.StrokeAlpha)
	p.print("</a:ln>")
}
