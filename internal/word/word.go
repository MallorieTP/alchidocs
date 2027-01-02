// Package word restitue les lignes visibles d'un PDF dans un document modifiable.
package word

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"runtime"
	"sort"

	"alchidocs/internal/lecture"
	"alchidocs/internal/rendu"
	"alchidocs/internal/tableau"
)

type Options lecture.Options
type Issue lecture.Issue
type Result struct {
	DOCX, ODT, PPTX []byte
	Pages, Lines    int
	Issues          []Issue
	BackgroundOnly  []int // rangs dans la sortie, avant retour aux numéros du PDF
}

const MaxBytes = lecture.MaxBytes

var (
	ErrTooBig     = lecture.ErrTooBig
	ErrUnreadable = lecture.ErrUnreadable
	ErrEncrypted  = lecture.ErrEncrypted
	ErrPages      = lecture.ErrPages
)

const (
	declaration  = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	rel          = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	relations    = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	document     = `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="` + rel + `" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><w:body>`
	contentTypes = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="jpg" ContentType="image/jpeg"/><Default Extension="png" ContentType="image/png"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`
)

type writer struct {
	ctx         context.Context
	result      Result
	body, links bytes.Buffer
	zip         *zip.Writer
	odt         *odtWriter
	pptx        *pptxWriter
	id          int
	urls        map[string]int
}

func (d *writer) part(name string, data []byte) {
	f, e := d.zip.Create(name)
	if e != nil {
		panic(e)
	}
	if _, e = f.Write(data); e != nil {
		panic(e)
	}
}

// Convert produit une section par page sélectionnée. Les alertes gardent le numéro du PDF.
func Convert(ctx context.Context, pdf []byte, o Options) (Result, error) {
	var buf bytes.Buffer
	d := writer{ctx: ctx, zip: zip.NewWriter(&buf)}
	d.links.WriteString(declaration + relations)
	d.body.WriteString(declaration + document)
	if err := d.read(pdf, o); err != nil {
		return Result{}, err
	}
	d.finishDOCX()
	if err := d.zip.Close(); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	d.result.DOCX = buf.Bytes()
	return d.result, nil
}

var openScans = rendu.Scans

func (d *writer) read(pdf []byte, o Options) error {
	var render func(int) []byte
	var closeSession func()
	defer func() {
		if closeSession != nil {
			closeSession()
		}
	}()
	return lecture.Read(d.ctx, pdf, lecture.Options(o), true, func(n int, a *lecture.Drawing, last bool) {
		if runtime.GOOS == "windows" && a.CanRender(rendu.MaxPixels) {
			if render == nil {
				render, closeSession = openScans(d.ctx, pdf)
			}
			a.UseScan(render(n))
		}
		d.result.Pages++
		p := page{Drawing: a, writer: d, n: n, seen: map[string]bool{}}
		p.render(last)
		d.check()
	})
}

func (d *writer) finishDOCX() {
	d.body.WriteString("</w:body></w:document>")
	d.links.WriteString("</Relationships>")
	d.part("[Content_Types].xml", []byte(declaration+contentTypes))
	d.part("_rels/.rels", []byte(declaration+relations+`<Relationship Id="rId1" Type="`+rel+`/officeDocument" Target="word/document.xml"/></Relationships>`))
	d.part("word/_rels/document.xml.rels", d.links.Bytes())
	d.part("word/document.xml", d.body.Bytes())
}

func (d *writer) check() {
	size := d.body.Len()
	if a := d.odt; a != nil {
		size += a.auto.Len() + a.flow.Len() + a.layouts.Len() + a.masters.Len()
	}
	links := d.links.Len()
	if a := d.pptx; a != nil {
		size += a.written + a.front.Len()
		links += a.relations
	}
	if links > 16<<20 || size > 48<<20 || d.id > 20000 || d.result.Lines > 60000 {
		panic(ErrTooBig)
	}
	if d.ctx.Err() != nil {
		panic(d.ctx.Err())
	}
}
func (d *writer) print(format string, args ...any) {
	d.check()
	fmt.Fprintf(&d.body, format, args...)
}

type page struct {
	*lecture.Drawing
	*writer
	n, number   int
	seen        map[string]bool
	vertical    []lecture.Segment
	cellNumbers map[int]int
	cursor      int // bas du dernier paragraphe, en vingtièmes de point
}

func (p *page) warn(reason string) {
	if reason != "" && !p.seen[reason] {
		p.seen[reason] = true
		p.result.Issues = append(p.result.Issues, Issue{Page: p.n, Reason: reason})
	}
}
func (p *page) unknown() {
	if !p.seen["glyph"] {
		p.warn(fmt.Sprintf("caractère inconnu remplacé par □, ligne %d", p.number))
		p.seen["glyph"] = true
	}
}
func round(x float64) int { return int(math.Round(x)) }
func tw(x float64) int    { return round(20 * x) }

const tiny = `<w:rPr><w:sz w:val="2"/></w:rPr>`

func (p *page) render(last bool) {
	if p.pptx != nil {
		p.startSlide()
	} else if p.Width < 2 || p.Height < 3 || p.Width > 1584 || p.Height > 1584 {
		panic(ErrTooBig)
	}
	p.warn(p.Reason)
	for _, s := range p.Warnings {
		p.warn(s)
	}
	chars, segments, _ := p.Project(false)
	if len(chars) == 0 && p.whiteBackgroundOnly() {
		p.result.BackgroundOnly = append(p.result.BackgroundOnly, p.result.Pages)
	}
	var grids []tableau.Grid
	if p.Reason == "" {
		grids, _ = tableau.Grids(p.Drawing)
	}
	sort.SliceStable(grids, func(i, j int) bool { return grids[i].Y[0] < grids[j].Y[0] })
	if p.odt != nil {
		p.odtPage()
	} else if p.pptx == nil {
		// L'ancre d'un point évite l'espacement ignoré en tête de section.
		p.print(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/>%s</w:pPr>`, tiny)
	}
	p.cursor = 20
	chars, turned := p.rotated(chars, segments)
	p.dividers(segments, 0)
	tables, rest := p.tables(chars, grids)
	p.shapes(chars, turned, tables)
	if p.pptx != nil {
		p.content(tables, rest)
		p.finishSlide()
		return
	}
	if p.odt != nil {
		// Séparer le flux des cadres pour les ancrer sans ajouter de ligne.
		p.body, p.odt.flow = p.odt.flow, p.body
		p.content(tables, rest)
		p.body, p.odt.flow = p.odt.flow, p.body
		p.body.WriteString("</text:p>")
		p.body.Write(p.odt.flow.Bytes())
		p.odt.flow.Reset()
		return
	}
	p.body.WriteString("</w:p>")
	p.content(tables, rest)
	if !last {
		p.print(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/>%s`, tiny)
	}
	orient := "portrait"
	if p.Width > p.Height {
		orient = "landscape"
	}
	p.print(`<w:sectPr><w:type w:val="nextPage"/><w:pgSz w:w="%d" w:h="%d" w:orient="%s"/><w:pgMar w:top="0" w:right="0" w:bottom="0" w:left="0" w:header="0" w:footer="0" w:gutter="0"/></w:sectPr>`, tw(p.Width), tw(p.Height), orient)
	if !last {
		p.body.WriteString("</w:pPr></w:p>")
	}
}

func (p *page) text(rr [][]glyph, bottom float64) {
	rr = p.separateRuns(rr)
	left, right, split := p.columns(rr)
	if split != 0 {
		var wide [][]glyph
		for _, row := range rr {
			i := sort.Search(len(row), func(i int) bool { return row[i].X >= split-1 })
			if i > 0 && row[i-1].End > split-3 {
				wide = append(wide, row)
			}
		}
		i := sort.Search(len(wide), func(i int) bool { return wide[i][0].Y > min(left[0][0].Y, right[0][0].Y) })
		p.paragraphs(p.lines(wide[:i], p.Width), 0, p.Width, bottom, true)
		p.paragraphs(p.lines(left, split), 0, split, bottom, true)
		p.paragraphs(p.lines(right, p.Width), 0, p.Width, bottom, true)
		p.paragraphs(p.lines(wide[i:], p.Width), 0, p.Width, bottom, true)
		return
	}
	lines := p.lines(rr, p.Width)
	// Après un tableau, Word peut agrandir les rangées ODT et décaler
	// tout le texte suivant. Le rattacher à la page, comme les colonnes.
	frame := p.odt != nil && p.odt.afterTable
	for i, l := range lines {
		if i > 0 && l.y-lines[i-1].y < .85*l.size {
			prev := lines[i-1]
			if l.y-prev.y < .65*min(l.size, prev.size) && prev.end > l.x && prev.x < l.end {
				p.warn("textes superposés")
			}
			frame = true
		}
		for _, s := range p.Shapes {
			p.Charge(1, 0)
			if s.Data != nil && p.Height-s.Y < l.y && p.Height-s.EndY > l.y-l.size {
				frame = true
			}
		}
	}
	p.paragraphs(lines, 0, p.Width, bottom, frame)
}

func (p *page) hyperlink(url string) int {
	if p.urls == nil {
		p.urls = make(map[string]int)
	}
	if id, ok := p.urls[url]; ok {
		return id
	}
	p.id++
	p.urls[url] = p.id
	fmt.Fprintf(&p.links, `<Relationship Id="rId%d" Type="%s/hyperlink" TargetMode="External" Target="`, p.id, rel)
	xml.EscapeText(&p.links, []byte(url))
	p.links.WriteString(`"/>`)
	return p.id
}

func (p *page) run(r run) {
	if p.odt != nil {
		p.odtRun(r, false)
		return
	}
	if r.text == "" {
		p.print("<w:r><w:tab/></w:r>")
		return
	}
	if r.url != "" {
		p.print(`<w:hyperlink r:id="rId%d">`, p.hyperlink(r.url))
	}
	font := r.font
	if font == "" {
		font = "Times New Roman"
	}
	p.print(`<w:r><w:rPr><w:rFonts w:ascii="%s" w:hAnsi="%s" w:eastAsia="%s" w:cs="%s"/>`, font, font, font, font)
	if r.bold {
		p.body.WriteString("<w:b/>")
	}
	if r.italic {
		p.body.WriteString("<w:i/>")
	}
	p.print(`<w:color w:val="%06X"/>`, r.color)
	if r.spacing != 0 {
		p.print(`<w:spacing w:val="%d"/>`, r.spacing)
	}
	p.print(`<w:w w:val="%d"/>`, r.scale)
	if r.rise != 0 {
		p.print(`<w:position w:val="%d"/>`, r.rise)
	}
	p.print(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, r.size, r.size)
	if r.underline {
		p.print(`<w:u w:val="single"/>`)
	}
	if r.rtl {
		p.print("<w:rtl/>")
	}
	p.print(`</w:rPr><w:t xml:space="preserve">`)
	xml.EscapeText(&p.body, []byte(r.text))
	p.body.WriteString("</w:t></w:r>")
	if r.url != "" {
		p.print("</w:hyperlink>")
	}
}

// Le haut du caractère occupe quatre cinquièmes de son corps.
// Word mesure le corps et le relèvement en demi-points, la ligne en vingtièmes.
func scriptHeight(size, rise int) int {
	if rise <= 0 {
		return 0
	}
	return size*10 + (25*rise+1)/2
}

func (l line) requiredHeight(lower int) int {
	h := 0
	for _, r := range l.runs {
		h = max(h, scriptHeight(r.size, r.rise-lower))
	}
	return h
}

func paragraphLength(lines []line, edge float64) (count, height int) {
	first := lines[0]
	height = tw(1.13 * first.size)
	count = 1
	for count < len(lines) {
		prev, next := lines[count-1], lines[count]
		step := tw(next.y - first.y)

		if len(prev.tabs)+len(next.tabs) != 0 || math.Abs(first.x-next.x) > .35 || math.Abs(first.size-next.size) > .15 ||
			edge-prev.end > max(12, .09*(edge-first.x)) || step < tw(first.size)*count || step > tw(1.42*first.size)*count || count > 1 && abs(step-count*height) > 4 {
			break
		}
		if count == 1 {
			height = step
		}
		count++
	}
	return count, height
}

func paragraphEdge(lines []line) float64 {
	// Le bord utile se déduit des fins de lignes, pas de la feuille entière.
	edge := 0.
	for _, l := range lines {
		if len(l.tabs) == 0 {
			edge = max(edge, l.end)
		}
	}
	return edge
}

func (p *page) paragraphs(lines []line, origin, right, bottom float64, frames bool) {
	edge := paragraphEdge(lines)
	for len(lines) > 0 {
		first := lines[0]
		count, height := paragraphLength(lines, edge)
		group := lines[:count]
		lines = lines[count:]
		if p.pptx != nil {
			p.slideText(group, float64(height)/20, 0)
			continue
		}
		if count == 1 {
			need := first.requiredHeight(0)
			room := (tw(first.y) - p.cursor) * 5 / 4
			height = max(height, min(need, room))
			if first.requiredHeight(2) > height {
				// La ligne ne tient même pas en abaissant d'un point.
				height = need
				p.warn("exposant en cadre, position à vérifier")
			}
		} else {
			// Agrandir l'interligne déplacerait toutes les lignes suivantes.
			tight := false
			for _, l := range group {
				if l.requiredHeight(2) > height {
					tight = true
					break
				}
			}
			if tight {
				p.warn("exposant en cadre, position à vérifier")
				for _, l := range group {
					h := max(height, l.requiredHeight(0))
					top := tw(l.y) - round(.8*float64(h))
					p.writeParagraph([]line{l}, origin, right, top, h, 0, true, edge)
				}
				continue
			}
		}
		// Le bas des jambages occupe environ un cinquième de la ligne.
		top := tw(first.y) - round(.8*float64(height))
		frame := frames || origin == 0 && (top < p.cursor-2 || top+count*height > tw(bottom)-25)
		before := max(0, top-p.cursor)
		p.writeParagraph(group, origin, right, top, height, before, frame, edge)
	}
}

func (p *page) writeParagraph(group []line, origin, right float64, top, height, before int, frame bool, edge float64) {
	first, count := group[0], len(group)
	left := tw(first.x - origin)
	available := right - first.x
	if count > 1 {
		available = min(available, edge-first.x+max(2, .035*(edge-first.x)))
	}
	after := max(0, tw(right-first.x-available))
	if !frame {
		p.cursor += before + count*height
	}
	if p.odt != nil {
		if frame {
			p.odtFrame(first.x, available, top, count*height)
			before, left, after = 0, 0, 0
		}
		p.odtParagraph(first, height, before, left, after)
	} else {
		p.print(`<w:p><w:pPr><w:keepNext w:val="0"/><w:keepLines w:val="0"/><w:widowControl w:val="0"/>`)
		if frame {
			p.print(`<w:framePr w:w="%d" w:hSpace="0" w:vSpace="0" w:wrap="none" w:hAnchor="page" w:vAnchor="page" w:x="%d" w:y="%d"/>`, max(1, tw(available)), tw(first.x), max(0, top))
			before, left, after = 0, 0, 0
		}
		if len(first.tabs) > 0 {
			p.body.WriteString("<w:tabs>")
			for _, x := range first.tabs {
				if frame {
					x -= first.x
				} else {
					x -= origin
				}
				p.print(`<w:tab w:val="left" w:pos="%d"/>`, tw(x))
			}
			p.body.WriteString("</w:tabs>")
		}
		p.print(`<w:suppressAutoHyphens/><w:snapToGrid w:val="0"/><w:spacing w:before="%d" w:after="0" w:line="%d" w:lineRule="exact"/><w:ind w:left="%d" w:right="%d" w:firstLine="0"/>%s</w:pPr>`, before, max(1, height), left, after, tiny)
	}
	for i, l := range group {
		if i > 0 {
			if p.odt != nil {
				p.body.WriteString("<text:line-break/>")
			} else {
				p.body.WriteString("<w:r><w:br/></w:r>")
			}
		}
		for _, r := range l.runs {
			if scriptHeight(r.size, r.rise) > height {
				p.warn("exposant abaissé, interligne insuffisant")
				for range 2 {
					r.rise--
					if scriptHeight(r.size, r.rise) <= height {
						break
					}
				}
			}
			if scriptHeight(r.size, r.rise) > height {
				p.warn("exposant susceptible d’être rogné dans la case")
			}
			p.run(r)
		}
	}
	if p.odt != nil {
		p.body.WriteString("</text:p>")
		if frame {
			p.body.WriteString("</draw:text-box></draw:frame>")
			p.body, p.odt.flow = p.odt.flow, p.body
		}
	} else {
		p.body.WriteString("</w:p>")
	}
}
func abs(n int) int { return max(n, -n) }
