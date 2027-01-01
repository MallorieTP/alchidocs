package main

import (
	"strings"
	"testing"
)

func TestLimitesEntete(t *testing.T) {
	const title = "Approvisionnement des ateliers du centre de soins 12 345"
	const split = "Approvisionne ment des ateliers du centre de soins 12 345"
	const mark = "<tblHeader/>"
	table := func(header, text string) string {
		return "<tbl><tr><trPr>" + header + "</trPr><tc><p><r><t>" + text + "</t></r></p></tc></tr></tbl>"
	}
	rows := table(mark, "Approvisionnement des ateliers") + table(mark, "du centre de soins 12 345")
	for _, tc := range []struct {
		name, source, page string
		accept             bool
	}{
		{"coupure", table(mark, title), split, true},
		{"deux lignes", strings.Replace(rows, "</tbl><tbl>", "", 1), split, true},
		{"marquage tardif", strings.Replace(table(mark, title), "<tbl>", "<tbl><tr><tc><p/></tc></tr>", 1), split, false},
		{"inactif", table(`<tblHeader val="0"/>`, title), split, false},
		{"ordinaire", table("", title), split, false},
		{"nombre", table(mark, title), strings.Replace(split, "12 345", "1 2345", 1), false},
		{"valeur", table(mark, title), strings.Replace(split, "345", "346", 1), false},
		{"inversion", table(mark, title), strings.Replace(split, "centre de soins", "soins de centre", 1), false},
		{"ajout", table(mark, title), split + " supplémentaires", false},
		{"remplacement", table(mark, title), strings.Replace(split, "soins", "loisirs", 1), false},
		{"fusion", table(mark, title), strings.Replace(split, "des ateliers", "desateliers", 1), false},
		{"deux tableaux", rows, split, false},
		{"deux pages", table(mark, title), strings.Replace(split, "centre de soins", "centre\fde soins", 1), false},
		{"milieu de page", table(mark, title), "stock " + split, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Une ligne ordinaire, coupée par le changement de page, prouve la suite du tableau.
			at := strings.LastIndex(tc.source, "</tbl>")
			source := tc.source[:at] + "<tr><tc><p><r><t>Cour Jardin</t></r></p></tc></tr>" + tc.source[at:]
			p := officeFixture()
			p[2][1] = strings.Replace(p[2][1], "<p><r><t>FICTIF</t></r></p>", source+"<p><r><t>stock</t></r></p>", 1)
			i, e := Preflight("soins.docx", zipData(t, p))
			if e != nil {
				t.Fatal(e)
			}
			body := i.text.String()
			pdf := title + " Cour\f" + tc.page + " Jardin stock"
			if strings.HasPrefix(tc.page, "stock ") {
				pdf = title + " Cour\f" + tc.page + " Jardin"
			}
			e = i.compare(t.Context(), body, "", pdf, 1+strings.Count(pdf, "\f"), len(pdf))
			if tc.accept {
				if e != nil || !strings.Contains(i.note(), "10 mots répétés") {
					t.Error(e, i.note())
				}
			} else if e == nil || !strings.Contains(e.Error(), "texte en trop") {
				t.Error("Cette suite doit rester un ajout.", e)
			}
		})
	}
}
