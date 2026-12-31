package main

import (
	"alchidocs/internal/run"
	"errors"
	"strings"
	"testing"
)

func TestSeuilsWord(t *testing.T) {
	for _, tc := range []struct {
		n, lost, extra int
		refuse         bool
		want           string
	}{
		{400, 4, 0, false, "4 mots sur 400 non retrouvés tels quels"},
		{399, 4, 0, true, "4 mots sur 399"},
		{600, 5, 0, true, "5 à la suite"},
		{100, 1, 0, false, "1 mot sur 100 non retrouvé tel quel"},
		{99, 1, 0, true, "1 mot sur 99"},
		{5, 0, 7, false, "7 mots du PDF sans correspondance dans le texte du fichier"},
		{5, 0, 8, true, "8 à la suite"},
		{200, 1, 1, false, "1 mot du PDF sans correspondance dans le texte du fichier"},
	} {
		s := strings.Repeat("pin ", tc.lost) + strings.Repeat("orme ", tc.n-tc.lost)
		got := strings.Repeat("sapin ", tc.extra) + strings.Repeat("orme ", tc.n-tc.lost)
		var i inspection
		e := i.compare(t.Context(), s, "", got, 1, len(got))
		msg := i.note()
		if e != nil {
			msg = e.Error()
		} else if (run.Result{Made: []run.Made{{Office: []string{msg}}}}).ExitCode() != 1 || !strings.Contains(msg, run.WordNotice) {
			t.Error(msg)
		}
		if (e != nil) != tc.refuse || !strings.Contains(msg, tc.want) {
			t.Errorf("%+v : %s", tc, msg)
		}
	}
}
func TestAttributionAnnexes(t *testing.T) {
	for _, tc := range []struct {
		body, other, got string
		ambiguous        bool
	}{
		{"atelier ouvert", "atelier ouvert", "atelier ouvert ouvert atelier", true},
		{"plan", "rive droite\nrive droite", "plan rive droite droite rive", true},
		{"atelier ouvert", "atelier ouvert", "atelier ouvert atelier ouvert", false},
		{"inventaire", "fond marin", "inventaire marin fond", false},
	} {
		var i inspection
		e := i.compare(t.Context(), tc.body, tc.other, tc.got, 1, len(tc.got))
		if tc.ambiguous {
			if e != nil || !strings.Contains(i.note(), "ambigu") {
				t.Error(tc, e, i.note())
			}
		} else if (tc.body == "inventaire") != errors.Is(e, unordered) || i.note() != run.WordNotice {
			t.Error(tc, e, i.note())
		}
	}
}
func withFooter(body, prefix string) (*inspection, string, string) {
	var i inspection
	pied := prefix + "1"
	i.text.WriteString(body + pied)
	end := i.text.Len()
	i.running = []runningPart{{textSpan{len(body), end}, "ftr"}}
	i.fields = []wordField{{textSpan: textSpan{end - 1, end}, kind: "PAGE"}}
	return &i, body, pied
}
func TestPaginationFigee(t *testing.T) {
	i, body, pied := withFooter("Est\nOuest", "Feuillet ")
	if e := i.compare(t.Context(), body, pied, "Feuillet 1 Est\fFeuillet 1 Ouest", 2, 30); e == nil || !strings.Contains(e.Error(), "page 2") {
		t.Error(e)
	}
}
func TestChampsRecalcules(t *testing.T) {
	for _, tc := range []struct {
		code, cache, printed string
		ok                   bool
	}{
		{"DATE", "12/10/2025", "25/08/2026", false},
		{"DATE", "12/10/2025", "recette du jour", false},
		{"PAGE", "8", "1", false},
		{"PAGE", "", "1", true},
		{"DATE", "8 mai 2024", "16 juin 2026", false},
		{"NUMPAGES", "8", "1", false},
		{"NUMPAGES", "8", "8", true},
		{"PAGEREF plan", "9", "1", false},
		{"REF plan", "ancien", "Verger", false},
		{"TOC", "Verger 9", "Verger 1", false},
	} {
		data := wordDocument(t, "Guide </t></r><fldSimple instr=\""+tc.code+"\"><r><t>"+tc.cache+"</t></r></fldSimple><r><t> suite</t></r></p><p><pPr><pStyle val=\"Heading1\"/></pPr><bookmarkStart id=\"0\" name=\"plan\"/><r><t>Verger</t></r><bookmarkEnd id=\"0\"/><r><t>")
		i, e := Preflight("guide.docx", data)
		if e != nil {
			t.Fatal(e)
		}
		got := "Guide " + tc.printed + " suite Verger"
		e = i.compare(t.Context(), i.text.String(), "", got, 1, len(got))
		if (e == nil) != tc.ok || tc.ok && (!strings.Contains(i.note(), run.WordNotice) || !strings.Contains(i.note(), "non vérifi") || (tc.cache != "" && len(i.warnings) != 0)) {
			t.Error(tc, e, i.note())
		}
	}
}

func TestPaginationDouble(t *testing.T) {
	const body = "A B"
	const head = "Total 2"
	const foot = "Feuillet 1"
	var i inspection
	i.text.WriteString(body + head + foot)
	middle, end := len(body+head), i.text.Len()
	i.running = []runningPart{{textSpan{len(body), middle}, "hdr"}, {textSpan{middle, end}, "ftr"}}
	i.fields = []wordField{{textSpan: textSpan{middle - 1, middle}, kind: "NUMPAGES"}, {textSpan: textSpan{end - 1, end}, kind: "PAGE"}}
	for _, bad := range []string{"Total 2 Feuillet 1", "Total 1 Feuillet 2", "Total 2", "Feuillet 2"} {
		got := "Total 2 Feuillet 1 A\f" + bad + " B"
		if err := i.compare(t.Context(), body, head+foot, got, 2, len(got)); err == nil {
			t.Error(bad)
		}
	}
}

func TestOrdreMalgreEcarts(t *testing.T) {
	body := "nord est sud " + strings.Repeat("pin ", 200)
	for _, got := range []string{"sud est nord ", "nord sud est "} {
		var i inspection
		if !errors.Is(i.compare(t.Context(), body, "nord", got+strings.Repeat("pin ", 199)+" nord", 1, 900), unordered) {
			t.Error(got)
		}
	}
}

func TestEcartsDisperses(t *testing.T) {
	var i inspection
	s := strings.Repeat("roche sable ", 10)
	got := strings.Repeat("roche ajout sable ", 10)
	if e := i.compare(t.Context(), s, "", got, 1, len(got)); e != nil || !strings.Contains(i.note(), "10 mots du PDF sans correspondance dans le texte du fichier") {
		t.Error(e, i.note())
	}
	s = strings.Repeat("lac "+strings.Repeat("orme ", 99), 10)
	got = strings.Repeat("orme ", 990)
	if e := i.compare(t.Context(), s, "", got, 1, len(got)); e != nil || !strings.Contains(i.note(), "10 mots sur 1000") {
		t.Error(e, i.note())
	}
}

func TestAjoutAvantUnMotRepete(t *testing.T) {
	// Le numéro inséré avant « lin » ne doit pas faire attribuer le premier
	// « lin » à la fin de la phrase, puis signaler une inversion imaginaire.
	reste := strings.Repeat(" feuille", 96)
	var i inspection
	got := "tissu 1 lin laine" + reste
	err := i.compare(t.Context(), "tissu lin laine lin"+reste, "", got, 1, len(got))
	if err != nil || !strings.Contains(i.note(), "1 mot sur 100") || !strings.Contains(i.note(), "1 mot du PDF sans correspondance dans le texte du fichier") {
		t.Fatal(err, i.note())
	}
}
