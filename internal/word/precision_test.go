package word

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/jpeg"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestEncreSurTrait(t *testing.T) {
	r, d := convert(t, pdf("0 G 30 w 10 220 m 160 220 l S .3 w 1 g 0 G BT /F 10 Tf 2 Tr 20 215 Td (17) Tj ET"))
	has(t, d, ">17<", `<w:color w:val="FFFFFF"/>`)
	has(t, fmt.Sprint(r.Issues), "fond du texte incertain")
}

func TestEspacement(t *testing.T) {
	b := pdf("BT /F 10 Tf 20 240 Td 2 Tc (2027) Tj ET")
	r, d := convert(t, b)
	has(t, d, ">2027<", `<w:spacing w:val="40"/>`)
	verify(t, b, r, "2027")
	for _, s := range []string{"[(2) -200 (0) -200 (2) -200 (7)] TJ", "(2) Tj 7.56 0 Td (0) Tj 7.56 0 Td (2) Tj 7.56 0 Td (7) Tj"} {
		b := pdf("BT /F 10 Tf 20 240 Td " + s + " ET")
		r, d := convert(t, b)
		has(t, d, ">2 0 2 7<")
		verify(t, b, r)
	}
}

func TestEspacementTitre(t *testing.T) {
	for _, s := range []string{"2 Tc (STOCK ATELIER) Tj",
		"[(S) -200 (T) -200 (O) -200 (C) -200 (K ) -200 (A) -200 (T) -200 (E) -200 (L) -200 (I) -200 (E) -200 (R)] TJ",
		"[(S) -200 (T) -200 (O) -200 (C) -200 (K) -478 (A) -200 (T) -200 (E) -200 (L) -200 (I) -200 (E) -200 (R)] TJ"} {
		b := pdf("BT /F 10 Tf 20 240 Td " + s + " ET")
		r, d := convert(t, b)
		has(t, d, ">STOCK ATELIER<", `<w:spacing w:val="40"/>`)
		verify(t, b, r, "STOCK ATELIER")
	}
}

func TestBordurePartielle(t *testing.T) {
	for _, ink := range []string{"1 0 0 RG ", ".75 w "} {
		_, d := convert(t, pdf(lattice+ink+"110 50 m 110 70 l S "+at(20, 70, "Effectif")))
		has(t, d, "<w:tbl>", "<w:drawing>")
		if strings.Contains(d, "<w:tcBorders>") {
			t.Error("côté non uniforme")
		}
	}
}

func TestMorceauxDeBordure(t *testing.T) {
	grid := strings.Replace(lattice, "110 90", "110 50", 1)
	for _, tc := range []struct {
		body   string
		native bool
	}{
		{"110 70 m 110 90 l S 110 50 m 110 70 l S ", true},
		{"110 70 m 110 90 l S 110 50 m 110 69.8 l S ", false},
		{"110 70 m 110 90 l S 1 0 0 RG 110 50 m 110 70 l S ", false},
		{"110 70 m 110 90 l S 1.01 w 110 50 m 110 70 l S ", false},
		{"109.5 50 .5 40 re f 1 0 0 rg 110 50 .5 40 re f ", false},
	} {
		_, d := convert(t, pdf(grid+tc.body+at(20, 70, "Effectif")))
		if strings.Contains(d, "<w:tcBorders>") != tc.native || strings.Contains(d, "<w:drawing>") == tc.native {
			t.Error(tc.body)
		}
	}
}

func TestPhotoIndividuelle(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8000, 6000)), nil); err != nil {
		t.Fatal(err)
	}
	const attrs = "/Type /XObject /Subtype /Image /Width 8000 /Height 6000 /ColorSpace /DeviceGray /BitsPerComponent 8 "
	for _, direct := range []bool{false, true} {
		raw, filter := "x", ""
		if direct {
			raw, filter = buf.String(), "/Filter /DCTDecode "
		}
		img := strings.Replace(stream(raw), "<<", "<< "+attrs+filter, 1)
		r, d := convert(t, buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", "q 40 0 0 30 10 160 cm /I Do Q q 10 0 0 10 20 110 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q "+at(20, 230, "Stock")))
		n := strings.Count(d, "<pic:pic>")
		if direct {
			if n != 2 || len(r.Issues) != 0 {
				t.Error(n, r.Issues)
			}
			found := false
			for _, data := range parts(t, r.DOCX) {
				found = found || data == raw
			}
			if !found {
				t.Error("JPEG absent ou modifié")
			}
		} else if n != 1 || len(r.Issues) != 1 || strings.Contains(r.Issues[0].Reason, "épuisé") {
			t.Error(n, r.Issues)
		}
	}
}

func TestOrdinal(t *testing.T) {
	// Une position par lettre, puis un espace avant le mot suivant.
	r, d := convert(t, pdf("BT /F 10 Tf 20 240 Td (1) Tj /F 6 Tf 5.56 4 Td (e) Tj 3.336 0 Td (r) Tj /F 10 Tf 5 -4 Td (jour) Tj ET"))
	var body struct {
		P []para `xml:"body>p"`
	}
	if err := xml.Unmarshal([]byte(d), &body); err != nil {
		t.Fatal(err)
	}
	has(t, d, `<w:position w:val="8"/>`, ">er<", ">jour<")
	if r.Lines != 1 {
		t.Error("lignes", r.Lines)
	}
	for _, p := range body.P {
		pos := 20.
		meter := page{writer: &writer{ctx: t.Context()}}
		for _, v := range p.Runs {
			if v.Text == "jour" && (pos < 33.8 || pos > 34) {
				t.Error("départ du mot", pos)
			}
			pos += meter.width(style{size: v.Size.N}, v.Text) * float64(v.Scale.N) / 100
			if v.Text == "er" && (v.Size.N != 12 || v.Scale.N < 113 || v.Scale.N > 115) {
				t.Error("exposant", v.Size.N, v.Scale.N)
			}
		}
	}
}

func TestSoulignementLien(t *testing.T) {
	const link = "/Annots [<< /Subtype /Link /Rect [20 98 45 110] /A << /S /URI /URI (https://example.org/stock) >> >>]"
	for _, line := range []string{"20 98.5 24 .5 re f ", "q 0 0 300 300 re 29 98 2 2 re W* n .5 w 20 99 m 44 99 l S Q ", "q 0 0 300 300 re 29 98 2 2 re W* n 20 98.5 24 .5 re f Q "} {
		r, d := convert(t, buildPages(simple, nil, "", "", "", link, line+at(20, 100, "Stock atelier")))
		has(t, d, `<w:u w:val="single"/>`, "<w:hyperlink ", ">Stock<")
		if len(r.Issues) > 0 || strings.Contains(d, "<w:drawing>") {
			t.Error(r.Issues)
		}
	}
	_, d := convert(t, buildPages(simple, nil, "", "", "", link, at(20, 100, "Stock atelier")))
	if strings.Contains(d, "<w:u ") {
		t.Fatal("soulignement ajouté")
	}
	_, d = convert(t, buildPages(simple, nil, "", "", "", link, at(20, 100, "Stock atelier")+".5 w 10 99 m 200 99 l S"))
	has(t, d, "<w:drawing>")
	if strings.Contains(d, "<w:u ") {
		t.Fatal("soulignement ajouté")
	}
}

// Un exposant plus haut que la ligne ne doit pas être rogné par une hauteur exacte.
func TestExposantEntier(t *testing.T) {
	height := func(body string) int {
		_, doc := convert(t, pdf(body))
		m := regexp.MustCompile(`w:line="(\d+)" w:lineRule="exact"/><w:ind`).FindStringSubmatch(doc)
		if m == nil {
			t.Fatal(doc)
		}
		n, _ := strconv.Atoi(m[1])
		return n
	}
	// 4 points de relèvement et 0,8 x 9 de haut, dans les quatre cinquièmes de la ligne.
	if got := height("BT /F 11 Tf 20 200 Td (m) Tj /F 9 Tf 4 Ts (2) Tj ET"); got < 20*112/8 {
		t.Fatal("exposant rogné", got)
	}
	if got := height(at(20, 200, "m2")); got > 20*12 {
		t.Fatal("ligne ordinaire agrandie", got)
	}
}

// Les positions arrondies au dixième ne coupent pas un nombre à chiffres espacés.
func TestAvanceArrondie(t *testing.T) {
	_, doc := convert(t, pdf("BT /F 10 Tf 2 Tc 20 200 Td (20) Tj 15.1 0 Td (27) Tj ET"))
	if strings.Contains(doc, ">20<") || strings.Contains(doc, "20 27") || !strings.Contains(strings.Join(regexp.MustCompile(`<w:t[^>]*>([^<]*)`).FindAllString(doc, -1), ""), "2027") {
		t.Fatal("nombre coupé", doc)
	}
	_, doc = convert(t, pdf("BT /F 10 Tf 2 Tc 20 200 Td (12) Tj 18 0 Td (34) Tj ET"))
	if strings.Contains(doc, ">1234<") {
		t.Fatal("nombres collés", doc)
	}
}

// Une image omise posée sur un aplat repris : le texte se lit sur l'aplat.
func TestEncreSurAplatRestant(t *testing.T) {
	omitted := "q 150 0 0 30 10 210 cm BI /W 1 /H 1 /BPC 8 /CS /G /F /AHx ID ff00> EI Q "
	for _, tc := range []struct{ fill, ink string }{{"0 g", "FFFFFF"}, {"1 g", "000000"}} {
		r, doc := convert(t, pdf(tc.fill+" 10 200 200 50 re f "+omitted+".3 w 1 g 0 G BT /F 10 Tf 2 Tr 20 220 Td (Atelier) Tj ET"))
		has(t, doc, `<w:color w:val="`+tc.ink+`"/>`, ">Atelier<")
		if len(r.Issues) == 0 {
			t.Fatal("image omise sans alerte")
		}
	}
}

// Un cartouche arrondi repris porte le texte, quel que soit le fond perdu dessous.
func TestEncreSurCartouche(t *testing.T) {
	omitted := "q 150 0 0 30 10 210 cm BI /W 1 /H 1 /BPC 8 /CS /G /F /AHx ID ff00> EI Q "
	shape := " 15 212 m 150 212 l 158 212 158 238 150 238 c 15 238 l h f "
	for _, tc := range []struct{ fond, forme, encre, want string }{
		{"0 g", "1 g", "0 g", "000000"}, {"1 g", "0 0 .5 rg", "1 g", "FFFFFF"},
	} {
		r, doc := convert(t, pdf(tc.fond+" 10 200 200 50 re f "+omitted+tc.forme+shape+tc.encre+" "+at(20, 220, "Atelier")))
		has(t, doc, `<w:color w:val="`+tc.want+`"/>`, ">Atelier<")
		if len(r.Issues) == 0 {
			t.Fatal("fond perdu sans alerte")
		}
	}
}
