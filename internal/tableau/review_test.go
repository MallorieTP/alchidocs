package tableau

import (
	"fmt"
	"strings"
	"testing"
)

func wantCells(t *testing.T, data []byte, sheets ...map[string]string) {
	t.Helper()
	r := read(t, data)
	if len(r.Issues) != 0 || len(r.Tables) != len(sheets) {
		t.Fatalf("%d feuille(s), anomalies %v", len(r.Tables), r.Issues)
	}
	for i, want := range sheets {
		got := readCells(t, sheetXML(t, r, i+1))
		for ref, v := range want {
			if got[ref] != v {
				t.Errorf("feuille %d, %s : %q au lieu de %q", i+1, ref, got[ref], v)
			}
		}
	}
}

func TestRepeatedCodes(t *testing.T) {
	wantCells(t, pdf(stock("A12", "B34", "C56", "14"), stock("A12", "B34", "E90", "35")),
		map[string]string{"A1": "inlineStr:A12", "B2": "n:14"}, map[string]string{"A1": "inlineStr:A12", "B1": "inlineStr:B34", "B2": "n:35"})
}

func TestHeaderFont(t *testing.T) {
	bold := strings.Replace(simple, "Helvetica", "Helvetica-Bold", 1)
	page := func(v string) string {
		return lattice + strings.ReplaceAll(at(15, 70, "Poste")+at(115, 70, "Jour"), "/F ", "/B ") + at(15, 30, "Four") + at(115, 30, v)
	}
	wantCells(t, buildPages(simple, nil, "", "", "", "/Resources << /Font << /F 3 0 R /B "+bold+" >> >>", page("Lundi"), page("Mardi")), map[string]string{"B2": "inlineStr:Lundi", "B3": "inlineStr:Mardi"})
}

func TestMovedSpace(t *testing.T) {
	for _, move := range []string{"12.62 0 Td", "1 0 0 1 32.62 30 Tm", "ET BT /F 10 Tf 32.62 30 Td"} {
		wantCells(t, pdf(lattice+"BT /F 10 Tf -1.28 Tw 20 30 Td (12 ) Tj "+move+" (34) Tj ET"), map[string]string{"A2": "inlineStr:12 34"})
	}
}

func TestMovedBorder(t *testing.T) {
	for _, x := range []string{"203.54", "103.54", "3.54"} {
		refused(t, pdf(lattice+"BT /F 10 Tf "+x+" 30 Td (1) Tj 7.36 0 Td (2) Tj ET"), "trait")
	}
	check(t, one(t, pdf(lattice+"BT /F 10 Tf 101.44 30 Td (1) Tj 11.56 0 Td (2) Tj ET")), "|", "1|2")
}

func TestBlend(t *testing.T) {
	for _, mode := range []string{"Multiply", "Normal", "Compatible"} {
		b := build(simple, nil, "", "", "/ExtGState << /M << /BM /"+mode+" >> >>", lattice+at(20, 30, "987")+at(120, 30, "7")+"q /M gs 1 g 18 28 30 15 re f Q")
		if mode == "Multiply" {
			refused(t, b, uncertain)
		} else {
			check(t, one(t, b), "|", "|7")
		}
	}
}

func TestCodeYear(t *testing.T) {
	wantCells(t, pdf(stock("Code client", "2026", "123 456 789", "14")), map[string]string{"A2": "inlineStr:123 456 789", "B2": "n:14"})
}

func TestNearlyTwice(t *testing.T) {
	refused(t, pdf("10 10 200 80 re 110 50 m 110 90 l 10 50 m 210 50 l S q 109 10 m 111 10 l 110 50 l 109.00001 10.00001 l 111.00001 10.00001 l 110.00001 50.00001 l h W* n 110 10 m 110 50 l S Q "+at(20, 30, "8")), string(unsupported))
}

func TestDistantValues(t *testing.T) {
	wantCells(t, pdf(lattice+at(15, 30, "1")+at(75, 30, "234")+at(115, 30, "1")+at(124, 30, "234")), map[string]string{"A2": "inlineStr:1  234", "B2": "n:1234"})
}

func TestGroupRules(t *testing.T) {
	wantCells(t, pdf(lattice+"60 10 .5 40 re 60 50 .5 40 re f "+at(15, 30, "1")+at(75, 30, "234")), map[string]string{"A2": "n:1", "B2": "n:234", "C2": ":"})
}

func TestAppearance(t *testing.T) {
	form := strings.Replace(stream("1 g 0 0 40 20 re f 0 g "+at(5, 5, "987")), "<<", "<< /Type /XObject /Subtype /Form /BBox [0 0 40 20] /Matrix [2 0 0 2 12 6] /Resources << /Font << /F 3 0 R >> >>", 1)
	wantCells(t, buildPages(simple, []string{form}, "", "", "", "/Annots [<< /Subtype /Widget /FT /Tx /V (987) /Rect [15 25 55 45] /AP << /N 4 0 R >> >>]", lattice+at(120, 30, "7")), map[string]string{"A2": "n:987", "B2": "n:7"})
	makePage := func(attrs string) []byte {
		return buildPages(simple, []string{form, "<< /V (987) /FT /Tx >>"}, "", "", "", "/Annots [<< "+attrs+" >>]", lattice+at(120, 30, "7")+at(20, 30, "8"))
	}
	for _, kind := range []string{"Widget /Parent 5 0 R", "FreeText", "Stamp"} {
		for _, ap := range []string{"/N 4 0 R", "/N << /On 4 0 R >>"} {
			wantCells(t, makePage("/Subtype /"+kind+" /Rect [15 25 55 45] /AS /On /AP << "+ap+" >>"), map[string]string{"A2": "n:987", "B2": "n:7"})
		}
	}
	for _, s := range []string{"Widget /Parent 5 0 R", "Widget /V (987)", "Stamp /AP << /N << /On 4 0 R >> >> /AS /Off", "FreeText /AP << /N 5 0 R >>"} {
		refused(t, makePage("/Subtype /"+s+" /Rect [15 25 55 45]"), "annotation")
	}
	for _, s := range []string{"Widget /F 2", "Widget /F 32", "Link", "Popup"} {
		check(t, one(t, makePage("/Subtype /"+s+" /Rect [15 25 55 45] /AP << /N 4 0 R >>")), "|", "8|7")
	}
	check(t, one(t, makePage("/Subtype /Widget /Parent 5 0 R /Rect [15 225 55 245]")), "|", "8|7")
}

func TestCellImage(t *testing.T) {
	body := lattice + at(120, 30, "7")
	// 987 en noir sur blanc, trois colonnes de pixels par chiffre.
	pixels := "\x11\x1f\x55\xdf\x11\x1f\xdd\x7f\x11\x7f"
	raster := strings.Replace(stream(pixels), "<<", "<< /Type /XObject /Subtype /Image /Width 11 /Height 5 /ColorSpace /DeviceGray /BitsPerComponent 1", 1)
	refused(t, customPDF(raster, body+"q 30 0 0 15 18 28 cm /X Do Q"), "image dans le tableau")
	img := func(m string) string { return "q " + m + " cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q " }
	refused(t, pdf(body+img("30 0 0 15 18 28")), "image dans le tableau")
	refused(t, pdf(img("30 0 0 15 18 28")+body), "image dans le tableau")
	check(t, one(t, pdf(body+img("30 0 0 15 18 128"))), "|", "|7")
	check(t, one(t, pdf(img("300 0 0 300 0 0")+body)), "|", "|7")
}

func TestTextMask(t *testing.T) {
	refused(t, pdf(lattice+at(120, 30, "7")+"q BT /F 10 Tf 7 Tr 20 30 Td (987) Tj ET 0 g 18 28 30 15 re f Q"), uncertain)
}

func TestJoinedDates(t *testing.T) {
	wantCells(t, pdf(stock("Date", "Montant", "09/04/2026", "14"), stock("Date", "Montant", "09/23/2026", "35")), map[string]string{"A2": "inlineStr:09/04/2026", "A3": "inlineStr:Date", "A4": "inlineStr:09/23/2026", "B4": "n:35"})
}

func TestImplicitClip(t *testing.T) {
	for _, path := range []string{"10 10 m 210 10 l 210 90 l 10 90 l", "10 10 200 80 re h"} {
		t.Run(path, func(t *testing.T) { check(t, one(t, pdf("q "+path+" W n "+lattice+at(15, 30, "7")+"Q")), "|", "7|") })
	}
}

func TestGroupBackground(t *testing.T) {
	check(t, one(t, pdf("q .9 g 10 50 100 40 re 110 50 100 40 re f Q "+stock("Rayon", "Effectif", "Lecture", "14"))), "Rayon|Effectif", "Lecture|14")
}

func TestDecoration(t *testing.T) {
	f := "<< /Type /Font /Subtype /Type3 /Encoding << /Differences [49 /one] >> /FirstChar 49 /LastChar 49 /Widths [600] /FontMatrix [.001 0 0 .001 0 0] /FontBBox [0 0 600 700] /CharProcs << /one 4 0 R >> >>"
	for name, paint := range map[string]string{"Type3": "BT /D 10 Tf (1) Tj ET", "masque": "/M gs 0 0 10 10 re f", "fusion": "/T gs 0 0 10 10 re f"} {
		t.Run(name, func(t *testing.T) {
			page := func(y string) []byte {
				return buildPages(simple, []string{stream("600 0 d0 0 0 600 700 re f"), f}, "", "", "", "/Resources << /Font << /F 3 0 R /D 5 0 R >> /ExtGState << /M << /SMask << /S /Alpha >> >> /T << /BM /Multiply >> >> >>", lattice+at(120, 30, "7")+"q 1 0 0 1 20 "+y+" cm "+paint+" Q")
			}
			check(t, one(t, page("180")), "|", "|7")
			reason := uncertain
			if name == "Type3" {
				reason = "Type3"
			}
			refused(t, page("30"), reason)
		})
	}
}

func TestLocalUncertainty(t *testing.T) {
	body := lattice + at(120, 30, "7")
	outer := "q 1 0 0 1 0 130 cm " + lattice + at(120, 30, "8") + "Q "
	form := strings.Replace(stream(at(5, 5, "987")+"opInconnu"), "<<", "<< /Type /XObject /Subtype /Form /BBox [0 0 40 20]", 1)
	for _, y := range []string{"25", "250"} {
		top := "45"
		if y == "250" {
			top = "270"
		}
		r := read(t, buildPages(simple, []string{form}, "", "", "", "/Annots [<< /Subtype /Stamp /Rect [15 "+y+" 55 "+top+"] /AP << /N 4 0 R >> >>]", body+outer))
		if y == "25" {
			if len(r.Issues) != 1 || !strings.Contains(r.Issues[0].Reason, "annotation") || len(r.Tables) != 1 {
				t.Fatal(r)
			}
		} else if len(r.Issues) != 0 || len(r.Tables) != 2 {
			t.Fatal(r)
		}
		check(t, r.Tables[0], "|", "|8")
	}
}

func TestOutsidePaint(t *testing.T) {
	body := lattice + at(120, 30, "7")
	for name, paint := range map[string]string{
		"groupe":  "20 180 20 10 re f",
		"decoupe": "BT /F 10 Tf 7 Tr 20 180 Td (987) Tj ET 0 0 300 300 re f",
		"masque":  "0 180 20 10 re 250 20 20 10 re f",
	} {
		t.Run(name, func(t *testing.T) {
			var b []byte
			switch name {
			case "groupe":
				f := strings.Replace(stream(paint), "<<", "<< /Type /XObject /Subtype /Form /BBox [0 0 300 300] /Group << /S /Transparency >>", 1)
				b = customPDF(f, body+"/X Do")
			case "masque":
				b = build(simple, nil, "", "", "/ExtGState << /M << /SMask << /S /Alpha >> >> >>", body+"q /M gs "+paint+" Q")
			default:
				b = pdf(body + "q " + paint + " Q")
			}
			check(t, one(t, b), "|", "|7")
		})
	}
}

func TestImageOrder(t *testing.T) {
	img := "q 200 0 0 80 10 10 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q "
	refused(t, pdf(lattice+img+at(120, 30, "7")), "image dans le tableau")
	refused(t, pdf(at(120, 30, "7")+img+lattice), "image dans le tableau")
	check(t, one(t, pdf(img+lattice+at(120, 30, "7"))), "|", "|7")
	// Seule l'enveloppe couvre tout le tableau.
	refused(t, pdf(strings.Replace(img, "200 0 0 80", "160 0 40 80", 1)+lattice+at(120, 30, "7")), "image dans le tableau")
}

func TestEmptyAppearance(t *testing.T) {
	form := strings.Replace(stream("q Q"), "<<", "<< /Type /XObject /Subtype /Form /BBox [0 0 40 20]", 1)
	refused(t, buildPages(simple, []string{form}, "", "", "", "/Annots [<< /Subtype /Widget /V (987) /Rect [15 25 55 45] /AP << /N 4 0 R >> >>]", lattice+at(120, 30, "7")), "annotation")
}

func TestUnknownDecoration(t *testing.T) {
	f := "<< /Type /Font /Subtype /Type3 /FontBBox [0 0 0 0] >>"
	body := lattice + at(120, 30, "7")
	page := func(op string) []byte {
		return buildPages(simple, nil, "", "", "", "/Resources << /Font << /F 3 0 R /D "+f+" >> >>", body+"BT /D 10 Tf 20 180 Td "+op+" ET")
	}
	check(t, one(t, page("")), "|", "|7")
	refused(t, page("(1) Tj"), "Type3")
}

func TestManyGroupedRules(t *testing.T) {
	// Plusieurs milliers de rectangles sur une même bande, sans intersection.
	const n = 5000
	var body strings.Builder
	for i := range n {
		fmt.Fprintf(&body, "%d 150 1 10 re ", 2*i)
	}
	check(t, one(t, pdf(body.String()+"f "+lattice+at(120, 30, "7"))), "|", "|7")
}

func TestBoldAmounts(t *testing.T) {
	bold := strings.Replace(simple, "Helvetica", "Helvetica-Bold", 1)
	page := func(first, second string) string {
		return lattice + strings.ReplaceAll(at(15, 70, "Forfait")+at(115, 70, first), "/F ", "/B ") + at(15, 30, "Trajet") + at(115, 30, second)
	}
	for _, first := range []string{"50", "A12", "50 EUR", "2000 EUR", "EUR 2000", "Euros 2000", "Total $2000", "Total EUR 2000", "Total CAD 2000", "Total francs 2000", "Total : 2000", "ABC123", "Lot 4"} {
		r := read(t, buildPages(simple, nil, "", "", "", "/Resources << /Font << /F 3 0 R /B "+bold+" >> >>", page(first, "12"), page(first, "18")))
		n := 0
		for _, v := range r.Tables {
			n += len(v.Rows)
		}
		if n != 4 {
			t.Fatal(first, r)
		}
	}
}

func TestTextOnPicture(t *testing.T) {
	picture := "q 220 0 0 100 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /G ID \x10 EI Q "
	check(t, one(t, pdf(picture+lattice+at(15, 30, "Tarif")+at(115, 30, "7"))), "|", "Tarif|7")
	refused(t, pdf(picture+lattice+at(15, 30, "Tarif")+"q 1 g "+at(115, 30, "7")+"Q"), uncertain)
	// Un aplat entre l'image et le texte redonne un fond connu.
	check(t, one(t, pdf(picture+"q 0 g 10 10 200 80 re f Q 1 G "+lattice+"q 1 g "+at(15, 30, "Tarif")+at(115, 30, "7")+"Q")), "|", "Tarif|7")
}

func TestAmericanDates(t *testing.T) {
	for _, v := range [][4]string{
		{"Date \\(MM/DD/YYYY\\)", "Montant", "09/04/2026", "14"},
		{"Date", "Solde", "09/04/2026", "1,169.28"},
		{"Date", "Solde", "09/04/2026", "$1,169.28"},
		{"Date", "Solde", "09/04/2026", "USD 1,169.28"},
		{"Date", "Amount", "09/04/2026", "14.00"},
	} {
		got := one(t, pdf(stock(v[0], v[1], v[2], v[3]))).Rows[1][0]
		if got.Kind != Text || got.Text != "09/04/2026" {
			t.Fatal(v, got)
		}
	}
	for _, v := range [][4]string{
		{"Date \\(jj/mm/aaaa\\)", "Montant", "09/04/2026", "14"},
		{"Date", "Montant", "09/04/2026", "1 169,28"},
		{"Date", "Montant", "09/04/2026", "1169.28"},
		{"Date", "Amount", "23/04/2026", "1,169.28"},
	} {
		if got := one(t, pdf(stock(v[0], v[1], v[2], v[3]))).Rows[1][0]; got.Kind != Date {
			t.Fatal(v, got)
		}
	}
}

// L'indice américain ne se voit que sur une page, la date ambiguë sur une autre.
func TestAmericanDatesAcrossPages(t *testing.T) {
	for _, pages := range [][2][2]string{
		{{"09/04/2026", "14.00"}, {"Fin", "1,169.28"}},
		{{"Report", "1,169.28"}, {"09/04/2026", "14.00"}},
		{{"09/04/2026", "14.00"}, {"09/05/2026", "$1,169.28"}},
		{{"09/04/2026", "$14.00"}, {"2026-09-30", "35"}},
		{{"09/04/2026", "14"}, {"Date \\(MM/DD/YYYY\\)", "35"}},
	} {
		r := read(t, pdf(stock("Date", "Solde", pages[0][0], pages[0][1]), stock("Date", "Solde", pages[1][0], pages[1][1])))
		seen := 0
		for _, v := range r.Tables {
			for _, row := range v.Rows {
				if row[0].Text == "09/04/2026" {
					seen++
					if row[0].Kind != Text {
						t.Fatal(pages, row[0])
					}
				}
			}
		}
		if seen != 1 {
			t.Fatal(pages, r)
		}
	}
}

// Un seul jour après le 12 suffit à prouver l'ordre français, même sur une autre page.
func TestFrenchDatesAcrossPages(t *testing.T) {
	r := read(t, pdf(stock("Date", "Solde", "09/04/2026", "1,169.28"), stock("Date", "Solde", "23/04/2026", "14.00")))
	for _, v := range r.Tables {
		for _, row := range v.Rows[1:] {
			if row[0].Text == "Date" {
				continue
			}
			if row[0].Kind != Date || row[0].Date.Month() != 4 {
				t.Fatal(row[0])
			}
		}
	}
}

func TestYearInHeader(t *testing.T) {
	a := one(t, pdf(stock("Section", "Lectures 2026", "Jeunesse", "14"), stock("Section", "Lectures 2026", "Romans", "35")))
	check(t, a, "Section|Lectures 2026", "Jeunesse|14", "Section|Lectures 2026", "Romans|35")
}

func TestDateTitles(t *testing.T) {
	for title, want := range map[string]Kind{"Code MM/DD/YY": Text, "Lot YYYY-MM-DD": Date, "Code JJ/MM/AA": Date} {
		r := read(t, pdf(stock(title, "Lot", "B7", "C4"), stock("Date", "Solde", "09/04/2026", "14")))
		if len(r.Tables) != 2 || r.Tables[1].Rows[1][0].Kind != want {
			t.Fatal(title, r)
		}
	}
}
