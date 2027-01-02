package tableau

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const simple = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
const lattice = "10 10 200 80 re 110 10 m 110 90 l 10 50 m 210 50 l S "

func stream(body string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(body), body)
}

func makePDF(font string, extra []string, pages ...string) []byte {
	return build(font, extra, "", "", "", pages...)
}

func build(font string, extra []string, catalog, parent, resources string, pages ...string) []byte {
	return buildPages(font, extra, catalog, parent, resources, "", pages...)
}

func buildPages(font string, extra []string, catalog, parent, resources, pageAttrs string, pages ...string) []byte {
	var kids strings.Builder
	objects := append([]string{"<< /Type /Catalog /Pages 2 0 R " + catalog + " >>", "", font}, extra...)
	for _, s := range pages {
		n := len(objects) + 1
		fmt.Fprintf(&kids, "%d 0 R ", n)
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R %s >>", n+1, pageAttrs), stream(s))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] /MediaBox [0 0 300 300] "+parent+" /Resources << "+resources+" /Font << /F 3 0 R >> >> >>", len(pages), kids.String())
	var b bytes.Buffer
	b.WriteString("%PDF-1.6\n")
	var offsets []int
	for i, o := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, n := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return b.Bytes()
}

func pdf(s ...string) []byte       { return makePDF(simple, nil, s...) }
func at(x, y int, s string) string { return fmt.Sprintf("BT /F 10 Tf %d %d Td (%s) Tj ET ", x, y, s) }
func read(t testing.TB, b []byte, pages ...int) Result {
	t.Helper()
	r, e := Extract(context.Background(), b, Options{pages})
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func one(t testing.TB, b []byte) Table {
	t.Helper()
	r := read(t, b)
	if len(r.Tables) != 1 || len(r.Issues) > 0 {
		t.Fatalf("résultat %+v", r)
	}
	return r.Tables[0]
}

func check(t testing.TB, a Table, want ...string) {
	t.Helper()
	var got []string
	for _, row := range a.Rows {
		var v []string
		for _, c := range row {
			v = append(v, c.Text)
		}
		got = append(got, strings.Join(v, "|"))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lu %q attendu %q", got, want)
	}
}

func TestPositions(t *testing.T) {
	body := "10 10 270 120 re 100 10 m 100 130 l 190 10 m 190 130 l 10 50 m 280 50 l 10 90 m 280 90 l S " +
		at(15, 110, "Stock") + at(15, 70, "Vis") + at(105, 30, "16") + at(105, 110, "Quantit\\351") + at(195, 70, "12 %") + at(195, 110, "Taux") + at(15, 30, "Bois")
	for _, m := range []string{"", "1 .08 .1 1 0 0 cm ", ".8 0 0 .8 10 30 cm "} {
		a := one(t, pdf(m+body))
		check(t, a, "Stock|Quantité|Taux", "Vis||12 %", "Bois|16|")
		if a.Header != 1 || a.Rows[2][1].Number != "16" || !a.Rows[1][2].Percent || a.Rows[1][1].Kind != Empty || a.Rows[2][2].Kind != Empty {
			t.Fatal(a)
		}
	}
}

func TestPaint(t *testing.T) {
	for _, paint := range []string{"S", "s", "f", "F", "f*", "B", "B*", "b", "b*"} {
		var b strings.Builder
		for _, x := range []int{10, 110, 210} {
			fmt.Fprintf(&b, "%d 10 .6 80 re %s ", x, paint)
		}
		for _, y := range []int{10, 50, 90} {
			fmt.Fprintf(&b, "10 %d 200 .6 re %s ", y, paint)
		}
		check(t, one(t, pdf(b.String()+at(15, 30, "24"))), "|", "24|")
	}
	s := "0.5 w 10 10 200 80 re S 110 10 m 110 49 l S 110.2 50 m 110.2 90 l S 10 50 m 210 50 l S "
	check(t, one(t, pdf(s+at(180, 30, "43"))), "|", "|43")
}

func TestText(t *testing.T) {
	s := lattice + "BT /F 10 Tf 0 Tc 1 Tw 100 Tz 12 TL 1 Ts 0 Tr 1 0 0 1 15 78 Tm [(A) -350 (B)] TJ (C) ' 0 0 (D) \" 1 0 0 1 120 78 Tm (E) Tj 0 -12 TD (F) Tj T* (G) Tj ET " + at(185, 30, "12") + at(185, 30, "12")
	a := one(t, pdf(s))
	check(t, a, "A B\nC\nD|E\nF\nG", "|12")
	if !a.Rows[1][1].Right {
		t.Fatal("alignement")
	}
}

func TestVisibility(t *testing.T) {
	s := lattice + at(20, 30, "7")
	for _, extra := range []string{"q 1 g " + at(20, 30, "8") + "Q", "q 1 1 1 rg " + at(20, 30, "8") + "Q", "q 10 10 100 40 re .5 g f " + at(20, 30, "8") + "Q", "q 120 20 60 40 re W* n " + at(20, 30, "8") + "Q", "q 120 20 60 40 re W n " + at(20, 30, "8") + "Q", at(350, 30, "8"), "q BT /F 10 Tf 3 Tr 20 30 Td (8) Tj ET Q", "q BT /F 10 Tf 7 Tr 20 30 Td (8) Tj ET Q"} {
		check(t, one(t, pdf(extra+" "+s)), "|", "7|")
	}
	for _, v := range []string{"", "BT /F 10 Tf 3 Tr (84) Tj ET"} {
		r := read(t, pdf("q 300 0 0 300 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q "+v))
		if !reflect.DeepEqual(r.Issues, []Issue{{1, scan}}) {
			t.Fatal(r)
		}
	}
}

func TestMerges(t *testing.T) {
	s := "10 10 200 80 re 110 10 m 110 50 l 10 50 m 210 50 l S " + at(80, 70, "Entretien") + at(15, 30, "Four")
	a := one(t, pdf(s))
	check(t, a, "Entretien|", "Four|")
	if !reflect.DeepEqual(a.Merges, []Merge{{0, 0, 1, 2}}) {
		t.Fatal(a.Merges)
	}
}

func TestRefus(t *testing.T) {
	for _, tt := range []struct{ s, why string }{
		{"10 10 m 210 10 l 10 50 m 210 50 l 10 90 m 210 90 l S ", incomplete},
		{"10 10 200 80 re 110 10 m 110 50 l 110 50 m 210 50 l S ", incomplete},
		{"10 10 200 80 re 110 20 m 110 90 l 10 50 m 210 50 l S ", incomplete},
		{lattice + at(107, 30, "37"), "texte à cheval sur un trait"},
		{lattice + at(15, 30, "9"), "textes superposés"},
		{lattice + at(135, 30, "\\201"), uncertain},
	} {
		r := read(t, pdf(tt.s+at(15, 30, "8")))
		if len(r.Tables) != 0 || !reflect.DeepEqual(r.Issues, []Issue{{1, tt.why}}) {
			t.Errorf("%s : %+v", tt.s, r)
		}
	}
}

func TestPages(t *testing.T) {
	part := func(title, v string) string {
		return lattice + at(15, 70, title) + at(115, 70, "Effectif") + at(15, 30, "Lecture") + at(115, 30, v)
	}
	b := pdf(part("Section", "14"), part("Section", "32"), part("Salle", "10"), "", part("Salle", "21"))
	r := read(t, b)
	if r.Pages != 5 || len(r.Tables) != 3 || len(r.Issues) != 0 || r.Tables[0].LastPage != 2 {
		t.Fatal(r)
	}
	check(t, r.Tables[0], "Section|Effectif", "Lecture|14", "Section|Effectif", "Lecture|32")
	r = read(t, b, 2, 4)
	if r.Pages != 2 || len(r.Tables) != 1 || !reflect.DeepEqual(r.Issues, []Issue{{4, absent}}) {
		t.Fatal(r)
	}
	if empty := read(t, pdf("", "")); len(empty.Issues) != 0 || !reflect.DeepEqual(empty.Empty, []int{1, 2}) {
		t.Fatal("pages sans tableau")
	}
}

// La même journée fermée en tête de deux semaines est une donnée, pas un titre.
func TestRangeeRepetee(t *testing.T) {
	a := one(t, pdf(stock("Lundi", "Ferme", "Mardi", "18"), stock("Lundi", "Ferme", "Mardi", "19")))
	check(t, a, "Lundi|Ferme", "Mardi|18", "Lundi|Ferme", "Mardi|19")
}

func TestDocument(t *testing.T) {
	for _, tt := range []struct {
		b []byte
		o Options
		e error
	}{
		{[]byte("PDF"), Options{}, ErrUnreadable},
		{pdf(""), Options{[]int{2}}, ErrPages},
		{pdf(""), Options{[]int{1, 1}}, ErrPages},
		{pdf(make([]string, 201)...), Options{}, ErrTooBig},
		{append(pdf(""), []byte("/Encrypt 4 0 R")...), Options{}, ErrEncrypted},
		{pdf("BT /F 10 Tf (" + strings.Repeat("x", 500001) + ") Tj ET"), Options{}, ErrTooBig},
	} {
		if _, e := Extract(context.Background(), tt.b, tt.o); !errors.Is(e, tt.e) {
			t.Errorf("lu %v attendu %v", e, tt.e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := Extract(ctx, pdf(""), Options{}); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func FuzzExtract(f *testing.F) {
	f.Add([]byte(lattice + at(25, 30, "16")))
	f.Add([]byte("BT /F 10 Tf [(x)] TJ ET"))
	f.Add([]byte("q BI ID x EI Q"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 8192 {
			return
		}
		for _, b := range [][]byte{data, pdf(string(data))} {
			r, e := Extract(context.Background(), b, Options{})
			if e != nil && (len(r.Tables) > 0 || r.Pages != 0) {
				t.Fatal("résultat partiel")
			}
			for _, a := range r.Tables {
				if len(a.Rows) < 2 || len(a.Rows[0]) < 2 {
					t.Fatal("dimensions")
				}
			}
		}
	})
}

func TestKerning(t *testing.T) {
	a := one(t, pdf(lattice+"BT /F 10 Tf 15 70 Td [(T) 120 (otal)] TJ ET "+at(115, 70, "Jours")+at(15, 30, "AVRIL")+at(115, 30, "30")))
	check(t, a, "Total|Jours", "AVRIL|30")
}
