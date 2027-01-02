package word

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestPPTXInterligneLarge(t *testing.T) {
	_, f := slides(t, pdf(at(20, 250, "Stock")+at(20, 236, "Stock")+at(20, 222, "Stock")))
	s := f[firstSlide]
	// Le même corps et les mêmes ancres que trois lignes isolées.
	if strings.Count(s, `txBox="1"`) != 3 || strings.Count(s, `<a:spcPts val="1130"/>`) != 3 {
		t.Fatal(s)
	}
	for _, y := range []float64{250, 236, 222} {
		has(t, s, fmt.Sprintf(`y="%d"`, round(12700*(300-y-.8*11.3))))
	}
}

func TestPPTXFormats(t *testing.T) {
	b := buildPages(simple, nil, "", "", "", "/MediaBox [0 0 600 300]", at(20, 100, "Lot"), at(20, 100, "Stock"))
	// Dimensions de même longueur pour conserver les décalages de la table PDF.
	b = bytes.Replace(b, []byte("/MediaBox [0 0 600 300]"), []byte("/MediaBox [0 0 300 300]"), 1)
	r, f := slides(t, b)
	has(t, f["ppt/presentation.xml"], `cx="3810000" cy="3810000"`)
	has(t, f["ppt/slides/slide2.xml"], `x="127000"`, `sz="500"`)
	if len(r.Issues) != 1 || r.Issues[0].Page != 2 {
		t.Fatal(r.Issues)
	}
	r, err := ConvertPPTX(t.Context(), b, Options{Pages: []int{2}})
	if err != nil || len(r.Issues) != 0 || r.Pages != 1 {
		t.Fatal(err, r.Issues)
	}
	f = checkSlides(t, r)
	has(t, f["ppt/presentation.xml"], `cx="7620000" cy="3810000"`)
	has(t, f[firstSlide], `x="254000"`, `sz="1000"`, ">Stock<")
	r, f = slides(t, buildPages(simple, nil, "", "", "", "/MediaBox [0 0 60 5000]", ""))
	has(t, f["ppt/presentation.xml"], `cx="914400" cy="51206400"`)
	if len(r.Issues) == 0 {
		t.Fatal("format hors limites non signalé")
	}
}

func TestPPTXTableaux(t *testing.T) {
	for _, tc := range []struct{ grid, span, merge string }{
		{strings.Replace(lattice, "110 90", "110 50", 1), "gridSpan", "hMerge"},
		{strings.Replace(lattice, "10 50 m", "110 50 m", 1), "rowSpan", "vMerge"},
	} {
		_, f := slides(t, pdf("1 0 0 RG .75 w "+tc.grid+at(20, 70, "Effectif")+at(120, 30, "17")))
		s := f[firstSlide]
		has(t, s, "<a:tbl>", `<a:tr h="508000">`, `<a:gridCol w="1270000"/>`, tc.span+`="2"`, tc.merge+`="1"`, `<a:lnT w="9525">`, `val="FF0000"`, ">17<")
		if strings.Count(s, "</a:tc>") != 4 || strings.Count(s, ">Effectif<") != 1 {
			t.Fatal("cases ou texte")
		}
	}
	_, lines := slides(t, pdf(lattice+"BT /F 12 Tf 20 76 Td (Entretien) Tj 0 -13.5 Td (Entretien) Tj ET "+at(120, 30, "17")))
	has(t, lines[firstSlide], "<a:tbl>", "<a:br/>", `<a:spcPts val="1350"/>`)
	// La rangée est trop basse pour ces deux lignes.
	grid := "10 10 200 59 re 110 10 m 110 69 l 10 50 m 210 50 l S "
	_, f := slides(t, pdf(grid+at(20, 61, "Stock")+at(20, 52, "12")+at(130, 58, "Livres")+at(20, 30, "Section")+at(130, 30, "17")))
	s := f[firstSlide]
	if strings.Contains(s, "<a:tbl>") {
		t.Fatal("rangée trop basse")
	}
	has(t, s, "<a:custGeom>", ">Stock<", ">12<", ">Livres<", ">17<")
}

func TestPPTXPlans(t *testing.T) {
	pic := "q 60 0 0 50 20 90 cm BI /W 1 /H 1 /BPC 8 /CS /RGB ID \xff\x00\x00 EI Q "
	text := at(30, 100, "Plan")
	r, f := slides(t, pdf(pic+text, text+pic, "q 300 0 0 300 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /RGB ID \xff\x00\x00 EI Q", "10 10 m 20 40 30 20 40 50 c S BT /F 10 Tf 0 1 -1 0 50 50 Tm (Entretien) Tj ET"))
	for i := 1; i <= 2; i++ {
		s := f[fmt.Sprintf("ppt/slides/slide%d.xml", i)]
		has(t, s, ">Plan<", "<p:pic>")
		if (strings.Index(s, "<p:pic>") < strings.Index(s, ">Plan<")) != (i == 1) {
			t.Fatal("ordre des plans", i)
		}
	}
	has(t, fmt.Sprint(r.Issues), "scannée")
	has(t, f["ppt/slides/slide3.xml"], "<p:pic>", `cx="3810000" cy="3810000"`)
	has(t, f["ppt/slides/slide4.xml"], "<a:cubicBezTo>", `rot="16200000"`, ">Entretien<")
}
