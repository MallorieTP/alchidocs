package word

import (
	"sort"

	"alchidocs/internal/tableau"
)

type tableLayout struct {
	grid   tableau.Grid
	before []glyph
	cells  map[int][][]glyph
	paint  tablePaint
}

// Décider avant les dessins : une grille refusée doit garder tous ses filets.
func (p *page) tables(chars []glyph, grids []tableau.Grid) ([]tableLayout, []glyph) {
	sort.SliceStable(chars, func(i, j int) bool { return chars[i].Y < chars[j].Y })
	var tables []tableLayout
	cursor := p.cursor
	for _, g := range grids {
		top, bottom := g.Y[0], g.Y[len(g.Y)-1]
		if p.pptx == nil && (tw(top) < cursor+20 || bottom > p.Height-3) {
			continue
		}
		cells := map[int][]glyph{}
		var before, after []glyph
		conflict := false
		p.Charge(len(chars), 0)
		for _, c := range chars {
			if id, ok := g.Owners[c.Order]; ok {
				cells[id] = append(cells[id], c)
			} else if c.Y <= top {
				before = append(before, c)
			} else if c.Y-.7*c.Height >= bottom {
				after = append(after, c)
			} else {
				conflict = true
				break
			}
		}
		if conflict || len(cells) == 0 {
			continue
		}
		// Si même le corps des caractères ne tient pas, garder les lignes
		// libres aux positions du PDF, avec les filets d'origine.
		contents := p.cellRows(g, cells)
		if contents == nil {
			continue
		}
		tables = append(tables, tableLayout{g, before, contents, newTablePaint(g)})
		cursor = tw(bottom)
		chars = after
	}
	return tables, chars
}

func (p *page) content(tables []tableLayout, chars []glyph) {
	for _, t := range tables {
		top := t.grid.Y[0]
		p.scripts(t.before)
		p.text(rows(t.before), top)
		if p.pptx != nil {
			p.slideTable(t)
			continue
		}
		// Un paragraphe d'écart place le bord supérieur de la grille.
		gap := tw(top) - p.cursor
		if gap < 1 {
			panic(ErrTooBig)
		}
		if p.odt != nil {
			p.odtGap(gap)
		} else {
			p.print(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="%d" w:lineRule="exact"/>%s</w:pPr></w:p>`, gap, tiny)
		}

		p.table(t)
		p.cursor = tw(t.grid.Y[len(t.grid.Y)-1])
	}
	p.scripts(chars)
	p.text(rows(chars), p.Height)
}

func (p *page) cellRows(g tableau.Grid, cells map[int][]glyph) map[int][][]glyph {
	cols := len(g.X) - 1
	span := map[int]int{}
	for _, m := range g.Merges {
		span[m.Row*cols+m.Col] = m.Rows
	}
	out := make(map[int][][]glyph, len(cells))
	for id, chars := range cells {
		y := id / cols
		space := tw(g.Y[y+max(1, span[id])]) - tw(g.Y[y])
		p.scripts(chars)
		out[id] = rows(chars)
		if p.pptx != nil && !p.fitsSlideCell(out[id], g.Y[y], g.Y[y+max(1, span[id])]) {
			return nil
		}
		top := tw(g.Y[y])
		for _, row := range out[id] {
			height, minimum := 0, 0
			for _, c := range row {
				height = max(height, tw(c.Height))
				minimum = max(minimum, scriptHeight(round(2*c.Height), round(2*c.Rise)-2))
			}
			// Si même un point de moins ne suffit pas, conserver les filets et le texte libre.
			if minimum > 0 && (minimum > space || top+round(.8*float64(minimum)) > tw(row[0].Y)) {
				p.warn("exposant trop haut pour la case, grille dessinée")
				return nil
			}
			space -= max(height, minimum)
			top = tw(row[0].Y) + round(.2*float64(max(tw(1.13*row[0].Height), minimum)))
		}
		if space < 0 {
			return nil
		}
	}
	return out
}

// Compter les lignes de base communes aux cases d'une rangée.
func (p *page) countTable(cells map[int][][]glyph) {
	var starts []glyph
	for _, rr := range cells {
		for _, row := range rr {
			c := row[0]
			c.Rise = 0 // déjà ramené à la ligne de base
			starts = append(starts, c)
		}
	}
	// À hauteur égale, la tolérance de rows dépend du premier corps.
	sort.Slice(starts, func(i, j int) bool { return starts[i].Order < starts[j].Order })
	p.cellNumbers = make(map[int]int, len(starts))
	for _, row := range rows(starts) {
		p.number++
		p.result.Lines++
		for _, c := range row {
			p.cellNumbers[c.Order] = p.number
		}
	}
}

func (p *page) table(t tableLayout) {
	g, cells := t.grid, t.cells
	p.countTable(cells)
	lastNumber := p.number
	half := t.halfBorders()
	cols := len(g.X) - 1
	if p.odt != nil {
		p.odtTable(g)
	} else {
		p.print(`<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:tblInd w:w="%d" w:type="dxa"/><w:tblBorders>`, tw(g.X[cols])-tw(g.X[0]), tw(g.X[0]))
		// Seules les cases dont on connaît l'encre portent une bordure.
		for _, name := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
			p.print(`<w:%s w:val="nil"/>`, name)
		}
		p.body.WriteString(`</w:tblBorders><w:tblLayout w:type="fixed"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="0" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
		for i := range cols {
			p.print(`<w:gridCol w:w="%d"/>`, tw(g.X[i+1])-tw(g.X[i]))
		}
		p.body.WriteString("</w:tblGrid>")
	}
	merges := map[int]tableau.Merge{}
	for _, m := range g.Merges {
		for y := m.Row; y < m.Row+m.Rows; y++ {
			merges[y*cols+m.Col] = m
		}
	}
	for y := 0; y < len(g.Y)-1; y++ {
		// Seuls les deux demi-filets extérieurs s'ajoutent à la hauteur totale.
		height := tw(g.Y[y+1]) - tw(g.Y[y])
		if y == 0 {
			height -= half[y]
		}
		if y+1 == len(g.Y)-1 {
			height -= half[y+1]
		}
		if p.odt != nil {
			p.odtRow(tw(g.Y[y+1]) - tw(g.Y[y]))
		} else {
			p.print(`<w:tr><w:trPr><w:cantSplit/><w:trHeight w:val="%d" w:hRule="exact"/></w:trPr>`, max(1, height))
		}
		for x := 0; x < cols; {
			id := y*cols + x
			m := merges[id]
			next := x + max(1, m.Cols)
			if p.odt != nil {
				if m.Row < y && m.Rows > 1 {
					p.covered(next - x)
					x = next
					continue
				}
				p.odtCell(t.paint, x, next, y, max(1, m.Rows))
			} else {
				p.print(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, tw(g.X[next])-tw(g.X[x]))
				if m.Cols > 1 {
					p.print(`<w:gridSpan w:val="%d"/>`, m.Cols)
				}
				if m.Rows > 1 {
					val := "continue"
					if m.Row == y {
						val = "restart"
					}
					p.print(`<w:vMerge w:val="%s"/>`, val)
				}
				p.cellPaint(t.paint, x, next, y)
				p.body.WriteString("<w:noWrap/></w:tcPr>")
			}
			if len(cells[id]) == 0 {
				if p.odt != nil {
					p.odtGap(20)
				} else {
					p.print(`<w:p><w:pPr><w:spacing w:after="0" w:line="20" w:lineRule="exact"/>%s</w:pPr></w:p>`, tiny)
				}
			} else {
				p.cursor = tw(g.Y[y]) + half[y]
				end := y + max(1, m.Rows)
				bottom := tw(g.Y[end]) - half[end]
				lines := p.lines(cells[id], g.X[next]-.6)
				p.cellLines(lines, g.X[x], g.X[next]-.6, bottom)
			}
			if p.odt != nil {
				p.body.WriteString("</table:table-cell>")
				p.covered(next - x - 1)
			} else {
				p.body.WriteString("</w:tc>")
			}
			x = next
		}
		if p.odt != nil {
			p.body.WriteString("</table:table-row>")
		} else {
			p.body.WriteString("</w:tr>")
		}
	}
	if p.odt != nil {
		p.body.WriteString("</table:table>")
	} else {
		p.body.WriteString("</w:tbl>")
	}
	p.number = lastNumber
	p.cellNumbers = nil
}

// Réserver les jambages des lignes suivantes avant de placer la première.
// Les mesures cumulées évitent d'arrondir chaque interligne vers le haut.
func (p *page) cellLines(lines []line, left, right float64, bottom int) {
	total := 0
	for _, l := range lines {
		total += tw(1.13 * l.size)
	}
	budget := bottom - p.cursor
	for i, l := range lines {
		normal := tw(1.13 * l.size)
		h := normal
		if total > budget {
			h = round(float64(normal) * float64(budget) / float64(total))
		}
		total -= normal
		// Utiliser le blanc disponible sans prendre la place des lignes suivantes.
		if need := l.requiredHeight(0); need > h {
			room := (tw(l.y) - p.cursor) * 5 / 4
			if i+1 < len(lines) {
				next := lines[i+1]
				// Garder le début de la ligne suivante, même si la case est haute.
				nextTop := tw(next.y) - round(.8*float64(tw(1.13*next.size)))
				room = min(room, 5*(nextTop-tw(l.y))+2)
			}
			h = max(h, min(need, room, budget-total))
		}
		budget -= h
		before := max(0, min(budget-total, tw(l.y)-round(.8*float64(h))-p.cursor))
		budget -= before
		p.writeParagraph([]line{l}, left, right, 0, h, before, false, 0)
	}
}
