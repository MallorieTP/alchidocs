package main

import (
	"strings"
	"testing"
)

func TestPasse8Signes(t *testing.T) {
	for tag, want := range map[string]string{"sym": "symbole", "checkBox": "case", "oMath": "équation", "noBreakHyphen": "trait d’union", "ptab": "tabulation"} {
		i, e := Preflight("grille.docx", wordDocument(t, "Grille</t><"+tag+"/><t>"))
		if e != nil || !strings.Contains(strings.ToLower(i.note()), want) {
			t.Error(tag, e, i.note())
		}
	}
	if _, err := Preflight("import.docx", wordDocument(t, "Grille</t><altChunk/><t>")); err == nil {
		t.Error("import non refusé")
	}
	for _, name := range []string{"grille.XLS", "carte.ppt", "feuille.doc"} {
		msg := formatError(name).Error()
		if strings.Contains(msg, ".docx") != (name == "feuille.doc") || !strings.Contains(msg, "PDF") {
			t.Error(name, msg)
		}
	}
}

func TestPasse8Proprietes(t *testing.T) {
	p := append(wordParts("Reliure"), [2]string{"docProps/core.xml", "<props><titre>Le papier brun convient</titre><objet>aux couvertures des cahiers</objet></props>"})
	p[1][1] = strings.Replace(p[1][1], "</Relationships>", `<Relationship Id="titre" Type="`+relNS+`/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`, 1)
	i, e := Preflight("carnet.docx", zipData(t, p))
	if e != nil {
		t.Fatal(e)
	}
	e = i.compare(t.Context(), "Reliure", "", "Reliure Le papier brun convient aux couvertures des cahiers", 1, 60)
	if e == nil || !strings.Contains(e.Error(), "introuvable") || strings.Contains(e.Error(), "propriétés") {
		t.Error(e)
	}
}

func TestPasse8Reprises(t *testing.T) {
	const titre = "Nord sud est ouest vallée crête col passage"
	for _, tc := range []struct {
		run, want string
		reject    bool
	}{
		{titre, "8 mots répétés par la mise en page", false},
		{"Nord sud est ouest vallée crête col tunnel", "8 à la suite", true},
		{"passage col crête vallée ouest est sud Nord", "8 à la suite", true},
		{"Nord sud est ouest vallée crête tunnel", "7 mots du PDF sans correspondance", false},
	} {
		var i inspection
		got := titre + " Balise " + tc.run + " Refuge"
		err := i.compare(t.Context(), titre+" Balise Refuge", "", got, 1, len(got))
		msg := i.note()
		if err != nil {
			msg = err.Error()
		}
		if (err != nil) != tc.reject || !strings.Contains(msg, tc.want) || strings.Contains(msg, "Longueur des suites ambiguë") {
			t.Error(tc, msg)
		}
	}
}

func TestPasse8OrdreEtOccurrences(t *testing.T) {
	for _, tc := range []struct {
		source, other, added string
		count                int
	}{
		{"lys rose bleu vert", "", "lys bleu vert", 3},
		{"lys rose bleu vert", "", "lys lys bleu vert", 0},
		{"lys", "rose bleu\nvert rose", "bleu vert", 0},
		{"lys", "rose bleu\nvert rose", "vert rose", 2},
	} {
		var i inspection
		got := tc.source + " " + tc.other + " " + tc.added
		if err := i.compare(t.Context(), tc.source, tc.other, got, 1, len(got)); err != nil {
			t.Fatal(err)
		}
		if tc.count == 0 && strings.Contains(i.note(), "répétés") || tc.count > 0 && !strings.Contains(i.note(), wordCount(tc.count)+" répétés") {
			t.Error(tc, i.note())
		}
	}
}
