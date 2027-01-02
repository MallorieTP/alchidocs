package word

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

func TestFiletEntreNombres(t *testing.T) {
	for _, grid := range []string{lattice, "110 60 m 110 80 l S ", "109.75 60 .5 20 re f ", "0 g 10 60 200 20 re f 1 g 109.75 60 .5 20 re f "} {
		r, d := convert(t, pdf(grid+"BT /F 10 Tf 98.08 70 Td (10) Tj 12.72 0 Td (20) Tj ET"))
		has(t, d, ">10<", ">20<", "<w:tab/>", `w:pos="2216"`)
		if r.Lines != 1 || strings.Contains(d, "1020") {
			t.Error("valeurs réunies", r.Lines)
		}
	}
	_, rotated := convert(t, pdf("q 0 1 -1 0 300 0 cm 110 60 m 110 80 l S BT /F 10 Tf 98.08 70 Td (10) Tj 12.72 0 Td (20) Tj ET Q"))
	has(t, rotated, ">10<", ">20<", "<w:tab/>")
	_, d := convert(t, pdf("110 10 m 110 50 l S BT /F 10 Tf 98.08 70 Td (10) Tj 12.72 0 Td (20) Tj ET"))
	has(t, d, ">1020<")
}

func TestFondIncertain(t *testing.T) {
	for _, tc := range []struct{ fond, encre string }{
		{"0 G 30 w 10 220 m 160 220 l S ", "FFFFFF"},
		{"0 0 1 rg 10 200 m 160 200 l 180 200 180 240 160 240 c 10 240 l h f ", "FFFFFF"},
		{"q 150 0 0 50 10 190 cm BI /W 1 /H 1 /BPC 8 /CS /G /F /AHx ID ff00> EI Q ", "000000"},
	} {
		r, d := convert(t, pdf(tc.fond+"1 g "+at(20, 215, "Entretien")+"0 g "+at(20, 150, "Stock")))
		has(t, d, ">Entretien<", `<w:color w:val="`+tc.encre+`"/>`)
		if len(r.Issues) == 0 {
			t.Error("fond sans alerte")
		}
		if tc.encre == "000000" {
			has(t, fmt.Sprint(r.Issues), "noir")
			if strings.Contains(d, `w:val="FFFFFF"`) {
				t.Error("blanc sur papier")
			}
		}
	}
}

func TestDecalageDirect(t *testing.T) {
	for _, tc := range []struct{ pos, rise, height string }{
		{"1 0 0 1 28.33 244 Tm", "8", "226"}, {"8.33 -3 Td", "-6", "226"}, {"8.33 5 Td", "10", "245"}, {"8.33 -5 Td", "-10", "226"},
	} {
		r, d := convert(t, pdf("BT /F 10 Tf 20 240 Td (m) Tj /F 6 Tf "+tc.pos+" (23) Tj ET"))
		has(t, d, `<w:position w:val="`+tc.rise+`"/>`, `w:line="`+tc.height+`"`, ">23<")
		if r.Lines != 1 || strings.Index(d, ">m<") > strings.Index(d, ">23<") {
			t.Error("lignes", r.Lines)
		}
	}
	for _, pos := range []string{"8.33 5.01", "30 4"} {
		r, _ := convert(t, pdf("BT /F 10 Tf 20 240 Td (m) Tj /F 6 Tf "+pos+" Td (2) Tj ET"))
		if r.Lines != 2 {
			t.Error("rattachement indu", pos)
		}
	}
}

func TestContourContraste(t *testing.T) {
	for _, tc := range []struct{ fond, ink, want string }{
		{"", "1 g 0 G", "000000"}, {"0 g 10 200 200 60 re f ", "0 g 1 G", "FFFFFF"}, {"", ".8 g .1 G", "1A1A1A"},
	} {
		_, d := convert(t, pdf(tc.fond+tc.ink+" BT /F 10 Tf 2 Tr 20 220 Td (Stock) Tj ET"))
		has(t, d, ">Stock<", `<w:color w:val="`+tc.want+`"/>`)
	}
}

func TestImageEnLigneIgnoree(t *testing.T) {
	for _, filter := range []string{"CCF", "CCITTFaxDecode", "Autre"} {
		r, d := convert(t, pdf("q 20 0 0 20 20 210 cm BI /W 8 /H 1 /BPC 1 /CS /G /F /"+filter+" ID xEIy EI Q "+at(20, 120, "Temperature 17")))
		has(t, d, "Temperature 17")
		has(t, fmt.Sprint(r.Issues), "image non reprise")
	}
}

func TestTraitUnion(t *testing.T) {
	b := pdf(at(20, 240, "Planning entretien atelier") + at(20, 228, "ci-dessous") + at(20, 216, "Atelier"))
	_, d := convert(t, b)
	has(t, d, "<w:br/>", ">ci-dessous<")
}

func TestLargeurSymboles(t *testing.T) {
	f := "<< /Type /Font /Subtype /Type1 /BaseFont /F /FirstChar 65 /Widths [1000] /Encoding << /Differences [65 /uni2192] >> >>"
	_, d := convert(t, buildPages(f, nil, "", "", "", "", at(20, 240, strings.Repeat("A", 27))))
	var body struct {
		P []para `xml:"body>p"`
	}
	if err := xml.Unmarshal([]byte(d), &body); err != nil {
		t.Fatal(err)
	}
	r := body.P[1].Runs[0]
	if width := 27 * 1.5 * float64(r.Size.N*r.Scale.N) / 200; width > 280 {
		t.Errorf("largeur prudente %.1f pour 280 points", width)
	}
}

func TestBudgetIllustrations(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 2480, 3508)), nil); err != nil {
		t.Fatal(err)
	}
	img := strings.Replace(stream(buf.String()), "<<", "<< /Type /XObject /Subtype /Image /Width 2480 /Height 3508 /Filter /DCTDecode /ColorSpace /DeviceGray /BitsPerComponent 8", 1)
	pages := make([]string, 65)
	for i := range pages {
		pages[i] = "q 40 0 0 50 20 50 cm /I Do Q " + at(20, 230, fmt.Sprintf("Stock %d", i+1))
	}
	r, d := convert(t, buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", pages...))
	n := strings.Count(d, "<pic:pic>")
	if n != 57 || r.Lines != len(pages) || len(r.Issues) != 8 || r.Issues[0].Page != n+1 {
		t.Fatal(n, r.Lines, r.Issues)
	}
	t.Logf("%d photos, %d lignes, %d omissions", n, r.Lines, len(r.Issues))
	has(t, d, "Stock 65")
}

func TestHauteurAvecBords(t *testing.T) {
	var b strings.Builder
	b.WriteString("1 w 10 40 200 240 re 110 40 m 110 280 l ")
	for i := 1; i < 16; i++ {
		fmt.Fprintf(&b, "10 %d m 210 %d l ", 40+15*i, 40+15*i)
	}
	b.WriteString("S ")
	for i := range 16 {
		b.WriteString(at(20, 44+15*i, "17") + at(120, 44+15*i, "18"))
	}
	b.WriteString(at(20, 20, "Entretien"))
	data := pdf(b.String())
	r, d := convert(t, data)
	verify(t, data, r)
	var body struct {
		T tableXML `xml:"body>tbl"`
	}
	if err := xml.Unmarshal([]byte(d), &body); err != nil {
		t.Fatal(err)
	}
	// Les deux demi-bordures extérieures ajoutent un point à la hauteur.
	total := 20
	for _, row := range body.T.Rows {
		total += row.Height.N
	}
	if total != 4800 {
		t.Errorf("hauteur %.2f au lieu de 240", float64(total)/20)
	}
	has(t, d, "Entretien")
}

func TestLignesDeCases(t *testing.T) {
	r, d := convert(t, pdf(lattice+at(20, 75, "Effectif")+at(20, 62, "Matin")+at(140, 75, "17")+at(20, 30, "Soir")+at(140, 30, "12")))
	has(t, d, "<w:tbl>")
	if r.Lines != 3 {
		t.Fatal(r.Lines)
	}
}

func TestImageBruteTropLarge(t *testing.T) {
	b := pdf("BI /W 32001 /H 1 /BPC 8 /CS /G ID " + strings.Repeat("x", 32001) + " EI " + at(20, 210, "Stock 16"))
	r, d := convert(t, b)
	has(t, d, "Stock 16")
	has(t, fmt.Sprint(r.Issues), "budget")
}
