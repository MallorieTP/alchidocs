package word

import (
	"fmt"
	"strings"
	"testing"

	"alchidocs/internal/lecture"
	"alchidocs/internal/tableau"
)

func TestReleveBiseaute(t *testing.T) {
	var b strings.Builder
	b.WriteString(".2 .4 .6 RG .5 w ")
	line := func(axis string, x, y float64, n int) {
		fmt.Fprintf(&b, "q %s %.3f %.3f cm 0 0 m -.25 -.25 l %d.25 -.25 l %d 0 l %d.75 .25 l .25 .25 l h W n -.25 0 m %d 0 l S Q ", axis, x, y, n, n, n-1, n)
	}
	for row := range 50 {
		for col := range 8 {
			x, y := 10+col*35, 10+(49-row)*15
			line("1 0 0 1", float64(x), float64(y)+.125, 35)
			line("1 0 0 1", float64(x), float64(y)+14.875, 35)
			line("0 1 -1 0", float64(x)+.125, float64(y), 15)
			line("0 1 -1 0", float64(x)+34.875, float64(y), 15)
			b.WriteString(at(x+3, y+5, fmt.Sprint(8*row+col)))
		}
	}
	data := buildPages(simple, nil, "", "", "", "/MediaBox [0 0 300 780]", b.String())
	r, doc := convert(t, data)
	n := strings.Count(doc, "<w:drawing>")
	t.Logf("%d dessins, %d octets de XML, %d lignes", n, len(doc), r.Lines)
	if len(r.Issues) != 0 || strings.Count(doc, "<w:tr>") != 50 || strings.Count(doc, "<w:tc>") != 400 {
		t.Fatal("grille", r.Issues)
	}
	if count := verify(t, data, r); count != 400 || r.Lines != 50 {
		t.Fatal("lignes", count, r.Lines)
	}
	if n != 0 || strings.Count(doc, `w:val="single" w:sz="4" w:color="336699"`) != 1600 {
		t.Fatal("bordures en double ou modifiées")
	}
}

func TestFondsDeCases(t *testing.T) {
	cells := "0 g " + at(20, 70, "Stock")
	for _, tt := range []struct {
		rect            string
		count, drawings int
	}{
		{"10 50 200 40", 2, 0},
		{"110 10 100 40", 1, 0},
		{"10 10 200 80", 4, 0},
		{"11 50 199 40", 0, 1},
		{"8 50 202 40", 0, 1},
	} {
		_, doc := convert(t, pdf(".8 1 .8 rg "+tt.rect+" re f "+lattice+cells))
		has(t, doc, "<w:tbl>")
		if strings.Count(doc, `w:fill="CCFFCC"`) != tt.count || strings.Count(doc, "<w:drawing>") != tt.drawings {
			t.Errorf("%s : %d ombrages, %d dessins", tt.rect, strings.Count(doc, "<w:shd "), strings.Count(doc, "<w:drawing>"))
		}
	}
}

func TestFondEtFusion(t *testing.T) {
	grid := strings.Replace(lattice, "110 90", "110 50", 1)
	for _, tt := range []struct {
		body             string
		shades, drawings int
	}{
		{"10 50 200 40 re f ", 1, 0},
		{"10 50 100 40 re f ", 0, 1},
		{"10 50 200 40 re f 1 0 0 rg 15 55 15 10 re f ", 0, 2},
		{"10 50 200 40 re f 15 15 m 30 25 l S ", 1, 1},
		{"10 50 200 40 re f 0 0 1 rg 10 50 200 40 re f ", 1, 0},
	} {
		_, doc := convert(t, pdf(".8 g "+tt.body+grid+"0 g "+at(20, 70, "Livres")))
		has(t, doc, `<w:gridSpan w:val="2"/>`)
		if strings.Count(doc, "<w:shd ") != tt.shades || strings.Count(doc, "<w:drawing>") != tt.drawings {
			t.Errorf("%s : %d ombrages, %d dessins", tt.body, strings.Count(doc, "<w:shd "), strings.Count(doc, "<w:drawing>"))
		}
		if strings.Contains(tt.body, "0 0 1 rg") {
			has(t, doc, `w:fill="0000FF"`)
		}
	}
}

func TestBordsEtDessins(t *testing.T) {
	// Le dernier passage sur le côté commun fixe sa couleur et sa largeur.
	_, doc := convert(t, pdf(lattice+"1 0 0 RG .75 w 110.25 90 m 110.25 50 l S "+at(20, 70, "Stock")))
	if strings.Count(doc, `w:sz="6" w:color="FF0000"`) != 2 || strings.Contains(doc, "<w:drawing>") {
		t.Fatal("côté commun")
	}
	// Word ne peut pas changer d'encre au milieu d'un côté fusionné.
	grid := strings.Replace(lattice, "110 90", "110 50", 1)
	_, doc = convert(t, pdf(grid+"1 0 0 RG 110 90 m 210 90 l S "+at(20, 70, "Stock")))
	has(t, doc, "<w:tbl>", `<a:srgbClr val="FF0000"`)
	// Une grille trop près du haut de la page doit garder ses dessins.
	_, doc = convert(t, pdf("1 0 0 1 0 209 cm .8 g 10 50 200 40 re f "+lattice+"0 g "+at(20, 70, "Stock")))
	if strings.Contains(doc, "<w:tbl>") || strings.Count(doc, "<w:drawing>") != 7 {
		t.Fatal("grille refusée")
	}
}

func TestBordsFusionVerticale(t *testing.T) {
	grid := strings.Replace(lattice, "10 50 m", "110 50 m", 1)
	for _, tt := range []struct {
		stroke, odt, docx string
	}{
		{"1 0 0 RG 10 50 m 10 10 l S ", `svg:stroke-color="#FF0000"`, `<w:left w:val="single" w:sz="8" w:color="FF0000"`},
		{"1.04 w 110 50 m 110 10 l S ", `svg:stroke-width="1.0400pt"`, `<a:ln w="13208">`},
		{"2 w 110 50 m 110 10 l S ", `svg:stroke-width="2.0000pt"`, `<w:right w:val="single" w:sz="16"`},
	} {
		b := pdf(grid + tt.stroke + at(20, 70, "Stock") + at(120, 30, "12"))
		_, doc := convert(t, b)
		has(t, doc, `<w:vMerge w:val="continue"/>`, tt.docx)
		r, err := ConvertODT(t.Context(), b, Options{})
		if err != nil {
			t.Fatal(err)
		}
		content := checkODF(t, r.ODT, "text")["content.xml"]
		has(t, content, `table:number-rows-spanned="2"`)
		if strings.Count(content, "<draw:line ") != 7 || !strings.Contains(content, tt.odt) {
			t.Errorf("dessins de la grille perdus pour %s", tt.stroke)
		}
	}
}

func TestLimitesDeGrille(t *testing.T) {
	// Isoler l'attribution des dessins : un trait en trop peut aussi empêcher
	// la reconnaissance de la grille en amont.
	err := lecture.Read(t.Context(), pdf(lattice+at(20, 70, "Stock")), lecture.Options{}, true, func(_ int, d *lecture.Drawing, _ bool) {
		grids, _ := tableau.Grids(d)
		if len(grids) != 1 {
			t.Fatal("grille absente")
		}
		p := page{Drawing: d}
		grid := tableLayout{grid: grids[0], paint: newTablePaint(grids[0])}
		for _, tt := range []struct {
			x, y, end, endY float64
			border          bool
		}{
			{8.5, 50, 211.5, 50, true},
			{8.4, 50, 210, 50, false},
			{10, 50, 211.6, 50, false},
			{110, 90, 110, 8, false},
			{20, 65, 75, 65, false},
			{20, 65, 20, 80, false},
			{110.25, 50, 110.25, 75, true},
		} {
			s := lecture.Shape{X: tt.x, Y: tt.y, End: tt.end, EndY: tt.endY, Width: .5, StrokeAlpha: 1}
			if p.tableShape(grid, s, nil) != tt.border {
				t.Error(tt)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBiseauTransforme(t *testing.T) {
	// Aux arrondis près, la découpe a exactement la largeur de la plume.
	line := "q 1 0 0 1 10 90 cm 0 0 m -.25 -.25 l 200.25 -.25 l 200 0 l 199.75 .25 l .25 .25 l h W n .5 w 0 0 m 200 0 l S Q "
	for _, scale := range []string{".6", ".7", ".8", ".9", "1.1", "1.2"} {
		_, doc := convert(t, pdf(scale+" 0 0 "+scale+" .333337 .777771 cm "+lattice+line+at(20, 70, "Stock")))
		has(t, doc, "<w:tbl>")
		if strings.Contains(doc, "<w:drawing>") {
			t.Error("biseau dessiné deux fois", scale)
		}
	}
}

func TestFiletsConsecutifs(t *testing.T) {
	for _, tt := range []struct {
		body  string
		count int
	}{
		{"10 30 m 40 30 l S 70 30 m 40 30 l S 60 30 m 80 30 l S", 1},
		{"10 30 m 40 30 l S 40 30 m 80 30 l S 15 30 m 25 30 l S", 1},
		{"10 10 m 40 40 l S 40 40 m 80 80 l S", 1},
		{"10 10 m 10 40 l 10 80 m 10 20 l S", 1},
		{"10 30 m 40 30 l S 41 30 m 70 30 l S", 2},
		{"10 30 m 40 30 l S 40 31 m 70 31 l S", 2},
		{"10 30 m 40 30 l S .5 G 40 30 m 70 30 l S", 2},
		{"10 30 m 40 30 l S 2 w 40 30 m 70 30 l S", 2},
		{"10 30 m 40 30 l S 20 20 30 20 re f 40 30 m 70 30 l S", 3},
		{"10 30 m 40 30 l S " + at(15, 33, "12") + "40 30 m 70 30 l S", 2},
	} {
		_, doc := convert(t, pdf(tt.body))
		if n := strings.Count(doc, "<w:drawing>"); n != tt.count {
			t.Errorf("%s : %d dessins", tt.body, n)
		}
		if tt.count == 1 {
			has(t, doc, `"889000"`)
		}
	}
}

func TestReleveDemiFilets(t *testing.T) {
	var b strings.Builder
	b.WriteString(".2 .4 .6 RG .5 w ")
	for i := range 51 {
		y := 10 + float64(i)*9.7
		fmt.Fprintf(&b, "10 %.2f m 290 %.2f l S ", y, y)
	}
	for row := range 50 {
		y := 10 + float64(49-row)*9.7
		for col := range 8 {
			x := 10 + col*35
			const half = "q %s %d %.2f cm 0 0 m 9.7 0 l 9.45 .25 l .25 .25 l h W n .5 w 0 0 m 9.7 0 l S Q "
			fmt.Fprintf(&b, half, "0 -1 1 0", x, y+9.7)
			fmt.Fprintf(&b, half, "0 1 -1 0", x+35, y)
			fmt.Fprintf(&b, "BT /F 7 Tf %d %.2f Td (%d) Tj ET ", x+3, y+3, 8*row+col)
		}
	}
	data := buildPages(simple, nil, "", "", "", "/MediaBox [0 0 300 510]", b.String())
	r, d := convert(t, data)
	if n := strings.Count(d, "<w:drawing>"); n != 0 || r.Lines != 50 || strings.Count(d, "<w:tc>") != 400 || len(r.Issues) != 0 {
		t.Errorf("%d dessins, %d lignes, %d cases, %v", n, r.Lines, strings.Count(d, "<w:tc>"), r.Issues)
	}
	for _, sz := range []struct{ width, count int }{{4, 1500}, {2, 100}} {
		if n := strings.Count(d, fmt.Sprintf(`w:val="single" w:sz="%d" w:color="336699"`, sz.width)); n != sz.count {
			t.Errorf("largeur %d : %d", sz.width, n)
		}
	}
	if n := verify(t, data, r); n != 400 {
		t.Fatal(n)
	}
}
