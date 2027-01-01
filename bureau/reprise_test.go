package main

import (
	"fmt"
	"strings"
	"testing"
)

func ligneEssai(text string, head bool) string {
	mark := ""
	if head {
		mark = "<w:trPr><w:tblHeader/></w:trPr>"
	}
	return "<w:tr>" + mark + "<w:tc><w:p><w:r><w:t>" + text + "</w:t></w:r></w:p></w:tc></w:tr>"
}

func TestRepriseDuTableau(t *testing.T) {
	const a = "Approvisionnement des ateliers du centre de soins 12 345"
	const b = "Approvisionnement des ateliers du centre de soins 1 2345"
	const split = "Approvisionne ment des ateliers du centre de soins 12 345"
	table := func(title, body string) string {
		return "<w:tbl>" + ligneEssai(title, true) + ligneEssai(body, false) + "</w:tbl>"
	}
	two := table(a, "Réserve") + table(b, "Accueil Consultation")
	first := a + " Réserve " + b + " Accueil\f"
	wrapped := "<w:tbl><w:sdt><w:sdtContent>" + ligneEssai("École", false) + "</w:sdtContent></w:sdt>" + ligneEssai(a, true) + ligneEssai("Cour Jardin", false) + "</w:tbl>"
	// Un mot coupé compte pour un mot manquant : il faut plus de cent mots pour rester sous le seuil.
	const count = 120
	long := "<w:p><w:r><w:t>" + strings.Repeat("stock ", count) + "</w:t></w:r></w:p>"
	after := strings.Repeat(" stock", count)
	for _, tc := range []struct {
		name, source, pdf string
		ok                bool
	}{
		{"autre tableau", two, first + split + " Consultation", false},
		{"bon tableau", two, first + strings.Replace(split, "12 345", "1 2345", 1) + " Consultation", true},
		{"ligne indirecte", wrapped, "École " + a + " Cour\fÉcole " + split + " Jardin", false},
		{"hors tableau", table(a, "Cour") + "<w:p><w:r><w:t>Jardin</w:t></w:r></w:p>", a + " Cour\f" + split + " Jardin", false},
		{"première apparition incomplète", table(a, "Cour Jardin"), strings.TrimPrefix(a, "Approvisionnement ") + " Cour\f" + split + " Jardin", false},
		{"mot coupé avant la page", table(a, "Cour Menuiserie Jardin") + long, a + " Cour Menui serie\f" + split + " Jardin" + after, true},
		{"mot coupé après la page", table(a, "Cour Menuiserie Jardin") + long, a + " Cour\f" + split + " Menui serie Jardin" + after, true},
		{"nombre coupé avant la page", table(a, "Cour 2450 Jardin") + long, a + " Cour 24 50\f" + split + " Jardin" + after, false},
		{"appel de note avant le tableau", "<w:p><w:r><w:t>Inventaire</w:t></w:r></w:p>" + table(a, "Cour Jardin Potager Serre Atelier"), "Inventaire i " + a + " Cour Jardin Potager Serre\f" + split + " Atelier", true},
		{"appel de note dans la première ligne", table(a, "Papier Cour Jardin Potager Serre Atelier"), a + " Papier i Cour Jardin Potager Serre\f" + split + " Atelier", true},
		{"numérotation dans la première ligne", table(a, "Papier Cour Jardin Potager Serre Atelier"), a + " 1 Papier Cour Jardin Potager Serre\f" + split + " Atelier", true},
		{"titre cité avant le tableau", "<w:p><w:r><w:t>" + a + "</w:t></w:r></w:p>" + table(a, "Cour Jardin"), a + " " + a + " Cour\f" + split + " Jardin", true},
		{"numérotation avant le tableau", "<w:p><w:r><w:t>Étape</w:t></w:r></w:p>" + table(a, "Cour Jardin"), "1 Étape " + a + " Cour\f" + split + " Jardin", true},
		{"page sans rapport", table(a, "Cour Jardin") + "<w:p><w:r><w:t>École</w:t></w:r></w:p>", a + " Cour Jardin École\f" + split + " Jardin", false},
		{"données communes, autre titre", table(a, "Cour Jardin") + table(b, "Cour Jardin"), a + " Cour Jardin " + b + " Cour\f" + split + " Jardin", false},
		{"données communes, même titre", table(a, "Cour Jardin") + table(a, "Cour Jardin"), a + " Cour Jardin " + a + " Cour\f" + split + " Jardin", true},
		{"titre sans ligne de données", "<w:tbl>" + ligneEssai(a, true) + "</w:tbl>", a + "\f" + split, false},
		{"suite différente", table(a, "Cour Jardin"), a + " Cour\f" + split + " École Jardin", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := officeFixture()
			p[2][1] = strings.Replace(p[2][1], "<p><r><t>FICTIF</t></r></p>", strings.ReplaceAll(tc.source, "w:", ""), 1)
			i, e := Preflight("soins.docx", zipData(t, p))
			if e != nil {
				t.Fatal(e)
			}
			e = i.compare(t.Context(), i.text.String(), "", tc.pdf, 2, len(tc.pdf))
			if tc.ok && (e != nil || !strings.Contains(i.note(), "10 mots répétés")) || !tc.ok && (e == nil || !strings.Contains(e.Error(), "texte en trop") && !strings.Contains(e.Error(), "texte manquant")) {
				t.Fatal(e, i.note())
			}
		})
	}
}

func TestLongTableau(t *testing.T) {
	const title = "Approvisionnement des ateliers de poterie du premier trimestre"
	const split = "Approvisionne ment des ateliers de poterie du premier trimestre"
	var table, pdf strings.Builder
	table.WriteString("<w:tbl>" + ligneEssai(title, true))
	for n := 0; n < 2000; n++ {
		if n%20 == 0 {
			if n > 0 {
				pdf.WriteByte('\f')
			}
			pdf.WriteString(split + " ")
		}
		row := fmt.Sprintf("Stock %d", n)
		if n == 25 {
			row = "Stock trimestre"
		}
		table.WriteString(ligneEssai(row, false))
		pdf.WriteString(row + " ")
	}
	p := officeFixture()
	p[2][1] = strings.Replace(p[2][1], "<p><r><t>FICTIF</t></r></p>", strings.ReplaceAll(table.String()+"</w:tbl>", "w:", ""), 1)
	i, e := Preflight("atelier.docx", zipData(t, p))
	if e != nil {
		t.Fatal(e)
	}
	if e = i.compare(t.Context(), i.text.String(), "", pdf.String(), 100, pdf.Len()); e != nil || !strings.Contains(i.note(), "891 mots répétés") {
		t.Fatal(e, i.note())
	}
}

// Le vrai titre et les vraies lignes ne doivent jamais être retirés.
func TestTitreConserve(t *testing.T) {
	stock := "<w:p><w:r><w:t>Stock</w:t></w:r></w:p>"
	for name, tc := range map[string][2]string{
		"première apparition":             {stock + "<w:tbl>" + ligneEssai("Titre", true) + ligneEssai("Stock", false) + ligneEssai("Stock", false) + "</w:tbl>", "Stock\fTitre Stock Stock"},
		"paragraphe semblable":            {"<w:p><w:r><w:t>Total 10</w:t></w:r></w:p><w:tbl>" + ligneEssai("Total", true) + ligneEssai("10", false) + ligneEssai("10", false) + "</w:tbl>", "Total 10\fTotal 10 10"},
		"paragraphe très semblable":       {"<w:p><w:r><w:t>Forfait 10 € Total 10 €</w:t></w:r></w:p><w:tbl>" + ligneEssai("Total", true) + ligneEssai("10 €", false) + ligneEssai("10 €", false) + "</w:tbl>", "Forfait 10 € Total 10 €\fTotal 10 € 10 €"},
		"paragraphe et lignes identiques": {"<w:p><w:r><w:t>Montant : 10 € + 10 €</w:t></w:r></w:p><w:tbl>" + ligneEssai("Montant", true) + ligneEssai("10 €", false) + ligneEssai("10 €", false) + "</w:tbl>", "Montant : 10 € + 10 €\fMontant 10 € 10 €"},
		"ligne identique":                 {"<w:tbl>" + ligneEssai("Total", true) + ligneEssai("Bleu Vert Bleu", false) + ligneEssai("Total Vert", false) + "</w:tbl>", "Total Bleu Vert Bleu\fTotal Vert"},
	} {
		t.Run(name, func(t *testing.T) {
			p := officeFixture()
			p[2][1] = strings.Replace(p[2][1], "<p><r><t>FICTIF</t></r></p>", strings.ReplaceAll(tc[0], "w:", ""), 1)
			i, e := Preflight("atelier.docx", zipData(t, p))
			if e != nil {
				t.Fatal(e)
			}
			if e = i.compare(t.Context(), i.text.String(), "", tc[1], 2, len(tc[1])); e != nil || strings.Contains(i.note(), "répété") {
				t.Fatal(e, i.note())
			}
		})
	}
}

// Deux tableaux de même titre : la reprise du premier ne doit pas faire croire
// que le titre du second a déjà paru.
func TestTitresSuccessifs(t *testing.T) {
	const title = "Lundi Mardi Mercredi"
	zeros := strings.TrimSpace(strings.Repeat("0 ", 30))
	table := "<w:tbl>" + ligneEssai(title, true) + ligneEssai(zeros, false) + "</w:tbl>"
	check := func(source, pdf string, pages int) (string, error) {
		p := officeFixture()
		p[2][1] = strings.Replace(p[2][1], "<p><r><t>FICTIF</t></r></p>", strings.ReplaceAll(source, "w:", ""), 1)
		i, e := Preflight("planning.docx", zipData(t, p))
		if e != nil {
			t.Fatal(e)
		}
		e = i.compare(t.Context(), i.text.String(), "", pdf, pages, len(pdf))
		return i.note(), e
	}
	half := strings.TrimSpace(strings.Repeat("0 ", 15))
	note, e := check(table+table, title+" "+half+"\f"+title+" "+half+"\f"+title+" "+zeros, 3)
	if e != nil || !strings.Contains(note, "3 mots répétés") {
		t.Error(e, note)
	}
	// Le même texte à cheval sur deux pages compte. Le chiffre du titre repris
	// ne doit pas remplacer celui d'une donnée déplacée.
	source := "<w:p><w:r><w:t>Semaine 1</w:t></w:r></w:p><w:tbl>" + ligneEssai("Semaine 1", true) + ligneEssai("0 0 0 0 1 0 0 0 0 0", false) + "</w:tbl>"
	if note, e = check(source, "Semaine\f1 Semaine 1 0 0 0 0\fSemaine 1 1 0 0 0 0 0", 3); e != nil || !strings.Contains(note, "2 mots répétés") {
		t.Error(e, note)
	}
	if note, e = check(source, "Semaine\f1 Semaine 1 0 0 0 0\fSemaine 1 0 0 0 0 0 1", 3); e == nil {
		t.Error("L'inversion doit être refusée.", note)
	}
}

func TestSignesExpliques(t *testing.T) {
	for _, tc := range []struct {
		source, got string
		unmapped    int
		repeated    bool
		ok          bool
	}{
		{"Atelier「cours」", "Atelier  cours ", 2, false, true},
		{"Section 𝟙", "Section  1", 1, false, false},        // le numéro d'une note remplace le chiffre
		{"Section 𝟙「a」", "Section  1  a ", 3, false, false}, // deux signes n'expliquent pas trois codes
		{"Atelier「", "Atelier「", 1, false, false},
		{"École｜", "École  École ", 2, true, true},
		{"１｜Atelier", "1   Atelier", 2, true, false}, // la numérotation automatique remplace le chiffre
		{"Résumé「a」", "RÉSUMÉ  a ", 2, false, true},  // texte imprimé en capitales
		{"Œuvre｜", "Œuvre ", 1, false, true},
		{"Prix\u00a0fixe", "Prix fixe ", 1, false, false},
	} {
		i := &inspection{unmapped: tc.unmapped}
		if tc.repeated {
			i.tableHeaders = []tableSpan{{}}
		}
		if got := i.explained(tc.source, tc.got, 2); got != tc.ok {
			t.Errorf("%q : %v", tc.source, got)
		}
	}
}

// Un long tableau aux lignes presque identiques ne doit pas épuiser le budget.
func TestTableauDense(t *testing.T) {
	const title = "Approvisionnement des ateliers de poterie du premier trimestre"
	const split = "Approvisionne ment des ateliers de poterie du premier trimestre"
	var table, pdf strings.Builder
	table.WriteString("<w:tbl>" + ligneEssai(title, true))
	for n := 0; n < 2000; n++ {
		if n%8 == 0 {
			if n > 0 {
				pdf.WriteByte('\f')
			}
			pdf.WriteString(split + " ")
		}
		row := fmt.Sprintf("Lot %d", n) + strings.Repeat(" Stock disponible en magasin", 7)
		table.WriteString(ligneEssai(row, false))
		pdf.WriteString(row + " ")
	}
	p := officeFixture()
	p[2][1] = strings.Replace(p[2][1], "<p><r><t>FICTIF</t></r></p>", strings.ReplaceAll(table.String()+"</w:tbl>", "w:", ""), 1)
	i, e := Preflight("atelier.docx", zipData(t, p))
	if e != nil {
		t.Fatal(e)
	}
	if e = i.compare(t.Context(), i.text.String(), "", pdf.String(), 250, pdf.Len()); e != nil || !strings.Contains(i.note(), "2241 mots répétés") {
		t.Fatal(e, i.note())
	}
}
