package word

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCourbesEtPolygones(t *testing.T) {
	b := buildPages(simple, nil, "", "", "/ExtGState << /D << /ca .5 /CA .75 >> >>", "", "q /D gs 1 0 0 rg 0 0 1 RG 2 w 20 20 m 20 40 30 40 30 20 c 35 15 40 20 v 30 10 20 20 y h B Q "+at(22, 20, "8")+"10 10 m 50 10 l 30 40 l h f")
	r, d := convert(t, b)
	if len(r.Issues) > 0 || strings.Count(d, "<a:cubicBezTo>") != 3 || strings.Count(d, "<a:custGeom>") != 2 {
		t.Fatal(r.Issues)
	}
	has(t, d, `<a:moveTo>`, `<a:lnTo>`, `<a:close/>`, `val="FF0000"><a:alpha val="50000"`, `<a:ln w="25400">`, `val="0000FF"><a:alpha val="75000"`, `behindDoc="true"`, `behindDoc="false"`, `<a:pt x="127000" y="254000"/></a:cubicBezTo><a:cubicBezTo><a:pt x="127000" y="254000"/>`, `<a:pt x="0" y="254000"/><a:pt x="0" y="254000"/>`)
	r, d = convert(t, pdf("10 10 m "+strings.Repeat("20 20 l 10 10 l ", 2050)+"S "+at(20, 40, "Stock")))
	has(t, fmt.Sprint(r.Issues), "trop de points")
	if strings.Contains(d, "<a:custGeom>") {
		t.Fatal("tracé partiel")
	}
	has(t, d, "Stock")
}

func TestPuce(t *testing.T) {
	dot := "24 104 m 24 105.1 23.1 106 22 106 c 20.9 106 20 105.1 20 104 c 20 102.9 20.9 102 22 102 c 23.1 102 24 102.9 24 104 c h "
	b := pdf(dot+"f "+at(30, 100, "Entretien"), dot+"S "+at(30, 100, "Stock"), dot+"f ")
	r, d := convert(t, b)
	if strings.Count(d, "•") != 1 || strings.Count(d, "<a:custGeom>") != 2 || r.Lines != 2 {
		t.Fatal(r.Lines, r.Issues)
	}
	has(t, d, `<w:tab w:val="left" w:pos="600"/>`, ">Entretien<")
	verify(t, b, r)
}

func TestDecoupe(t *testing.T) {
	for _, clip := range []string{"10 10 m 240 10 l 10 240 l h ", "10 10 m 240 10 l 240 150 150 240 10 240 c h "} {
		for _, shape := range []string{"0 0 m 10 0 l 0 10 l h f ", "0 0 m 0 10 10 10 10 0 c S ", "10 0 0 10 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI "} {
			b := pdf("q " + clip + "W n 1 0 0 1 35 35 cm " + shape + "Q " + at(50, 260, "Releve"))
			r, d := convert(t, b)
			if len(r.Issues) > 0 {
				t.Fatal(r.Issues)
			}
			has(t, d, "<wp:anchor")
			r, d = convert(t, pdf("q "+clip+"W n 1 0 0 1 5 35 cm "+shape+"Q "))
			if len(r.Issues) == 0 || strings.Contains(d, "<wp:anchor") {
				t.Fatal("découpe partielle", r.Issues)
			}
		}
	}
}

func TestJustification(t *testing.T) {
	b := pdf("BT /F 10 Tf 20 240 Td 4 Tw (Stock de bois) Tj ET")
	r, d := convert(t, b)
	has(t, d, ">Stock<", ">de<", ">bois<", `> </w:t>`)
	if strings.Count(d, "> </w:t>") != 2 || len(r.Issues) > 0 {
		t.Fatal(r.Issues)
	}
	verify(t, b, r)
}

func TestRotation(t *testing.T) {
	for _, tt := range []struct{ m, rot string }{{"0 -1 1 0", "5400000"}, {"-1 0 0 -1", "10800000"}, {"0 1 -1 0", "16200000"}} {
		r, d := convert(t, pdf("BT /F 10 Tf "+tt.m+" 120 150 Tm (Entretien) Tj ET"))
		if len(r.Issues) > 0 || r.Lines != 1 {
			t.Fatal(r.Lines, r.Issues)
		}
		has(t, d, `<a:xfrm rot="`+tt.rot+`"`, "<w:txbxContent>", ">Entretien<")
	}
	r, d := convert(t, buildPages(simple, nil, "", "", "", "/Rotate 90 /MediaBox [0 0 200 300]", at(40, 150, "Stock")))
	has(t, d, `<w:pgSz w:w="6000" w:h="4000" w:orient="landscape"`, `rot="5400000"`, ">Stock<")
	r, d = convert(t, pdf("BT /F 10 Tf .71 .71 -.71 .71 60 40 Tm (Releve) Tj ET "+at(20, 240, "Stock")))
	has(t, fmt.Sprint(r.Issues), "orientation")
	has(t, d, ">Stock<")
}

func TestLiens(t *testing.T) {
	for _, address := range []string{"https://example.org/a%20b?x=1&y=2", "HTTP://example.org/stock", "mailto:stock@example.org", "file:///stock", "ftp://example.org", "https:stock"} {
		b := buildPages(simple, nil, "", "", "", "/Annots [<< /Subtype /Link /Rect [20 98 45 110] /A << /S /URI /URI ("+address+") >> >>]", at(20, 100, "Stock atelier"))
		r, d := convert(t, b)
		rels := parts(t, r.DOCX)["word/_rels/document.xml.rels"]
		if strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "HTTP://") || strings.HasPrefix(address, "mailto:") {
			if len(r.Issues) > 0 {
				t.Fatal(r.Issues)
			}
			has(t, rels, `TargetMode="External" Target="`+strings.ReplaceAll(address, "&", "&amp;")+`"`)
			has(t, d, `<w:hyperlink r:id="rId1">`, ">Stock</w:t></w:r></w:hyperlink>", ">atelier<")
		} else if strings.Contains(d, "hyperlink") || strings.Contains(rels, address) || len(r.Issues) == 0 {
			t.Fatal(address)
		}
	}
}

func TestAnnotationsVisibles(t *testing.T) {
	form := strings.Replace(stream(at(2, 5, "17")), "<<", "<< /Subtype /Form /BBox [0 0 40 20]", 1)
	for _, kind := range []string{"Widget /V (17)", "Stamp", "FreeText"} {
		b := buildPages(simple, []string{form}, "", "", "", "/Annots [<< /Subtype /"+kind+" /Rect [20 100 60 120] /AP << /N 4 0 R >> >> << /Subtype /Stamp /F 2 /Rect [50 40 90 60] /AP << /N 4 0 R >> >>]", "")
		r, d := convert(t, b)
		if len(r.Issues) != 0 || r.Lines != 1 {
			t.Fatal(r.Lines, r.Issues)
		}
		has(t, d, `w:left="440"`, ">17<")
		verify(t, b, r)
	}
}

func TestFormatsEtPageVide(t *testing.T) {
	const attr = "/MediaBox [0 0 200 300]"
	b := buildPages(simple, nil, "", "", "", attr, at(10, 280, "Stock")+at(10, 10, "1"), "", at(10, 200, "Entretien"))
	// Même longueur pour conserver les décalages de la table des objets.
	i := bytes.Index(b, []byte(attr)) + len(attr)
	b = append(b[:i], bytes.Replace(b[i:], []byte(attr), []byte("/MediaBox [0 0 420 210]"), 1)...)
	r, d := convert(t, b)
	if r.Pages != 3 || r.Lines != 3 || strings.Count(d, `w:orient="portrait"`) != 2 || strings.Contains(d, "w:headerReference") {
		t.Fatal(r.Pages, r.Lines)
	}
	has(t, d, `<w:pgSz w:w="8400" w:h="4200" w:orient="landscape"`, ">Stock<", ">1<")
	verify(t, b, r)
}

func TestDeuxCentsPages(t *testing.T) {
	pages := make([]string, 200)
	for i := range pages {
		var body strings.Builder
		for j := range 24 {
			body.WriteString(at(20, 285-11*j, fmt.Sprintf("Temperature %d / %d", i+1, j+1)))
		}
		pages[i] = body.String()
	}
	r, d := convert(t, pdf(pages...))
	if r.Pages != 200 || r.Lines != 4800 || len(r.Issues) > 0 || strings.Count(d, "<w:sectPr>") != 200 {
		t.Fatal(r.Pages, r.Lines, len(r.Issues))
	}
	has(t, d, "Temperature 200 / 24")
	if r, e := Convert(t.Context(), pdf(append(pages, "")...), Options{}); !errors.Is(e, ErrTooBig) || r.DOCX != nil {
		t.Fatal(e)
	}
}

func TestCorpsEtExposant(t *testing.T) {
	bold := strings.Replace(simple, "Helvetica", "Helvetica-Bold", 1)
	b := buildPages(simple, nil, "", "", "", "/Resources << /Font << /F 3 0 R /B "+bold+" >> >>", "BT /F 10 Tf 20 270 Td (Stock ) Tj /B 10 Tf (m) Tj 4 Ts /F 6 Tf (2) Tj ET BT /F .5 Tf 20 240 Td (7) Tj ET BT /F 180 Tf 20 40 Td (8) Tj ET")
	r, d := convert(t, b)
	if r.Lines != 3 {
		t.Fatal(r.Lines, r.Issues)
	}
	has(t, d, `<w:position w:val="8"/>`, "<w:b/>", ">m<", ">2<", `<w:sz w:val="360"/>`, ">7<")
	has(t, fmt.Sprint(r.Issues), "inférieur")
	r, d = convert(t, pdf("BT /F 10 Tf 40 Tz 20 240 Td (Effectifs de bibliotheque) Tj ET"))
	has(t, d, `<w:sz w:val="17"/>`, ">Effectifs de bibliotheque<")
}

func TestSymbolesEtSens(t *testing.T) {
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /F /FirstChar 65 /Widths [700 700 700 900 600 600] /Encoding << /Differences [65 /uni2610 /uni2192 /uni2265 /u1F600 /uni05D0 /uni05D1] >> >>"
	r, d := convert(t, buildPages(font, nil, "", "", "", "", at(20, 200, "ABCD")+at(26, 100, "E")+at(20, 100, "F")))
	has(t, d, "☐→≥", "😀", "Segoe UI Emoji", "Segoe UI Symbol", "<w:rtl/>", "אב")
	has(t, fmt.Sprint(r.Issues), "droite à gauche")
}

func TestLienSurDeuxLignes(t *testing.T) {
	b := buildPages(simple, nil, "", "", "", "/Annots [<< /Subtype /Link /Rect [20 78 100 110] /QuadPoints [20 110 46 110 20 98 46 98 20 90 40 90 20 78 40 78] /A << /S /URI /URI (https://example.org/stock) >> >>]", at(20, 100, "Stock atelier")+at(20, 80, "Bois sec"))
	r, d := convert(t, b)
	if len(r.Issues) > 0 || strings.Count(d, "<w:hyperlink ") != 2 || strings.Count(parts(t, r.DOCX)["word/_rels/document.xml.rels"], "TargetMode") != 1 {
		t.Fatal(r.Issues)
	}
	has(t, d, ">Stock</w:t></w:r></w:hyperlink>", ">Bois</w:t></w:r></w:hyperlink>", ">atelier<", ">sec<")
}
