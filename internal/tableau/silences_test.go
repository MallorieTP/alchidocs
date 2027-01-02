package tableau

import (
	"slices"
	"strings"
	"testing"
)

func TestRepeatedRowProof(t *testing.T) {
	bold := strings.Replace(simple, "Helvetica", "Helvetica-Bold", 1)
	page := "10 10 200 120 re 110 10 m 110 130 l 10 50 m 210 50 l 10 90 m 210 90 l S " +
		strings.ReplaceAll(at(15, 110, "Jour")+at(115, 110, "Effectif"), "/F ", "/B ") +
		at(15, 70, "Mardi") + at(115, 70, "18")
	last := at(15, 30, "Mercredi") + at(115, 30, "19")
	for _, style := range []string{"/F ", "/B ", "/I "} {
		end := last
		wantRows, pages := 7, []int{2, 3}
		if style != "/F " {
			end = strings.ReplaceAll(last, "/F ", style)
			wantRows, pages = 9, nil
		}
		italic := strings.Replace(bold, "Bold", "BoldOblique", 1)
		r := read(t, buildPages(simple, nil, "", "", "", "/Resources << /Font << /F 3 0 R /B "+bold+" /I "+italic+" >> >>", page+last, page+last, page+end))
		if len(r.Issues) != 0 || len(r.Tables) != 1 || len(r.Tables[0].Rows) != wantRows || !slices.Equal(r.RepeatedRowsRemoved, pages) {
			t.Error(style, r.RepeatedRowsRemoved, r.Issues)
		}
	}
}

// La police des données peut changer sans séparer les pages : les titres restent alors tous.
func TestTextPagesStayJoined(t *testing.T) {
	bold := strings.Replace(simple, "Helvetica", "Helvetica-Bold", 1)
	italic := strings.Replace(simple, "Helvetica", "Helvetica-Oblique", 1)
	page := func(f, day string) string {
		return lattice + strings.ReplaceAll(at(15, 70, "Jour")+at(115, 70, "Activite"), "/F ", "/B ") + strings.ReplaceAll(at(15, 30, day)+at(115, 30, "Chorale"), "/F ", f)
	}
	a := one(t, buildPages(simple, nil, "", "", "", "/Resources << /Font << /F 3 0 R /B "+bold+" /I "+italic+" >> >>", page("/F ", "Lundi"), page("/I ", "Mardi"), page("/I ", "Jeudi")))
	check(t, a, "Jour|Activite", "Lundi|Chorale", "Jour|Activite", "Mardi|Chorale", "Jour|Activite", "Jeudi|Chorale")
}

func TestDocumentDateOrder(t *testing.T) {
	for _, hint := range []string{stock("Debut", "Fin", "25/04/2026", "07/15/2026"), stock("Debut", "Fin", "25/04/2026", "7/15/2026"), at(20, 200, "Format MM/DD/YYYY")} {
		r := read(t, pdf(stock("Jour", "Temperature", "07/04/2026", "18"), hint))
		if len(r.Issues) != 0 || r.Tables[0].Rows[1][0].Kind != Text || r.Tables[0].Rows[1][1].Kind != Number {
			t.Error(r)
		}
	}
	a := one(t, pdf(stock("Debut", "Fin", "07/04/2026", "02/30/2026")+at(20, 200, "JJ/MM/AAAA")))
	if a.Rows[1][0].Kind != Date {
		t.Error(a)
	}
}

func TestUnruledTotals(t *testing.T) {
	for _, unit := range []string{"EUR", "\\200", "vis"} {
		body := "q 1 0 0 1 0 140 cm " + stock("Atelier", "Montant", "Entretien", "100,00") + "Q " +
			at(20, 110, "Total HT") + at(150, 110, "100,00 "+unit) +
			at(20, 90, "TVA 20 %") + at(150, 90, "20,00 "+unit) +
			at(20, 70, "Total TTC") + at(150, 70, "120,00 "+unit)
		r := read(t, pdf(body))
		want := []Issue{{Page: 1, Reason: "tableau sans quadrillage non repris"}}
		if unit == "vis" {
			want = nil
		}
		if len(r.Tables) != 1 || !slices.Equal(r.Issues, want) {
			t.Error(unit, r)
		}
	}
}

func TestPositionedExponent(t *testing.T) {
	base := "BT /F 12 Tf 120 30 Td (10) Tj ET "
	small := "BT /F 7 Tf 133.5 36 Td (2) Tj ET "
	wantCells(t, pdf(lattice+small+base), map[string]string{"B2": "inlineStr:10 2"})
	wantCells(t, pdf(lattice+small+base+at(131, 16, "Bas")), map[string]string{"B2": "inlineStr:10 2\nBas"})
	wantCells(t, pdf(lattice+at(120, 30, "m")+"BT /F 6 Tf 129 35 Td (2) Tj ET "), map[string]string{"B2": "inlineStr:m 2"})
	refused(t, pdf(lattice+base+strings.Replace(small, "133.5", "130", 1)), "B2")
	refused(t, pdf(lattice+base+strings.Replace(small, "133.5", "145", 1)), "B2")
	check(t, one(t, pdf(lattice+base+strings.Replace(small, "36", "44", 1))), "|", "|2\n10")
}

// Un petit libellé au-dessus d'un grand chiffre garde toutes ses lettres sur sa ligne.
func TestSmallLabelAbove(t *testing.T) {
	label := "BT /F 10 Tf 120 42 Td (Nb) Tj ET "
	wantCells(t, pdf(lattice+label+"BT /F 14 Tf 120 30 Td (7) Tj ET "), map[string]string{"B2": "inlineStr:Nb\n7"})
	wantCells(t, pdf(lattice+label+"BT /F 14 Tf 120 30 Td (17) Tj ET "), map[string]string{"B2": "inlineStr:Nb\n17"})
	// Deux mots écartés, ou des lettres imprimées dans le désordre : rien ne bouge.
	wantCells(t, pdf(lattice+"BT /F 10 Tf 120 42 Td (Prix  HT) Tj ET BT /F 18 Tf 120 26 Td (25) Tj ET "), map[string]string{"B2": "inlineStr:Prix HT\n25"})
	wantCells(t, pdf(lattice+"BT /F 10 Tf 127.22 42 Td (b) Tj ET BT /F 10 Tf 120 42 Td (N) Tj ET BT /F 14 Tf 120 30 Td (7) Tj ET "), map[string]string{"B2": "inlineStr:Nb\n7"})
	// « 1er » : toutes les lettres de l'exposant suivent la première.
	wantCells(t, pdf(lattice+"BT /F 14 Tf 120 30 Td (1) Tj ET BT /F 8 Tf 128 36 Td (er) Tj ET "), map[string]string{"B2": "inlineStr:1 er"})
}

func TestCellDrawing(t *testing.T) {
	page := stock("Controle", "Etat", "Four", "")
	tick := "140 35 m 145 29 l S 145 29 m 158 45 l S "
	cross := "140 25 m 155 40 l 140 40 m 155 25 l S "
	circle := "140 30 m 140 42 160 42 160 30 c 160 18 140 18 140 30 c S "
	r := read(t, pdf(page+tick+cross, page+circle, page+cross))
	want := []Issue{{1, "dessin non repris"}, {2, "dessin non repris"}, {3, "dessin non repris"}}
	if len(r.Tables) != 3 || !slices.Equal(r.Issues, want) {
		t.Error(r)
	}
	one(t, pdf("q .8 g 10 10 100 40 re f Q "+page+"15 28 m 36 28 l S "))
	one(t, pdf(page+"10 150 m 240 180 l S "))
	refused(t, pdf(page+strings.Replace(circle, "c S", "c B", 1)), "dessin non repris")
}
