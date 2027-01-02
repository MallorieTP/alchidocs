package tableau

import (
	"fmt"
	"strings"
	"testing"
)

func stock(a, b, c, d string) string {
	return lattice + at(15, 70, a) + at(115, 70, b) + at(15, 30, c) + at(115, 30, d)
}

func sheetXML(t *testing.T, r Result, n int) string {
	t.Helper()
	checkODS(t, r.Tables)
	data, err := XLSX(r.Tables)
	if err != nil {
		t.Fatal(err)
	}
	return parts(t, data)[fmt.Sprintf("xl/worksheets/sheet%d.xml", n)]
}

func TestB1RepeatedData(t *testing.T) {
	r := read(t, pdf(stock("A12", "B34", "C56", "D78"), stock("A12", "B34", "E90", "F12")))
	if len(r.Issues) != 0 || len(r.Tables) != 2 {
		t.Fatal(r)
	}
	check(t, r.Tables[0], "A12|B34", "C56|D78")
	check(t, r.Tables[1], "A12|B34", "E90|F12")
	if !strings.Contains(sheetXML(t, r, 2), ">A12</t>") {
		t.Fatal("ligne absente")
	}
}

func TestB2Decimal(t *testing.T) {
	for _, v := range []string{"1,234", "1,23"} {
		r := read(t, pdf(at(20, 120, "Masses en kg")+stock("Article", "Valeur", "Bois", v), at(20, 120, "Prix")+stock("Article", "Valeur", "Vis", "12.50")))
		if len(r.Tables) != 2 || len(r.Issues) != 0 || r.Tables[1].Rows[1][1].Number != "12.50" {
			t.Error(r)
			continue
		}
		if v == "1,234" && (r.Tables[0].Rows[1][1].Kind != Text || !strings.Contains(sheetXML(t, r, 1), ">1,234</t>")) {
			t.Error(r)
		}
	}
}

func TestB3SmallDigits(t *testing.T) {
	for _, attrs := range []string{"", "/UserUnit 12"} {
		a := one(t, buildPages(simple, nil, "", "", "", attrs, lattice+"BT /F .8 Tf 20 30 Td (11) Tj ET"))
		if a.Rows[1][0].Number != "11" {
			t.Error(attrs, a)
		}
	}
}

func TestB4Spaces(t *testing.T) {
	for _, s := range []string{"[(12 ) (34)] TJ", "(12 ) Tj (34) Tj", "[(12) -278 (34)] TJ"} {
		a := one(t, pdf(lattice+"BT /F 10 Tf 60 Tz 20 30 Td "+s+" ET"))
		if c := a.Rows[1][0]; c.Kind != Text || c.Text != "12 34" {
			t.Error(s, c)
		}
	}
}

func TestB5Rise(t *testing.T) {
	for _, v := range []string{"2", "234"} {
		r := read(t, pdf(lattice+"BT /F 10 Tf 20 30 Td (10) Tj 2.5 Ts ("+v+") Tj ET"))
		if len(r.Tables) != 1 || len(r.Issues) != 0 || r.Tables[0].Rows[1][0].Kind != Text || !strings.Contains(sheetXML(t, r, 1), ">10 "+v+"</t>") {
			t.Error(r)
		}
	}
}

func refused(t *testing.T, b []byte, why string) {
	t.Helper()
	r := read(t, b)
	if len(r.Tables) != 0 || len(r.Issues) != 1 || !strings.Contains(r.Issues[0].Reason, why) {
		t.Error(r)
	}
}

func TestB6Continuous(t *testing.T) {
	// La même coupure au bord extérieur ferait perdre le dernier chiffre.
	refused(t, pdf(lattice+"BT /F 10 Tf 1.8 Tc 203.54 30 Td (12) Tj ET"), "trait")
	for _, s := range []string{"(12) Tj", "[(1) (2)] TJ"} {
		refused(t, pdf(lattice+"BT /F 10 Tf 1.8 Tc 103.54 30 Td "+s+" ET"), "trait")
	}
	check(t, one(t, pdf(lattice+"BT /F 10 Tf 20 30 Td [(12) -9000 (34)] TJ ET")), "|", "12|34")
}

func TestB7Transparent(t *testing.T) {
	res := "/ExtGState << /Z << /ca 0 /CA 0 >> >>"
	a := one(t, build(simple, nil, "", "", res, lattice+"q /Z gs BT /F 10 Tf 2 Tr 20 30 Td (789) Tj ET Q "+at(120, 30, "7")))
	check(t, a, "|", "|7")
}

func TestB8White(t *testing.T) {
	for _, s := range []string{"1 sc", "/Gris cs 1 sc", "1 SC 1 Tr"} {
		a := one(t, build(simple, nil, "", "", "/ColorSpace << /Gris /DeviceGray >>", lattice+"q "+s+" "+at(20, 30, "456")+"Q "+at(120, 30, "7")))
		if a.Rows[1][0].Kind != Empty {
			t.Error(s, a)
		}
	}
}

func TestB9Image(t *testing.T) {
	refused(t, pdf(lattice+at(20, 30, "987")+"q 30 0 0 15 18 28 cm BI /W 1 /H 1 /BPC 8 /CS /G ID \xff EI Q"), uncertain)
}

func TestB10EvenOdd(t *testing.T) {
	refused(t, pdf(lattice+at(20, 30, "85")+at(120, 30, "7")+"q 1 g 10 10 100 40 re 10 10 100 40 re f* Q"), uncertain)
}

func TestB11BrokenClip(t *testing.T) {
	refused(t, pdf("10 10 200 80 re 110 50 m 110 90 l 10 50 m 210 50 l S q 109 10 2 1 re 109 49 2 1 re W n 110 10 m 110 50 l S Q "+at(20, 30, "85")+at(120, 30, "7")), string(unsupported))
}

func TestB12Type3(t *testing.T) {
	f := "<< /Type /Font /Subtype /Type3 /Encoding << /Differences [49 /one] >> /FirstChar 49 /LastChar 49 /Widths [600] /FontMatrix [.001 0 0 .001 0 0] /FontBBox [0 0 600 700] /CharProcs << /one 4 0 R >> >>"
	form := strings.Replace(stream(at(120, 30, "7")), "<<", "<< /Type /XObject /Subtype /Form /BBox [0 0 300 300] /Resources << /Font << /F "+simple+" >> >>", 1)
	refused(t, build(f, []string{stream("600 0 d0"), form}, "", "", "/XObject << /X 5 0 R >>", lattice+at(20, 30, "1")+"/X Do"), "Type3")
}

func TestB13Contradiction(t *testing.T) {
	f := strings.Replace(simple, "<<", "<< /ToUnicode 4 0 R", 1)
	cmap := stream("1 begincodespacerange <00> <FF> endcodespacerange 1 beginbfchar <31> <0039> endbfchar")
	refused(t, makePDF(f, []string{cmap}, lattice+at(20, 30, "1")), "ToUnicode")
	f = strings.Replace(f, "<<", "<< /FontDescriptor << /FontFile 5 0 R >>", 1)
	refused(t, makePDF(f, []string{cmap, stream("x")}, lattice+at(20, 30, "1")), "ToUnicode")
	for _, desc := range []string{"", "/FontDescriptor << /FontFile2 5 0 R >>"} {
		f = "<< /Type /Font /Subtype /TrueType /BaseFont /Lecture /Encoding << /Differences [49 /one] >> /FirstChar 49 /Widths [556] /ToUnicode 4 0 R " + desc + " >>"
		refused(t, makePDF(f, []string{cmap, stream("x")}, lattice+at(20, 30, "1")), "ToUnicode")
	}
}

func TestI1Identifiers(t *testing.T) {
	for _, title := range []string{"Code client", "N\\260 de lot", "S\\351rie outil", "R\\351f. atelier", "Num\\351ro", "Compte", "SIRET", "SIREN", "IBAN", "Matricule", "Lot", "Identifiant local", "T\\351l\\351phone fixe", "Code postal"} {
		body := "10 10 200 120 re 110 10 m 110 130 l 10 50 m 210 50 l 10 90 m 210 90 l S " + at(15, 110, title) + at(115, 110, "Stock") + at(15, 70, "123 456 789") + at(15, 30, "234 567 890")
		a := one(t, pdf(body))
		if a.Rows[1][0].Kind != Text || a.Rows[2][0].Kind != Text {
			t.Error(title, a.Rows[1][0])
		}
	}
	a := one(t, pdf(stock("Lotissement", "Stock", "123", "7")))
	if a.Rows[1][0].Kind != Number {
		t.Fatal(a)
	}
}

func TestI2Partial(t *testing.T) {
	refused(t, pdf(lattice+at(20, 30, "8")+"q 1 g 18 32 30 6 re f Q"), uncertain)
}

func TestI3Uniform(t *testing.T) {
	body := "q .9 g 10 10 100 40 re 110 10 100 40 re 10 50 100 40 re 110 50 100 40 re f Q " + strings.TrimPrefix(stock("Atelier", "Stock", "Vis", "12"), lattice)
	r := read(t, pdf(body))
	if len(r.Tables) > 0 {
		t.Fatal(r)
	}
}

func TestI3AdjacentFills(t *testing.T) {
	for _, tone := range []string{".9", ".6"} {
		body := "q .9 g 10 10 100 40 re f 110 50 100 40 re f " + tone + " g 110 10 100 40 re f 10 50 100 40 re f Q " + strings.TrimPrefix(stock("Atelier", "Stock", "Vis", "12"), lattice)
		if tone == ".9" {
			if r := read(t, pdf(body)); len(r.Tables) != 0 {
				t.Fatal(r)
			}
		} else {
			check(t, one(t, pdf(body)), "Atelier|Stock", "Vis|12")
		}
	}
}

func TestI2Touching(t *testing.T) {
	refused(t, pdf(lattice+at(20, 30, "8")+"q 1 g 18 37.5 30 6 re f Q"), uncertain)
}

func TestB11Concave(t *testing.T) {
	refused(t, pdf("10 10 200 80 re 110 50 m 110 90 l 10 50 m 210 50 l S q 109 10 m 111 10 l 111 50 l 109 50 l 110.5 30 l h W n 110 10 m 110 50 l S Q "+at(20, 30, "8")), string(unsupported))
}

func TestI6Cache(t *testing.T) {
	f := strings.Replace(simple, "<<", "<< /ToUnicode 4 0 R", 1)
	body := lattice + at(20, 30, "1")
	r := read(t, makePDF(f, []string{stream("/Base usecmap")}, body, body))
	if len(r.Issues) != 2 || r.Issues[0].Reason != uncertain || r.Issues[1].Reason != uncertain {
		t.Error(r)
	}
	// Même ressource sélectionnée hors grille, avant tout appel à glyph.
	body = lattice + "BT /F 10 Tf ET"
	r = read(t, makePDF(f, []string{stream("/Base usecmap")}, body, body))
	if len(r.Issues) != 2 || r.Issues[0].Reason != uncertain || r.Issues[1].Reason != uncertain {
		t.Error(r)
	}
}

func TestUnsupportedFontOps(t *testing.T) {
	for _, s := range []string{"600 0 d0 ", "600 0 0 0 600 700 d1 "} {
		refused(t, pdf(s+lattice+at(20, 30, "7")), string(unsupported))
	}
	f := "<< /Type /Font /Subtype /Type0 /Encoding /Identity-V /DescendantFonts [<< /DW 500 >>] >>"
	refused(t, makePDF(f, nil, lattice+"BT /F 10 Tf ET"), "Type0")
}

func TestReports(t *testing.T) {
	for _, title := range []string{"Pr\\352ts 2024", "Quantit\\351"} {
		a := one(t, pdf(stock("Section", title, "Lecture", "14"), stock("Section", title, "Jeunesse", "35")))
		if len(a.Rows) != 4 || a.Rows[3][1].Number != "35" {
			t.Fatal(a)
		}
	}
	a := one(t, pdf(stock("R\\351f\\351rence", "Quantit\\351", "102", "14"), stock("R\\351f\\351rence", "Quantit\\351", "103", "35")))
	if a.Rows[1][0].Kind != Text || a.Rows[3][0].Kind != Text {
		t.Fatal(a)
	}
	page := func(item, day, v string) string {
		return "10 10 270 80 re 100 10 m 100 90 l 190 10 m 190 90 l 10 50 m 280 50 l S " +
			at(15, 70, "\\311v\\350nement") + at(105, 70, "Date") + at(195, 70, "Montant") + at(15, 30, item) + at(105, 30, day) + at(195, 30, v)
	}
	r := read(t, pdf(page("123", "01/02/2026", "1,234"), page("004", "03/02/2026", "12.50"), page("456", "05/02/2026", "8")))
	if len(r.Tables) != 1 || len(r.Issues) != 0 || len(r.Tables[0].Rows) != 6 {
		t.Fatal(r)
	}
	for i := 1; i < 6; i += 2 {
		row := r.Tables[0].Rows[i]
		if row[0].Kind != Text || row[1].Kind != Date {
			t.Fatal(row)
		}
	}
	xml := sheetXML(t, r, 1)
	for _, want := range []string{">123</t>", ">004</t>", ">456</t>", ">1,234</t>", "<v>12.50</v>"} {
		if !strings.Contains(xml, want) {
			t.Error(want)
		}
	}
}

func TestPaintOrder(t *testing.T) {
	res := "/ExtGState << /D << /ca .5 >> >> /Shading << /H << /ShadingType 2 /BBox [18 32 48 38] >> >>"
	for _, alpha := range []string{"", "/D gs "} {
		body := "q " + alpha + "0 .4 .8 rg 10 50 200 40 re f .9 g 10 10 200 40 re f Q " + stock("Local", "Degr\\351s", "Cave", "12,5")
		check(t, one(t, build(simple, nil, "", "", res, body)), "Local|Degrés", "Cave|12,5")
	}
	body := lattice + at(20, 30, "987") + at(120, 30, "7")
	for _, mask := range []string{"/H sh", "q /D gs 1 g 18 28 30 15 re f Q", "q 1 g 18 28 m 48 28 l 48 42 l h f Q"} {
		refused(t, build(simple, nil, "", "", res, body+mask), uncertain)
	}
	check(t, one(t, pdf(body+"q 1 g 18 28 30 15 re f Q")), "|", "|7")
	img := strings.Replace(stream("x"), "<<", "<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8", 1)
	refused(t, customPDF(img, body+"q 30 0 0 15 18 28 cm /X Do Q"), uncertain)
}

func TestContributingInk(t *testing.T) {
	check(t, one(t, pdf(lattice+"q 1 g 0 G BT /F 10 Tf 2 Tr 20 30 Td (789) Tj ET Q "+at(120, 30, "7"))), "|", "789|7")
	res := "/ExtGState << /F << /CA 0 >> /S << /ca 0 >> >>"
	for _, state := range []string{"/F", "/S"} {
		for _, ink := range []string{"1 g 0 G", "0 g 1 G"} {
			body := lattice + "q " + state + " gs " + ink + " BT /F 10 Tf 2 Tr 20 30 Td (789) Tj ET Q " + at(120, 30, "7")
			a := one(t, build(simple, nil, "", "", res, body))
			want := "789"
			if (state == "/F") == (ink == "1 g 0 G") {
				want = ""
			}
			check(t, a, "|", want+"|7")
		}
	}
}

func TestMaskedDigits(t *testing.T) {
	// Un cache sur le premier chiffre ne doit pas transformer 987 en 87.
	refused(t, pdf(lattice+"BT /F 10 Tf 1 Tc 20 30 Td (987) Tj ET q 1 g 18 28 8 15 re f Q "+at(120, 30, "7")), uncertain)
}

func TestContinuousRow(t *testing.T) {
	check(t, one(t, pdf(lattice+"BT /F 10 Tf 20 30 Td (12                               34) Tj ET")), "|", "12|34")
	check(t, one(t, pdf(lattice+"BT /F 10 Tf 95 Tc 20 30 Td (12) Tj ET")), "|", "1|2")
}
