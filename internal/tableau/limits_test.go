package tableau

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCompressed(t *testing.T) {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	if _, e := z.Write([]byte(lattice + at(15, 30, "9"))); e != nil {
		t.Fatal(e)
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	form := strings.Replace(stream(b.String()), "<<", "<< /Filter /FlateDecode /Subtype /Form /Type /XObject /BBox [0 0 300 300]", 1)
	check(t, one(t, customPDF(form, "/X Do")), "|", "9|")
}

func TestInlinePixels(t *testing.T) {
	s := "q BI /W 7 /H 1 /BPC 8 /CS /G ID x EI yy EI Q "
	check(t, one(t, pdf(s+lattice+at(15, 30, "9"))), "|", "9|")
}

func TestOtherRefusals(t *testing.T) {
	for _, tt := range []struct{ s, why string }{
		{lattice + at(6, 30, "9"), "caractère hors des cases"},
		{lattice + at(15, 30, "9") + at(15, 34, "3"), "textes superposés"},
		{"6 w " + lattice + at(103, 30, "8"), "texte à cheval sur un trait"},
		{lattice + "q 10 10 10 20 re W n " + at(18, 25, "7") + "Q", uncertain},
		{lattice + "q 0 0 m 100 90 l 100 0 l h W n " + at(25, 30, "7") + "Q", uncertain},
		{lattice + "q 0 0 m 100 90 l 100 0 l h W n 10 30 m 90 30 l S Q", string(unsupported)},
	} {
		r := read(t, pdf(tt.s))
		if len(r.Issues) != 1 || len(r.Tables) != 0 || r.Issues[0].Reason != tt.why {
			t.Errorf("%s : %+v", tt.s, r)
		}
	}
}

func TestAdjacent(t *testing.T) {
	// Deux chiffres de 6 points se rejoignent sur le filet à 110.
	b := makePDF(strings.Replace(simple, "Helvetica", "Courier", 1), nil, lattice+at(104, 30, "12"))
	r := read(t, b)
	if len(r.Tables) != 0 || len(r.Issues) != 1 || r.Issues[0].Reason != "texte à cheval sur un trait" {
		t.Fatal(r)
	}
}

func TestDoubleHeader(t *testing.T) {
	page := func(v string) string {
		return "10 10 200 120 re 110 10 m 110 90 l 10 50 m 210 50 l 10 90 m 210 90 l S " +
			at(55, 110, "Entretien") + at(15, 70, "Poste") + at(115, 70, "Date") + at(15, 30, "Four") + at(115, 30, v)
	}
	a := one(t, pdf(page("22/02/2026"), page("23/02/2026")))
	check(t, a, "Entretien|", "Poste|Date", "Four|22/02/2026", "Entretien|", "Poste|Date", "Four|23/02/2026")
	if a.Header != 2 || len(a.Merges) != 2 || a.Merges[1].Row != 3 || a.Rows[5][1].Kind != Date {
		t.Fatal(a)
	}
}

func TestSeparate(t *testing.T) {
	part := func(v string) string {
		return lattice + at(15, 70, "Atelier") + at(115, 70, "Stock") + at(15, 30, "Vis") + at(115, 30, v)
	}
	upper := func(v string) string { return "q 1 0 0 1 0 130 cm " + part(v) + "Q " }
	r := read(t, pdf(upper("1")+part("2"), upper("3")+part("4")))
	if len(r.Tables) != 4 || len(r.Issues) != 0 {
		t.Fatal(r)
	}
	check(t, r.Tables[1], "Atelier|Stock", "Vis|2")
	check(t, r.Tables[2], "Atelier|Stock", "Vis|3")
	for _, body := range []string{"1 0 0 1 3 0 cm " + part("2"), strings.Replace(part("2"), "Atelier", "Local", 1)} {
		r = read(t, pdf(part("1"), body))
		if len(r.Tables) != 2 {
			t.Fatal(r)
		}
	}
	r = read(t, pdf(upper("1")+lattice+at(15, 30, "\\201")))
	if len(r.Tables) != 1 || len(r.Issues) != 1 || r.Issues[0].Reason != uncertain {
		t.Fatal(r)
	}
	check(t, r.Tables[0], "Atelier|Stock", "Vis|1")
	r = read(t, pdf(lattice+at(15, 70, "10")+at(115, 30, "12"), lattice+at(15, 70, "10")+at(115, 30, "18")))
	if len(r.Tables) != 2 {
		t.Fatal("fusion sans libellé", r)
	}
}

func TestBoundaries(t *testing.T) {
	if _, e := Extract(context.Background(), make([]byte, (128<<20)+1), Options{}); !errors.Is(e, ErrTooBig) {
		t.Fatal(e)
	}
	r := read(t, pdf(make([]string, 200)...), 200)
	if r.Pages != 1 || len(r.Issues) != 1 || r.Issues[0].Page != 200 {
		t.Fatal(r)
	}
}

func TestLimitsPDF(t *testing.T) {
	var grid strings.Builder
	for i := range 710 {
		fmt.Fprintf(&grid, "%d 0 m %d 2130 l 0 %d m 2130 %d l ", i*3, i*3, i*3, i*3)
	}
	grid.WriteString("S")
	for _, b := range [][]byte{
		build(simple, nil, "", "/MediaBox [0 0 2200 2200]", "", grid.String()),
		pdf("0 0 m " + strings.Repeat("1 1 l ", 200001) + "S"),
		pdf(strings.Repeat("q Q ", 1000001)),
		pdf(strings.Repeat("q ", 257)),
		makePDF(strings.Replace(simple, "<<", "<< /ToUnicode 4 0 R", 1), []string{stream("1 beginbfrange <00000000> <FFFFFFFF> <0031> endbfrange")}, lattice+at(15, 30, "8")),
	} {
		if _, e := Extract(context.Background(), b, Options{}); !errors.Is(e, ErrTooBig) {
			t.Errorf("limite non reconnue : %v", e)
		}
	}
}

func TestCurvesAndSpace(t *testing.T) {
	s := "q 0 0 m 1 2 3 4 5 6 c 10 10 11 11 v 14 14 15 15 y h n Q " + lattice +
		"BT /F 10 Tf -1 Tw 80 Tz 15 30 Td (1 234,56) Tj ET "
	a := one(t, pdf(s))
	check(t, a, "|", "1 234,56|")
	if a.Rows[1][0].Number != "1234.56" {
		t.Fatal(a)
	}
}

func TestSymbols(t *testing.T) {
	for _, tt := range []struct{ name, hex, want string }{
		{"Symbol", "3132B0", "12°"}, {"ZapfDingbats", "33", "✓"},
	} {
		font := "<< /Type /Font /Subtype /Type1 /BaseFont /" + tt.name + " >>"
		check(t, one(t, makePDF(font, nil, lattice+"BT /F 10 Tf 15 30 Td <"+tt.hex+"> Tj ET")), "|", tt.want+"|")
	}
}

// Des éditeurs de relevés tracent chaque filet à travers une découpe en biseau.
func TestBevelledBorders(t *testing.T) {
	line := func(cm string, n int) string {
		return fmt.Sprintf("q %s cm 0 0 m -.25 -.25 l %d.25 -.25 l %d 0 l %d.75 .25 l .25 .25 l h W n .5 w 0 0 m %d 0 l S Q ", cm, n, n, n-1, n)
	}
	var b strings.Builder
	for _, y := range []int{10, 50, 90} {
		for _, x := range []int{10, 110} {
			b.WriteString(line(fmt.Sprintf("1 0 0 1 %d %d", x, y), 100))
		}
	}
	for _, x := range []int{10, 110, 210} {
		for _, y := range []int{10, 50} {
			b.WriteString(line(fmt.Sprintf("0 1 -1 0 %d %d", x, y), 40))
		}
	}
	for _, start := range []string{"0 0 m -.25 -.25 l", "-.25 -.25 m", "0 0 m -.125 -.125 l -.25 -.25 l"} {
		body := strings.ReplaceAll(b.String(), " cm 0 0 m -.25 -.25 l", " cm "+start)
		// Le filet dépasse un peu la découpe, à des positions qui ne tombent pas juste.
		body = strings.ReplaceAll("q 1 0 0 1 .333337 .777771 cm "+body+"Q ", ".5 w 0 0 m", ".5 w -.25 0 m")
		a := one(t, pdf(body+at(15, 70, "Local")+at(115, 70, "Relev\\351")+at(15, 30, "Cave")+at(115, 30, "12,5")))
		check(t, a, "Local|Relevé", "Cave|12,5")
	}
}

func TestInks(t *testing.T) {
	res := "/ColorSpace << /I [/ICCBased 4 0 R] /T [/Separation /Noir /DeviceGray 5 0 R] >> /ExtGState << /N << /ca 0 >> /D << /ca .5 /SMask /None >> >>"
	extra := []string{"<< /N 3 /Length 0 >>\nstream\n\nendstream", "<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >>"}
	cells := at(15, 70, "Local") + at(115, 70, "Nombre") + at(115, 30, "8")
	for _, tt := range []struct{ s, want string }{
		{"/I cs 0 0 0 sc " + at(15, 30, "Cave"), "Cave"},
		{"/I cs 1 1 1 sc " + at(15, 30, "Cave"), ""},
		{"/T cs 0 scn " + at(15, 30, "Cave"), ""},
		{"/N gs " + at(15, 30, "Cave"), ""},
		{"q /D gs 1 0 0 rg 10 10 100 40 re f Q " + at(15, 30, "Cave"), "Cave"},
	} {
		b := build(simple, extra, "", "", res, lattice+cells+"q "+tt.s+"Q")
		check(t, one(t, b), "Local|Nombre", tt.want+"|8")
	}
	for _, s := range []string{
		"/T cs 1 scn " + at(15, 30, "Cave"),                           // teinte inconnue, même sur blanc
		at(15, 30, "Cave") + "/D gs 1 0 0 rg 10 10 100 40 re f",       // sous un voile
		"q /T cs 1 scn 10 10 100 40 re f " + at(15, 30, "Cave") + "Q", // peut-être de la couleur du fond
	} {
		r := read(t, build(simple, extra, "", "", res, lattice+cells+s))
		if len(r.Issues) != 1 || r.Issues[0].Reason != uncertain {
			t.Fatal(s, r)
		}
	}
}
