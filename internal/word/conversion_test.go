package word

import (
	"encoding/xml"
	"fmt"
	"math"
	"strings"
	"testing"

	"alchidocs/internal/tableau"
)

// Relire les deux archives sans recalculer les espaces depuis les glyphes.
func checkOutputs(t *testing.T, data []byte, word string, cells map[string]string) {
	t.Helper()
	t.Run("Word", func(t *testing.T) {
		_, doc := convert(t, data)
		var body struct {
			Cells []struct {
				Text []string `xml:"p>r>t"`
			} `xml:"body>tbl>tr>tc"`
		}
		if err := xml.Unmarshal([]byte(doc), &body); err != nil {
			t.Fatal(err)
		}
		var values []string
		for _, c := range body.Cells {
			if len(c.Text) != 0 {
				values = append(values, strings.Join(c.Text, ""))
			}
		}
		if got := strings.Join(values, "|"); got != word {
			t.Errorf("texte %q, attendu %q", got, word)
		}
	})
	t.Run("Excel", func(t *testing.T) {
		r, err := tableau.Extract(t.Context(), data, tableau.Options{})
		if err != nil || len(r.Tables) != 1 || len(r.Issues) != 0 {
			t.Fatalf("%d tableaux, %v, %v", len(r.Tables), r.Issues, err)
		}
		book, err := tableau.XLSX(r.Tables)
		if err != nil {
			t.Fatal(err)
		}
		var sheet struct {
			Cells []struct {
				Ref   string `xml:"r,attr"`
				Type  string `xml:"t,attr"`
				Text  string `xml:"is>t"`
				Value string `xml:"v"`
			} `xml:"sheetData>row>c"`
		}
		if err := xml.Unmarshal([]byte(xmlParts(t, book)["xl/worksheets/sheet1.xml"]), &sheet); err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, c := range sheet.Cells {
			if c.Type != "" || c.Text+c.Value != "" {
				got[c.Ref] = c.Type + ":" + c.Text + c.Value
			}
		}
		for ref, want := range cells {
			if got[ref] != want {
				t.Errorf("%s = %q, attendu %q", ref, got[ref], want)
			}
		}
		if len(got) != len(cells) {
			t.Error(got)
		}
	})
}

func TestValeursPlacees(t *testing.T) {
	for _, tc := range []struct{ pdf, word, cell string }{
		{"(1) Tj 15 0 Td (2) Tj 15 0 Td (3) Tj", "1 2 3", "inlineStr:1 2 3"},
		{"(1) Tj 8.34 0 Td (2) Tj 8.34 0 Td (3) Tj", "1 2 3", "inlineStr:1 2 3"},
		{"1 Tc (12) Tj 0 Tc 14.90 0 Td (34) Tj", "12 34", "inlineStr:12 34"},
		{"1 Tc (12) Tj 1 0 0 1 34.90 30 Tm (34) Tj", "12 34", "inlineStr:12 34"},
		{"14.9 0 Td 1 Tc [1490 (12)] TJ 0 Tc T* (34) Tj", "12 34", "inlineStr:12 34"},
		{"1 Tc (A) Tj 0 Tc 9.45 0 Td (1) Tj", "A 1", "inlineStr:A 1"},
		{"2 Tc (20) Tj 15.12 0 Td (27) Tj", "2027", "n:2027"},
		{"2 Tc (2027) Tj", "2027", "n:2027"},
		{"(1) Tj 8.34 0 Td (234,56) Tj", "1 234,56", "n:1234.56"},
		{"(10) Tj 13.9 0 Td (20) Tj 13.9 0 Td (30) Tj", "10 20 30", "inlineStr:10 20 30"},
		{"(01) Tj 13.9 0 Td (02) Tj 13.9 0 Td (03) Tj 13.9 0 Td (04) Tj 13.9 0 Td (05) Tj", "01 02 03 04 05", "inlineStr:01 02 03 04 05"},
		{"[(N) -278 <b0> -278 (4)] TJ", "N ° 4", "inlineStr:N ° 4"},
		{"[(A) -600 (B) -600 (C)] TJ", "ABC", "inlineStr:ABC"},
		{"[(A) -200 (B) -200 (C)] TJ 32 0 Td [(1) -278 (2) -278 (3)] TJ", "ABC 1 2 3", "inlineStr:ABC 1 2 3"},
		{"[(A) -200 (B) -200 (C)] TJ 32 0 Td /F 8 Tf [(1) -250 (2) -250 (3)] TJ", "ABC 1 2 3", "inlineStr:ABC 1 2 3"},
		{"[(A) -601 (B) -601 (C)] TJ", "A B C", "inlineStr:A B C"},
		{"[(R) -200 (A) -200 (P) -200 (P) -200 (O) -200 (R) -200 (T) -478 (A) -200 (N) -200 (N) -200 (U) -200 (E) -200 (L) -478 (2) -200 (0) -200 (2) -200 (7)] TJ", "RAPPORT ANNUEL 2027", "inlineStr:RAPPORT ANNUEL 2027"},
	} {
		t.Run(tc.word, func(t *testing.T) {
			grid := strings.ReplaceAll(lattice, "110", "200")
			checkOutputs(t, pdf(grid+"BT /F 10 Tf 20 30 Td "+tc.pdf+" ET"), tc.word, map[string]string{"A2": tc.cell})
		})
	}
	checkOutputs(t, pdf(lattice+at(20, 70, "1")+at(20, 30, "2")), "1|2", map[string]string{"A1": "n:1", "A2": "n:2"})
	checkOutputs(t, pdf(lattice+"BT /F 10 Tf 83 30 Td [(A) -200 (B) -200 (C)] TJ 30 0 Td [(1) -200 (2) -200 (3)] TJ ET"), "ABC|1 2 3", map[string]string{"A2": "inlineStr:ABC", "B2": "inlineStr:1 2 3"})
}

func TestPolicesDistinctes(t *testing.T) {
	body := lattice + "BT /F 10 Tf 20 30 Td [(A) -200 (B) -200 (C)] TJ 32 0 Td /G 10 Tf [(1) -200 (2) -200 (3)] TJ ET"
	attrs := "/Resources << /Font << /F 3 0 R /G 4 0 R >> >>"
	data := buildPages(simple, []string{strings.Replace(simple, "Helvetica", "Courier", 1)}, "", "", "", attrs, body)
	checkOutputs(t, data, "ABC 1 2 3", map[string]string{"A2": "inlineStr:ABC 1 2 3"})
}

func TestImagesSuccessives(t *testing.T) {
	const image = "q 20 0 0 20 20 210 cm BI /W 8 /H 1 /BPC 1 /CS /G /F /CCITTFaxDecode /DP << /K -1 /Columns 8 /Rows 1 >> ID \x80\x08\x00\x80 EI Q "
	body := lattice + at(20, 70, "Stock") + at(130, 30, "17")
	checkOutputs(t, pdf(image+lattice+at(20, 70, "Lot BI EI 17")+image), "Lot BI EI 17", map[string]string{"A1": "inlineStr:Lot BI EI 17"})
	for _, n := range []int{2, 3, 10} {
		images := strings.Repeat(image, n)
		for i, s := range []string{images + body, body + images} {
			t.Run(fmt.Sprintf("%d-%d", n, i), func(t *testing.T) {
				checkOutputs(t, pdf(s), "Stock|17", map[string]string{"A1": "inlineStr:Stock", "B2": "n:17"})
			})
		}
	}
}

func TestEncresSansFond(t *testing.T) {
	for _, tc := range []struct{ ink, color string }{{"1 g 0 G", "000000"}, {"1 g .1 G", "1A1A1A"}, {".9 g .8 G", "000000"}} {
		data := pdf(lattice + at(20, 30, "17") + "q 150 0 0 50 10 190 cm BI /W 1 /H 1 /BPC 8 /CS /G /F /AHx ID ff00> EI Q " + tc.ink + " BT /F 10 Tf 2 Tr 20 215 Td (Entretien) Tj ET")
		checkOutputs(t, data, "17", map[string]string{"A2": "n:17"})
		r, d := convert(t, data)
		has(t, d, ">Entretien<", `<w:color w:val="`+tc.color+`"/>`)
		has(t, fmt.Sprint(r.Issues), "fond non repris")
	}
}

func TestHauteurExposants(t *testing.T) {
	const first = "BT /F 11 Tf 20 70 Td (m) Tj /F 9 Tf 4 Ts (2) Tj ET "
	checkOutputs(t, pdf(lattice+first), "m2", map[string]string{"A1": "inlineStr:m 2"})
	nearTop := strings.Replace(first, "20 70", "20 79", 1)
	r, d := convert(t, pdf(lattice+nearTop+"BT /F 11 Tf 20 66 Td 0 Ts (m) Tj ET"))
	has(t, d, "<w:tbl>", `<w:position w:val="6"/>`)
	has(t, fmt.Sprint(r.Issues), "exposant")
	s := simulation{t: t, pageWidth: 6000}
	s.replay(xml.NewDecoder(strings.NewReader(d)))
	if len(s.lines) != 2 || math.Abs(s.lines[1].y-234) > .025 || math.Abs(s.lines[0].y-221) > .025 {
		t.Error("ligne de case déplacée", s.lines)
	}
	for _, tc := range []struct{ name, prefix, after, height, rise string }{
		{"case", lattice, "", "280", "8"},
		{"demi", "", "BT /F 11 Tf 20 56.5 Td 0 Ts (m) Tj ET", "270", "7"},
		{"serre", "", "BT /F 11 Tf 20 57 Td 0 Ts (m) Tj ET", "260", "6"},
		{"court", "", "BT /F 11 Tf 20 58 Td 0 Ts (m) Tj ET", "280", "8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, d := convert(t, pdf(tc.prefix+first+tc.after))
			has(t, d, ">m<", ">2<", `w:line="`+tc.height+`"`, `<w:position w:val="`+tc.rise+`"/>`)
			if tc.prefix != "" {
				has(t, d, "<w:tbl>")
			} else {
				has(t, fmt.Sprint(r.Issues), "exposant")
			}
			var s simulation
			s.t, s.pageWidth = t, 6000
			s.replay(xml.NewDecoder(strings.NewReader(d)))
			if len(s.lines) == 0 || s.lines[0].y != 230 || s.lines[0].text != "m2" {
				t.Fatal("ligne de base", s.lines)
			}
			if tc.after != "" {
				want := 243.
				if tc.name == "court" {
					want = 242
				}
				if tc.name == "demi" {
					want = 243.5
				}
				if len(s.lines) != 2 || s.lines[1].y != want || s.lines[1].text != "m" {
					t.Fatal("ligne suivante", s.lines)
				}
			}
			if tc.name == "serre" {
				has(t, d, "<w:br/>")
			}
		})
	}
}
