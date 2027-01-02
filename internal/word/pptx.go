package word

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"strings"
)

const (
	drawingNS    = "http://schemas.openxmlformats.org/drawingml/2006/main"
	pptNS        = ` xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="` + drawingNS + `" xmlns:r="` + rel + `"`
	slideTree    = `<p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>`
	endTree      = `</p:spTree></p:cSld>`
	masterColors = `<p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>`
	masterPath   = "slideMasters/slideMaster1.xml"
	layoutPath   = "slideLayouts/slideLayout1.xml"
	themePath    = "theme/theme1.xml"
)

type pptxWriter struct {
	width, height      float64
	scale, dx, dy      float64
	front              bytes.Buffer
	written, relations int // les plafonds portent sur toutes les diapositives
}

// ConvertPPTX produit une diapositive modifiable par page sélectionnée.
func ConvertPPTX(ctx context.Context, pdf []byte, o Options) (Result, error) {
	var buf bytes.Buffer
	d := writer{ctx: ctx, zip: zip.NewWriter(&buf), pptx: &pptxWriter{}}
	if err := d.read(pdf, o); err != nil {
		return Result{}, err
	}
	d.finishPPTX()
	if err := d.zip.Close(); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	d.result.PPTX = buf.Bytes()
	return d.result, nil
}

func pptRel(id, kind, target string) string {
	return `<Relationship Id="` + id + `" Type="` + rel + "/" + kind + `" Target="` + target + `"/>`
}

func (p *page) startSlide() {
	a := p.pptx
	if !(p.Width > 0 && p.Height > 0) {
		panic(ErrUnreadable)
	}
	if p.result.Pages == 1 {
		// PowerPoint impose une taille unique de 1 à 56 pouces par côté.
		a.width = min(56*72, max(72, p.Width))
		a.height = min(56*72, max(72, p.Height))
	}
	a.scale = min(1, a.width/p.Width, a.height/p.Height)
	a.dx = (a.width - a.scale*p.Width) / 2
	a.dy = (a.height - a.scale*p.Height) / 2
	if p.Width != a.width || p.Height != a.height {
		if a.scale < 1 {
			p.warn("format différent, page réduite et centrée")
		} else {
			p.warn("format différent, page centrée")
		}
	}
	p.urls = nil
	p.links.WriteString(declaration + relations + pptRel("layout", "slideLayout", "../"+layoutPath))
	p.body.WriteString(declaration + `<p:sld` + pptNS + `>` + slideTree)
}

func (p *page) finishSlide() {
	a := p.pptx
	p.body.Write(a.front.Bytes())
	a.front.Reset()
	p.body.WriteString(endTree + masterColors + "</p:sld>")
	p.links.WriteString("</Relationships>")
	p.check()
	name := fmt.Sprintf("slide%d.xml", p.result.Pages)
	p.part("ppt/slides/"+name, p.body.Bytes())
	p.part("ppt/slides/_rels/"+name+".rels", p.links.Bytes())
	a.written += p.body.Len()
	a.relations += p.links.Len()
	p.body.Reset()
	p.links.Reset()
}

func (d *writer) finishPPTX() {
	part := func(name, xml string) { d.part(name, []byte(declaration+xml)) }
	links := func(name, entries string) { part(name, relations+entries+"</Relationships>") }
	links("_rels/.rels", pptRel("rId1", "officeDocument", "ppt/presentation.xml"))
	part("ppt/"+masterPath, `<p:sldMaster`+pptNS+`>`+slideTree+endTree+
		`<p:clrMap accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" bg1="lt1" bg2="lt2" tx1="dk1" tx2="dk2" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`)
	links("ppt/slideMasters/_rels/slideMaster1.xml.rels", pptRel("rId1", "slideLayout", "../"+layoutPath)+pptRel("rId2", "theme", "../"+themePath))
	part("ppt/"+layoutPath, `<p:sldLayout`+pptNS+` type="blank" preserve="1">`+slideTree+endTree+masterColors+"</p:sldLayout>")
	links("ppt/slideLayouts/_rels/slideLayout1.xml.rels", pptRel("rId1", "slideMaster", "../"+masterPath))
	part("ppt/"+themePath, slideTheme())

	var types, pres, refs strings.Builder
	types.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="jpg" ContentType="image/jpeg"/><Default Extension="png" ContentType="image/png"/>`)
	override := func(path, kind string) {
		fmt.Fprintf(&types, `<Override PartName="/ppt/%s" ContentType="application/vnd.openxmlformats-officedocument.%s+xml"/>`, path, kind)
	}
	override("presentation.xml", "presentationml.presentation.main")
	override(masterPath, "presentationml.slideMaster")
	override(layoutPath, "presentationml.slideLayout")
	override(themePath, "theme")
	pres.WriteString(`<p:presentation` + pptNS + `><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst>`)
	refs.WriteString(pptRel("rId1", "slideMaster", masterPath))
	for i := 1; i <= d.result.Pages; i++ {
		name := fmt.Sprintf("slides/slide%d.xml", i)
		id := fmt.Sprintf("rId%d", i+1)
		override(name, "presentationml.slide")
		fmt.Fprintf(&pres, `<p:sldId id="%d" r:id="%s"/>`, 255+i, id)
		refs.WriteString(pptRel(id, "slide", name))
	}
	fmt.Fprintf(&pres, `</p:sldIdLst><p:sldSz cx="%d" cy="%d" type="custom"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`, round(12700*d.pptx.width), round(12700*d.pptx.height))
	part("ppt/presentation.xml", pres.String())
	links("ppt/_rels/presentation.xml.rels", refs.String())
	part("[Content_Types].xml", types.String()+"</Types>")
}

// Comme dans reconstruction, chaque liste de styles exige trois entrées.
func slideTheme() string {
	const font = `<a:latin typeface="Times New Roman"/><a:ea typeface=""/><a:cs typeface=""/>`
	const fill = `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	return `<a:theme xmlns:a="` + drawingNS + `" name="Simple"><a:themeElements><a:clrScheme name="Simple">` +
		`<a:dk1><a:srgbClr val="000000"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1><a:dk2><a:srgbClr val="333333"/></a:dk2><a:lt2><a:srgbClr val="EEEEEE"/></a:lt2>` +
		`<a:accent1><a:srgbClr val="467886"/></a:accent1><a:accent2><a:srgbClr val="A04040"/></a:accent2><a:accent3><a:srgbClr val="47855A"/></a:accent3>` +
		`<a:accent4><a:srgbClr val="A08840"/></a:accent4><a:accent5><a:srgbClr val="606BA0"/></a:accent5><a:accent6><a:srgbClr val="777777"/></a:accent6>` +
		`<a:hlink><a:srgbClr val="2845A0"/></a:hlink><a:folHlink><a:srgbClr val="7B4893"/></a:folHlink></a:clrScheme>` +
		`<a:fontScheme name="Simple"><a:majorFont>` + font + `</a:majorFont><a:minorFont>` + font + `</a:minorFont></a:fontScheme>` +
		`<a:fmtScheme name="Simple"><a:fillStyleLst>` + strings.Repeat(fill, 3) + `</a:fillStyleLst><a:lnStyleLst>` +
		strings.Repeat(`<a:ln w="9525">`+fill+`<a:prstDash val="solid"/></a:ln>`, 3) + `</a:lnStyleLst><a:effectStyleLst>` +
		strings.Repeat(`<a:effectStyle><a:effectLst/></a:effectStyle>`, 3) + `</a:effectStyleLst><a:bgFillStyleLst>` + strings.Repeat(fill, 3) +
		`</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`
}
