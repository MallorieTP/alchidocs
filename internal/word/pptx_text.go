package word

import (
	"encoding/xml"
	"fmt"
	"unicode/utf8"

	"alchidocs/internal/lecture"
)

const slideBody = `<a:bodyPr wrap="none" lIns="0" tIns="0" rIns="0" bIns="0" anchor="t"><a:noAutofit/></a:bodyPr><a:lstStyle/>`

func (a *pptxWriter) emu(v float64) int    { return round(12700 * a.scale * v) }
func (a *pptxWriter) points(v float64) int { return round(100 * a.scale * v) }

func (p *page) slidePosition(x, y float64, cx, cy int) {
	a := p.pptx
	p.print(`<a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/>`, round(12700*(a.dx+a.scale*x)), round(12700*(a.dy+a.scale*y)), cx, cy)
}

func (p *page) slideShape(s lecture.Shape, front bool) {
	a := p.pptx
	if front {
		p.body, a.front = a.front, p.body
		defer func() { p.body, a.front = a.front, p.body }()
	}
	cx, cy := max(1, a.emu(s.End-s.X)), max(1, a.emu(s.Y-s.EndY))
	if s.Data != nil {
		name := fmt.Sprintf("media/image%d.%s", p.id, s.Format)
		p.part("ppt/"+name, s.Data)
		p.links.WriteString(pptRel(fmt.Sprintf("rId%d", p.id), "image", "../"+name))
		p.print(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Image %d"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="rId%d"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm>`, p.id+1, p.id, p.id)
		p.slidePosition(s.X, p.Height-s.Y, cx, cy)
		p.print(`</a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`)
		return
	}
	p.print(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Dessin %d"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm>`, p.id+1, p.id)
	p.slidePosition(s.X, p.Height-s.Y, cx, cy)
	p.print("</a:xfrm>")
	p.geometry(s, cx, cy, 12700*a.scale)
	p.print("</p:spPr></p:sp>")
}

func (p *page) slideText(group []line, h float64, q int) {
	l := group[0]
	// Quand l’interligne s’écarte du pas usuel, les deux lecteurs ne placent
	// plus la première ligne au même endroit. Garder alors chaque ligne à son ancre PDF.
	if len(group) > 1 && (h > 1.13*l.size+1 || h < 1.13*l.size-1) {
		for i, row := range group {
			p.slideText(group[i:i+1], 1.13*row.size, q)
		}
		return
	}
	// Un taquet dépassé déplacerait la colonne suivante. Ancrer chaque morceau.
	if len(l.tabs) > 0 {
		i := 0
		for j, r := range l.runs {
			if r.text != "" {
				continue
			}
			part := l
			part.runs, part.tabs, part.end = l.runs[i:j], nil, l.tabs[0]
			p.slideText([]line{part}, h, q)
			l.x, l.tabs, i = l.tabs[0], l.tabs[1:], j+1
		}
		l.runs = l.runs[i:]
		group = []line{l}
	}
	w := 1.
	for _, row := range group {
		w = max(w, row.end-l.x)
	}
	height := h * float64(len(group))
	// Un indice augmente la place réservée sous la ligne de base.
	descent := 0.
	for _, r := range l.runs {
		if r.rise < 0 {
			descent = max(descent, .23*(float64(r.size)/2-l.size)-float64(r.rise)/2)
		}
	}
	x, y := p.unorient(l.x+w/2, l.y-.8*h+descent+height/2, q)
	a := p.pptx
	p.id++
	p.print(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Texte %d"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm rot="%d">`, p.id+1, p.id, q*5400000)
	p.slidePosition(x-w/2, y-height/2, max(1, a.emu(w)), max(1, a.emu(height)))
	p.print(`</a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln><a:noFill/></a:ln></p:spPr><p:txBody>` + slideBody)
	p.slideParagraph(group, h, 0, 0)
	p.print("</p:txBody></p:sp>")
}

func (p *page) slideParagraph(group []line, h, left, before float64) {
	a := p.pptx
	p.print(`<a:p><a:pPr marL="%d" indent="0" algn="l"><a:lnSpc><a:spcPts val="%d"/></a:lnSpc><a:spcBef><a:spcPts val="%d"/></a:spcBef><a:spcAft><a:spcPts val="0"/></a:spcAft><a:buNone/>`, max(0, a.emu(left)), max(1, a.points(h)), max(0, a.points(before)))
	if len(group[0].tabs) > 0 {
		p.print("<a:tabLst>")
		for _, tab := range group[0].tabs {
			p.print(`<a:tab pos="%d" algn="l"/>`, a.emu(tab-group[0].x+left))
		}
		p.print("</a:tabLst>")
	}
	p.print("</a:pPr>")
	for i, l := range group {
		if i > 0 {
			p.print("<a:br/>")
		}
		for _, r := range l.runs {
			if r.text == "" {
				p.print("<a:r><a:t>\t</a:t></a:r>")
				continue
			}
			p.slideRun(r)
		}
	}
	p.print(`<a:endParaRPr sz="100"/></a:p>`)
}

func (p *page) slideRun(r run) {
	a := p.pptx
	font := r.font
	if font == "" {
		font = "Times New Roman"
	}
	size := a.points(float64(r.size) / 2)
	if r.rise != 0 {
		// Impress réduit automatiquement le corps des indices et exposants à 58 %.
		size = round(float64(size) / .58)
	}
	if size < 100 {
		p.warn("corps inférieur à un point")
		size = 100
	}
	// DrawingML ne sait pas étirer les lettres. Répartir l'écart sur les avances.
	w := p.width(r.style, r.text)
	target := r.advance
	if target <= 0 {
		target = w * float64(r.scale) / 100
	}
	spacing := (target - w) / float64(utf8.RuneCountInString(r.text))
	spc := a.points(spacing)
	if abs(spc) > 400000 {
		panic(ErrTooBig)
	}
	p.print(`<a:r><a:rPr lang="fr-FR" sz="%d" b="%t" i="%t" spc="%d" kern="400000"`, size, r.bold, r.italic, spc)
	if r.underline {
		p.print(` u="sng"`)
	}
	if r.rise != 0 {
		p.print(` baseline="%d"`, round(5000000*a.scale*float64(r.rise)/float64(size)))
	}
	p.print(`><a:solidFill><a:srgbClr val="%06X"/></a:solidFill><a:latin typeface="%s"/><a:ea typeface="%s"/><a:cs typeface="%s"/>`, r.color, font, font, font)
	if r.url != "" {
		p.print(`<a:hlinkClick r:id="rId%d"/>`, p.hyperlink(r.url))
	}
	if r.rtl {
		p.print(`<a:rtl val="1"/>`)
	}
	p.print("</a:rPr><a:t>")
	xml.EscapeText(&p.body, []byte(r.text))
	p.print("</a:t></a:r>")
}
