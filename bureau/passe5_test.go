package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/run"
)

func TestAjoutsEtDiagnostics(t *testing.T) {
	for _, test := range []struct{ source, pdf, expected string }{
		{"ciel bleu", "ciel bleu annexe hors dossier", "3 mots"},
		{"ciel bleu", "ciel bleu ciel bleu", "2 mots"},
		{"ciel bleu", "ciel bleu 123456", "1 mot"},
		{"ciel bleu gris clair vent fort", "ciel clair fort", "3 mots sur 6"},
		{"ciel bleu gris clair vent fort", "ciel clair fort", "2 à la suite"},
		{"ciel bleu", "", "0 caractères"},
		{"début oui puis non fin", "début non puis oui fin", "ordre"},
	} {
		var i inspection
		e := i.compare(t.Context(), test.source, "", test.pdf, 1, len(test.pdf))
		msg := i.note()
		if e != nil {
			msg = e.Error()
		}
		if (e == nil) != (strings.HasPrefix(test.pdf, "ciel bleu")) || !strings.Contains(msg, test.expected) || strings.Contains(msg, "ciel") || strings.Contains(msg, "annexe") {
			t.Errorf("attendu %s, obtenu %v", test.expected, msg)
		}
	}
}
func TestOrdreCellules(t *testing.T) {
	i, e := Preflight("semis.docx", letter(t))
	if e != nil {
		t.Fatal(e)
	}
	body, other := i.text.String()[:i.bodyEnd], i.text.String()[i.bodyEnd:]
	got := strings.NewReplacer("Carottes", "Radis", "Radis", "Carottes").Replace(body)
	if e = compareWord(t.Context(), body, other, got+other); e == nil || !strings.Contains(e.Error(), "ordre") {
		t.Fatal(e)
	}
}
func TestReserveWord(t *testing.T) {
	for j, i := range []*inspection{{}, {missingFont: true}, {macros: true}, {audit: audit{numbers: true}}, {audit: audit{comments: true}}, {audit: audit{links: true}}, {audit: audit{images: true}}} {
		r := run.Result{Made: []run.Made{{Office: []string{i.note()}}}}
		if !strings.Contains(i.note(), "Converti depuis Word : à relire avant envoi") || (r.ExitCode() == 0) != (j == 0) {
			t.Error(i.note(), r.ExitCode())
		}
	}
}
func TestApercuFormats(t *testing.T) {
	o := folders(t)
	for _, ext := range []string{"docx", "docm", "xlsx", "xlsm", "pptx", "pptm", "doc", "xls", "ppt", "pdf", "jpg"} {
		if err := os.WriteFile(filepath.Join(o.In[0], "objet."+ext), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if n, m, k, e := run.PreviewDetails(o); n != 3 || m != 7 || k != 1 || e != nil {
		t.Fatal(n, m, k, e)
	}
}
func TestGraphiqueRefuse(t *testing.T) {
	for _, name := range []string{"word/charts/chart1.xml", "word/Charts/chartEx1.xml"} {
		_, e := Preflight("bilan.docx", zipData(t, officeFixture([2]string{name, "<chart/>"})))
		if e == nil || !strings.Contains(e.Error(), "graphique : exportez le document en PDF depuis Word") {
			t.Error(e)
		}
	}
}
func TestExemplesAutonomes(t *testing.T) {
	b, e := os.ReadFile("build.ps1")
	if e != nil || strings.Contains(string(b), "ALCHIDOCS_EXEMPLES_FICTIFS") {
		t.Fatal("exemple externe requis", e)
	}
}

func TestRepetitionsLegitimes(t *testing.T) {
	i, body, pied := withFooter("Lac\nMer", "Bulletin ")
	for _, tc := range []struct {
		text string
		ok   bool
	}{
		{"Bulletin 1 Lac\fBulletin 2 Mer", true},
		{"Bulletin 1 Lac\fBulletin 2 Mer Bulletin", false},
		{"Bulletin 1 Lac\fBulletin 3 Mer", false},
		{"Bulletin 1 Lac\fBulletin 2 2 Mer", false},
		{"Bulletin 1 Lac\fBulletin 2 Mer Lac", false},
		{"Bulletin 1 Lac Bulletin 1\f2 Mer", false},
	} {
		e := i.compare(t.Context(), body, pied, tc.text, 2, len(tc.text))
		if (e == nil && i.note() == run.WordNotice) != tc.ok {
			t.Error(tc.text, e)
		}
	}
	i, body, pied = withFooter("Lot 1", "Bulletin ")
	if e := i.compare(t.Context(), body, pied, "Bulletin 1 Lot 1", 1, 16); e != nil {
		t.Error(e)
	}
}
func TestChampEnregistre(t *testing.T) {
	data := wordDocument(t, `Suivi</t></r><fldSimple instr="DATE"><r><t> avril</t></r></fldSimple><r><t> clôturé`)
	i, e := Preflight("suivi.docx", data)
	if e != nil {
		t.Fatal(e)
	}
	if i.compare(t.Context(), i.text.String(), "", "Suivi avril clôturé", 1, 19) != nil || !strings.Contains(i.note(), "date") || !strings.Contains(i.note(), run.WordNotice) || i.compare(t.Context(), i.text.String(), "", "Suivi avril mai clôturé", 1, 23) != nil || !strings.Contains(i.note(), "1 mot du PDF sans correspondance") {
		t.Fatal("résultat enregistré")
	}
}
func TestApercuAvecAttente(t *testing.T) {
	o := folders(t)
	o.Group = true
	for _, n := range []string{"guide.docx", "guide v2.docx", "guide.xls", "guide.pdf"} {
		if err := os.WriteFile(filepath.Join(o.In[0], n), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	o.Ready = func(doc, incoming []run.Entry) bool { return filepath.Base(doc[0].Path) != "guide v2.docx" }
	if n, m, k, e := run.PreviewDetails(o); e != nil || n != 1 || m != 1 || k != 1 {
		t.Fatal(n, m, k, e)
	}
}

func TestOrdreAnnexes(t *testing.T) {
	if e := compareWord(t.Context(), "Corps", "titre bleu\npied vert", "titre bleu Corps pied vert"); e != nil {
		t.Fatal(e)
	}
	if e := compareWord(t.Context(), "Corps", "titre bleu\npied vert", "bleu titre Corps pied vert"); e == nil {
		t.Fatal("ordre des mots de l’en-tête ignoré")
	}
}
func TestPerteEtAjout(t *testing.T) {
	e := compareText("guide du verger", "guide de culture")
	if e == nil || !strings.Contains(e.Error(), "introuvables") || !strings.Contains(e.Error(), "en trop") {
		t.Fatal(e)
	}
}

func TestSeulLeNumeroDePagePeutVarier(t *testing.T) {
	i, body, pied := withFooter("Lac\nMer", "Année 2026 Feuillet ")
	for _, tc := range []struct {
		second string
		ok     bool
	}{
		{"Année 2026 Feuillet 2", true},
		{"Année 2 Feuillet 1", false},
		{"Année 2026 Feuillet 2 2", false},
		{"Année 2026 Feuillet 3", false},
	} {
		got := "Année 2026 Feuillet 1 Lac\f" + tc.second + " Mer"
		if e := i.compare(t.Context(), body, pied, got, 2, len(got)); (e == nil && i.note() == run.WordNotice) != tc.ok {
			t.Error(tc.second, e)
		}
	}
}
