package word

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"strings"

	"alchidocs/internal/lecture"
	"alchidocs/internal/odf"
	"alchidocs/internal/tableau"
)

type odtWriter struct {
	pkg                *odf.Package
	auto, flow         bytes.Buffer
	layouts, masters   strings.Builder
	styles             map[string]string
	tables, frameIndex int
	afterTable         bool
}

// ConvertODT emprunte la même lecture et le même placement que Convert.
func ConvertODT(ctx context.Context, pdf []byte, o Options) (Result, error) {
	pkg, err := odf.New("text")
	if err != nil {
		return Result{}, err
	}
	a := &odtWriter{pkg: pkg, styles: map[string]string{}}
	d := writer{ctx: ctx, odt: a, urls: map[string]int{}}
	a.auto.WriteString(`<office:document-content` + odf.NS + `><office:automatic-styles>`)
	if err = d.read(pdf, o); err != nil {
		return Result{}, err
	}
	styles := `<office:document-styles` + odf.NS + `><office:styles><style:style style:name="Cadre" style:family="graphic"/></office:styles><office:automatic-styles>` + a.layouts.String() + `</office:automatic-styles><office:master-styles>` + a.masters.String() + `</office:master-styles></office:document-styles>`
	if err = pkg.Add("styles.xml", "text/xml", []byte(styles)); err != nil {
		return Result{}, err
	}
	a.auto.WriteString("</office:automatic-styles><office:body><office:text>")
	d.body.WriteString("</office:text></office:body></office:document-content>")
	w, err := pkg.Create("content.xml", "text/xml")
	if err != nil {
		return Result{}, err
	}
	if _, err = w.Write(a.auto.Bytes()); err != nil {
		return Result{}, err
	}
	if _, err = w.Write(d.body.Bytes()); err != nil {
		return Result{}, err
	}
	d.result.ODT, err = pkg.Finish()
	if err != nil {
		return Result{}, err
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	return d.result, nil
}

// Les positions communes sont en vingtièmes de point.
func pt(n int) string { return fmt.Sprintf("%.2fpt", float64(n)/20) }

func (a *odtWriter) style(family, properties string) string {
	return a.derivedStyle(family, "", properties)
}

func (a *odtWriter) derivedStyle(family, parent, properties string) string {
	key := family + parent + properties
	if name, ok := a.styles[key]; ok {
		return name
	}
	name := fmt.Sprintf("S%d", len(a.styles))
	a.styles[key] = name
	fmt.Fprintf(&a.auto, `<style:style style:name="%s" style:family="%s"%s>%s</style:style>`, name, family, parent, properties)
	return name
}

const smallText = `<style:text-properties fo:font-size="1pt"/>`

func (p *page) odtPage() {
	a, n := p.odt, p.result.Pages
	a.afterTable = false
	orient := "portrait"
	if p.Width > p.Height {
		orient = "landscape"
	}
	fmt.Fprintf(&a.layouts, `<style:page-layout style:name="L%d"><style:page-layout-properties fo:page-width="%s" fo:page-height="%s" style:print-orientation="%s" fo:margin="0pt"/></style:page-layout>`, n, pt(tw(p.Width)), pt(tw(p.Height)), orient)
	fmt.Fprintf(&a.masters, `<style:master-page style:name="M%d" style:page-layout-name="L%d"/>`, n, n)
	br := ""
	if n > 1 {
		br = ` fo:break-before="page"`
	}
	fmt.Fprintf(&a.auto, `<style:style style:name="Page%d" style:family="paragraph" style:master-page-name="M%d"><style:paragraph-properties fo:margin="0pt" fo:line-height="1pt"%s/>`+smallText+`</style:style>`, n, n, br)
	p.print(`<text:p text:style-name="Page%d">`, n)
}

func (p *page) odtGap(h int) {
	name := p.odt.style("paragraph", fmt.Sprintf(`<style:paragraph-properties fo:margin="0pt" fo:line-height="%s"/>`+smallText, pt(h)))
	p.print(`<text:p text:style-name="%s"/>`, name)
}

func (p *page) odtLink(url string) {
	if _, ok := p.urls[url]; !ok {
		p.id++
		p.urls[url] = p.id
		xml.EscapeText(&p.links, []byte(url))
	}
	p.print(`<text:a xlink:type="simple" xlink:href="`)
	xml.EscapeText(&p.body, []byte(url))
	p.body.WriteString(`">`)
}

func (p *page) odtRun(r run, rotated bool) {
	if r.text == "" {
		p.print("<text:tab/>")
		return
	}
	if r.url != "" && !rotated {
		p.odtLink(r.url)
	}
	font := r.font
	if font == "" {
		font = "Times New Roman"
	}
	var prop bytes.Buffer
	prop.WriteString(`<style:text-properties fo:font-family="`)
	xml.EscapeText(&prop, []byte(font))
	fmt.Fprintf(&prop, `" fo:font-size="%s" style:font-size-complex="%s" fo:color="#%06X" style:text-scale="%d%%" fo:letter-spacing="%s" style:letter-kerning="false"`, pt(r.size*10), pt(r.size*10), r.color, r.scale, pt(r.spacing))
	if r.rise != 0 {
		// Writer applique le pourcentage à la hauteur de la police,
		// environ 1,15 fois le corps pour Times New Roman.
		size := float64(r.size)
		if !rotated && r.font == "" {
			size *= 1.15
		}
		fmt.Fprintf(&prop, ` style:text-position="%d%% 100%%"`, round(100*float64(r.rise)/size))
	}
	if r.bold {
		prop.WriteString(` fo:font-weight="bold" style:font-weight-complex="bold"`)
	}
	if r.italic {
		prop.WriteString(` fo:font-style="italic" style:font-style-complex="italic"`)
	}
	if r.underline {
		prop.WriteString(` style:text-underline-style="solid" style:text-underline-width="auto"`)
	}
	if r.rtl {
		prop.WriteString(` style:font-family-complex="`)
		xml.EscapeText(&prop, []byte(font))
		prop.WriteString(`"`)
	}
	prop.WriteString("/>")
	p.print(`<text:span text:style-name="%s">`, p.odt.style("text", prop.String()))
	if rotated && r.url != "" {
		// Dans une forme, Writer ignore les balises d'espace dans le lien.
		// Séparer les parties cliquables autour des espaces multiples.
		for s := r.text; s != ""; {
			i := strings.Index(s, "  ")
			if i < 0 {
				i = len(s)
			}
			if i > 0 {
				p.odtLink(r.url)
				xml.EscapeText(&p.body, []byte(s[:i]))
				p.body.WriteString("</text:a>")
			}
			s = s[i:]
			spaces := len(s) - len(strings.TrimLeft(s, " "))
			odf.Text(&p.body, s[:spaces])
			s = s[spaces:]
		}
	} else {
		odf.Text(&p.body, r.text)
	}
	p.body.WriteString("</text:span>")
	if r.url != "" && !rotated {
		p.body.WriteString("</text:a>")
	}
}

func (p *page) odtFrame(start, available float64, top, height int) {
	if height > tw(p.Height) {
		panic(ErrTooBig)
	}
	x := min(max(0, tw(start)), tw(p.Width)-1)
	w := min(max(1, tw(available)), tw(p.Width)-x)
	y := max(0, min(top, tw(p.Height)-height))
	p.body, p.odt.flow = p.odt.flow, p.body
	p.print(`<draw:frame %s svg:x="%s" svg:y="%s" svg:width="%s"><draw:text-box fo:min-height="%s">`, p.graphic(false, ""), pt(x), pt(y), pt(w), pt(height))
}

func (p *page) odtParagraph(first line, height, before, left, right int) {
	var b strings.Builder
	fmt.Fprintf(&b, `<style:paragraph-properties fo:line-height="%s" fo:margin-top="%s" fo:margin-bottom="0pt" fo:margin-left="%s" fo:margin-right="%s" fo:text-indent="0pt" fo:orphans="1" fo:widows="1" style:snap-to-layout-grid="false">`, pt(max(1, height)), pt(before), pt(left), pt(right))
	if len(first.tabs) > 0 {
		b.WriteString("<style:tab-stops>")
		for _, x := range first.tabs {
			fmt.Fprintf(&b, `<style:tab-stop style:type="left" style:position="%s"/>`, pt(tw(x-first.x)))
		}
		b.WriteString("</style:tab-stops>")
	}
	b.WriteString("</style:paragraph-properties>" + smallText)
	p.print(`<text:p text:style-name="%s">`, p.odt.style("paragraph", b.String()))
}

func (p *page) odtTable(g tableau.Grid) {
	p.odt.tables++
	p.odt.afterTable = true
	width := tw(g.X[len(g.X)-1]) - tw(g.X[0])
	name := p.odt.style("table", fmt.Sprintf(`<style:table-properties style:width="%s" table:align="margins" fo:margin-left="%s" fo:margin-right="%s" fo:margin-top="0pt" fo:margin-bottom="0pt" table:border-model="collapsing"/>`, pt(width), pt(tw(g.X[0])), pt(tw(p.Width)-tw(g.X[len(g.X)-1]))))
	p.print(`<table:table table:name="Tableau%d" table:style-name="%s">`, p.odt.tables, name)
	for i := 1; i < len(g.X); i++ {
		col := p.odt.style("table-column", fmt.Sprintf(`<style:table-column-properties style:column-width="%s"/>`, pt(tw(g.X[i])-tw(g.X[i-1]))))
		p.print(`<table:table-column table:style-name="%s"/>`, col)
	}
}

func (p *page) odtRow(h int) {
	name := p.odt.style("table-row", fmt.Sprintf(`<style:table-row-properties style:row-height="%s" style:use-optimal-row-height="false" fo:keep-together="always"/>`, pt(max(1, h))))
	p.print(`<table:table-row table:style-name="%s">`, name)
}

func (p *page) covered(n int) {
	for range n {
		p.print("<table:covered-table-cell/>")
	}
}

func (p *page) odtCell(paint tablePaint, x, next, y, rows int) {
	var b strings.Builder
	b.WriteString(`<style:table-cell-properties fo:padding="0pt" style:vertical-align="top"`)
	if paint != nil {
		c := paint[y][x]
		for i, edge := range []border{c.top, c.left, paint[y+rows][x].top, paint[y][next].left} {
			if edge.size > 0 {
				fmt.Fprintf(&b, ` fo:border-%s="%.3fpt solid #%06X"`, []string{"top", "left", "bottom", "right"}[i], float64(edge.size)/8, edge.color)
			}
		}
		if c.fill != 0 {
			fmt.Fprintf(&b, ` fo:background-color="#%06X"`, c.fill-1)
		}
	}
	b.WriteString("/>")
	p.print(`<table:table-cell table:style-name="%s" table:number-columns-spanned="%d" table:number-rows-spanned="%d">`, p.odt.style("table-cell", b.String()), next-x, rows)
}

func (p *page) graphic(behind bool, ink string) string {
	// Les 20 000 objets de fond précèdent les 60 000 lignes possibles.
	plane, z := "foreground", 80001+p.id
	if behind {
		plane, z = "background", p.id
	}
	parent := ""
	if ink == "" {
		// Sans style parent, Writer importe une forme de dessin. Les liens
		// peuvent disparaître et les tabulations changent de position.
		parent = ` style:parent-style-name="Cadre"`
		ink = `draw:fill="none" draw:stroke="none" style:background-transparency="100%" draw:auto-grow-height="true"`
		p.odt.frameIndex++
		z = 20000 + p.odt.frameIndex
	}
	style := p.odt.derivedStyle("graphic", parent, fmt.Sprintf(`<style:graphic-properties style:wrap="run-through" style:run-through="%s" style:horizontal-pos="from-left" style:horizontal-rel="page" style:vertical-pos="from-top" style:vertical-rel="page" fo:margin="0pt" fo:padding="0pt" fo:border="none" %s/>`, plane, ink))
	return fmt.Sprintf(`draw:style-name="%s" text:anchor-type="paragraph" draw:z-index="%d"`, style, z)
}

func (p *page) odtShape(s lecture.Shape, behind bool) {
	// Le PDF ferme implicitement les surfaces, mais pas les contours.
	// Pour un tracé ouvert peint des deux façons, séparer les deux encres.
	if s.FillAlpha > 0 && s.StrokeAlpha > 0 {
		for i, v := range s.Path {
			if v.Op != 'Z' && (i+1 == len(s.Path) || s.Path[i+1].Op == 'M') {
				fill := s
				fill.StrokeAlpha = 0
				p.odtShape(fill, behind)
				p.id++
				s.FillAlpha = 0
				break
			}
		}
	}
	x, y := s.X, p.Height-s.Y
	w, h := max(.001, s.End-s.X), max(.001, s.Y-s.EndY)
	box := fmt.Sprintf(`svg:x="%.4fpt" svg:y="%.4fpt" svg:width="%.4fpt" svg:height="%.4fpt"`, x, y, w, h)
	if s.Data != nil {
		name := fmt.Sprintf("Pictures/image%d.%s", p.id, s.Format)
		mime := "image/png"
		if s.Format == "jpg" {
			mime = "image/jpeg"
		}
		if err := p.odt.pkg.Add(name, mime, s.Data); err != nil {
			panic(err)
		}
		p.print(`<draw:frame %s %s><draw:image xlink:href="%s" xlink:type="simple" xlink:show="embed" xlink:actuate="onLoad"/></draw:frame>`, p.graphic(behind, `draw:fill="none" draw:stroke="none"`), box, name)
		return
	}
	line := s.Path == nil && s.Width > 0
	if line {
		s.Stroke = s.Color
	}
	fill, stroke := "none", "none"
	if s.FillAlpha > 0 {
		fill = "solid"
	}
	if s.StrokeAlpha > 0 {
		stroke = "solid"
	}
	ink := fmt.Sprintf(`draw:fill="%s" draw:fill-color="#%06X" draw:opacity="%.3f%%" draw:stroke="%s" svg:stroke-color="#%06X" svg:stroke-width="%.4fpt" svg:stroke-opacity="%.3f%%"`, fill, s.Color, 100*s.FillAlpha, stroke, s.Stroke, s.Width, 100*s.StrokeAlpha)
	attrs := p.graphic(behind, ink)
	switch {
	case line:
		p.print(`<draw:line %s svg:x1="%.4fpt" svg:y1="%.4fpt" svg:x2="%.4fpt" svg:y2="%.4fpt"/>`, attrs, x, y, s.End, p.Height-s.EndY)
	case s.Path == nil:
		p.print(`<draw:rect %s %s/>`, attrs, box)
	default:
		p.print(`<draw:path %s %s svg:viewBox="0 0 %d %d" svg:d="`, attrs, box, round(w*1000), round(h*1000))
		for i := 0; i < len(s.Path); {
			op := s.Path[i].Op
			// Les points suivants d'une polyligne n'ont pas d'opérateur.
			if op == 0 {
				op = 'L'
			}
			p.print("%c", op)
			if op == 'Z' {
				i++
				continue
			}
			n := 1
			if op == 'C' {
				n = 3
			}
			for _, v := range s.Path[i : i+n] {
				p.print(" %d %d", round((v.X-x)*1000), round((s.Y-v.Y)*1000))
			}
			i += n
			if s.FillAlpha > 0 && (i == len(s.Path) || s.Path[i].Op == 'M') {
				p.body.WriteByte('Z')
			}
		}
		p.print(`"/>`)
	}
}

func (p *page) odtTurn(l turnedLine, x, y, w, h float64) {
	// Garder les quatre coins sur la page après le quart de tour.
	width, height := w, h
	if l.q != 2 {
		width, height = h, w
	}
	if width > p.Width || height > p.Height {
		panic(ErrTooBig)
	}
	cx := max(width/2, min(x, p.Width-width/2))
	cy := max(height/2, min(y, p.Height-height/2))
	if math.Abs(cx-x) > .5 || math.Abs(cy-y) > .5 {
		p.warn("texte tourné déplacé au bord de la page")
	}
	// ODF tourne autour du coin supérieur gauche, Word autour du centre.
	angle := float64(l.q) * math.Pi / 2
	sin, cos := math.Sincos(angle)
	x = cx - (w*cos-h*sin)/2
	y = cy - (w*sin+h*cos)/2
	attrs := p.graphic(false, `draw:fill="none" draw:stroke="none" draw:auto-grow-height="false"`)
	p.print(`<draw:frame %s svg:width="%.4fpt" svg:height="%.4fpt" draw:transform="rotate (%.10f) translate (%.4fpt %.4fpt)"><draw:text-box>`, attrs, w, h, -angle, x, y)
	p.odtParagraph(l.line, tw(h), 0, 0, 0)
	for _, r := range l.runs {
		p.odtRun(r, true)
	}
	p.print("</text:p></draw:text-box></draw:frame>")
}
