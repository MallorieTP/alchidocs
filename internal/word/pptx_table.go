package word

import "alchidocs/internal/tableau"

// Une ligne de 12 points tient sur 13,5 points, dont un cinquième
// sous la ligne de base. Ne pas arrondir avant de vérifier toute la case.
const slideLeading = 1.125

// PowerPoint agrandit la rangée si le texte dépasse. Décider avant de
// retirer les filets, en réservant aussi la place des exposants.
func (p *page) fitsSlideCell(rr [][]glyph, top, bottom float64) bool {
	start := top
	for _, row := range rr {
		var above, below float64
		for _, c := range row {
			if p.pptx.points(c.Height) < 100 {
				return false
			}
			above = max(above, .8*slideLeading*c.Height+c.Rise)
			below = max(below, .2*slideLeading*c.Height-c.Rise)
		}
		if row[0].Y-above < top-.02 {
			return false
		}
		top = row[0].Y + below
	}
	if top > bottom+.02 {
		return false
	}
	_, height := p.slideCell(p.layoutLines(rr, 0, true), start, 0, false)
	return height <= p.pptx.emu(bottom)-p.pptx.emu(start)
}

// Compter les valeurs écrites : un centième de point vaut 127 EMU.
func (p *page) slideCell(lines []line, top, left float64, write bool) (margin, height int) {
	a := p.pptx
	edge := paragraphEdge(lines)
	for len(lines) > 0 {
		l := lines[0]
		count, step := paragraphLength(lines, edge)
		h := slideLeading * l.size
		if count > 1 && l.y-.8*float64(step)/20 >= top {
			h = float64(step) / 20
		} else {
			count = 1
		}
		gap := max(0, l.y-.8*h-top)
		if height == 0 {
			margin, gap = a.emu(gap), 0
			height = margin
		}
		height += 127 * (a.points(gap) + count*max(1, a.points(h)))
		if write {
			p.slideParagraph(lines[:count], h, l.x-left, gap)
		}
		top = lines[count-1].y + .2*h
		lines = lines[count:]
	}
	return margin, height
}

func (p *page) slideTable(t tableLayout) {
	a, g := p.pptx, t.grid
	cols, rows := len(g.X)-1, len(g.Y)-1
	p.countTable(t.cells)
	last := p.number
	p.id++
	p.print(`<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="%d" name="Tableau %d"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr><p:xfrm>`, p.id+1, p.id)
	p.slidePosition(g.X[0], g.Y[0], a.emu(g.X[cols])-a.emu(g.X[0]), a.emu(g.Y[rows])-a.emu(g.Y[0]))
	p.print(`</p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/table"><a:tbl><a:tblPr/><a:tblGrid>`)
	for x := range cols {
		p.print(`<a:gridCol w="%d"/>`, a.emu(g.X[x+1])-a.emu(g.X[x]))
	}
	p.print("</a:tblGrid>")
	// Une case subsiste à chaque intersection, même sous une fusion.
	merges := map[int]tableau.Merge{}
	for _, m := range g.Merges {
		for y := m.Row; y < m.Row+m.Rows; y++ {
			for x := m.Col; x < m.Col+m.Cols; x++ {
				merges[y*cols+x] = m
			}
		}
	}
	for y := range rows {
		p.print(`<a:tr h="%d">`, a.emu(g.Y[y+1])-a.emu(g.Y[y]))
		for x := range cols {
			id := y*cols + x
			m := merges[id]
			p.print("<a:tc")
			if m.Rows > 1 {
				if y == m.Row {
					p.print(` rowSpan="%d"`, m.Rows)
				} else {
					p.print(` vMerge="1"`)
				}
			}
			if m.Cols > 1 {
				if x == m.Col {
					p.print(` gridSpan="%d"`, m.Cols)
				} else {
					p.print(` hMerge="1"`)
				}
			}
			p.print("><a:txBody>" + slideBody)
			margin := 0
			if len(t.cells[id]) == 0 {
				p.print(`<a:p><a:endParaRPr sz="100"/></a:p>`)
			} else {
				lines := p.lines(t.cells[id], g.X[x+max(1, m.Cols)])
				margin, _ = p.slideCell(lines, g.Y[y], g.X[x], true)
			}
			p.print(`</a:txBody><a:tcPr marL="0" marR="0" marT="%d" marB="0" anchor="t">`, margin)
			p.slidePaint(t.paint, x, y)
			p.print("</a:tcPr></a:tc>")
		}
		p.print("</a:tr>")
	}
	p.print("</a:tbl></a:graphicData></a:graphic></p:graphicFrame>")
	p.number, p.cellNumbers = last, nil
}

func (p *page) slidePaint(paint tablePaint, x, y int) {
	var c cellInk
	var right, bottom border
	if paint != nil {
		c = paint[y][x]
		right, bottom = paint[y][x+1].left, paint[y+1][x].top
	}
	write := func(side string, b border) {
		p.print(`<a:ln%s w="%d">`, side, p.pptx.emu(b.width))
		if b.size > 0 {
			p.ink(b.color, 1)
		} else {
			p.print("<a:noFill/>")
		}
		p.print("</a:ln%s>", side)
	}
	write("L", c.left)
	write("R", right)
	write("T", c.top)
	write("B", bottom)
	if c.fill != 0 {
		p.ink(c.fill-1, 1)
	} else {
		p.print("<a:noFill/>")
	}
}
