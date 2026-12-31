package group

import (
	"reflect"
	"testing"
)

func TestMake(t *testing.T) {
	cases := []struct {
		name    string
		in      []string
		enabled bool
		want    []Group
	}{
		{"marques explicites", []string{"NOTE 4512 v3.heic", "NOTE 4512 (2).jpg", "NOTE 4512.jpg"}, true,
			[]Group{{"NOTE 4512", []string{"NOTE 4512.jpg", "NOTE 4512 (2).jpg", "NOTE 4512 v3.heic"}}}},
		{"numéros voisins jamais réunis", []string{"NOTE 4512.jpg", "NOTE 4513.jpg"}, true,
			[]Group{{"NOTE 4512", []string{"NOTE 4512.jpg"}}, {"NOTE 4513", []string{"NOTE 4513.jpg"}}}},
		{"numéro simple sans base", []string{"NOTE_45.jpg", "NOTE_46.jpg"}, true,
			[]Group{{"NOTE_45", []string{"NOTE_45.jpg"}}, {"NOTE_46", []string{"NOTE_46.jpg"}}}},
		{"numéro simple avec base", []string{"NOTE 4512_2.jpg", "NOTE 4512.jpg"}, true,
			[]Group{{"NOTE 4512", []string{"NOTE 4512.jpg", "NOTE 4512_2.jpg"}}}},
		{"suite sans fichier de base", []string{"scan_3.png", "scan_1.png", "scan_2.png"}, true,
			[]Group{{"scan_1", []string{"scan_1.png"}}, {"scan_2", []string{"scan_2.png"}}, {"scan_3", []string{"scan_3.png"}}}},
		{"numéros de mois jamais réunis", []string{"BL 2026-01.jpg", "BL 2026-02.jpg"}, true,
			[]Group{{"BL 2026-01", []string{"BL 2026-01.jpg"}}, {"BL 2026-02", []string{"BL 2026-02.jpg"}}}},
		{"tiret avec base", []string{"NOTE 4512.jpg", "NOTE 4512-2.jpg"}, true,
			[]Group{{"NOTE 4512", []string{"NOTE 4512.jpg", "NOTE 4512-2.jpg"}}}},
		{"bornes", []string{"x.jpg", "x (0).jpg", "x (100).jpg"}, true,
			[]Group{{"x", []string{"x.jpg"}}, {"x (0)", []string{"x (0).jpg"}}, {"x (100)", []string{"x (100).jpg"}}}},
		{"forme _v2", []string{"doc.jpg", "doc_v2.jpg"}, true,
			[]Group{{"doc", []string{"doc.jpg", "doc_v2.jpg"}}}},
		{"espace avant l'extension", []string{"NOTE.jpg", "NOTE (2) .jpg"}, true,
			[]Group{{"NOTE", []string{"NOTE.jpg", "NOTE (2) .jpg"}}}},
		{"suite incomplète", []string{"scan_2.png", "scan_3.png"}, true,
			[]Group{{"scan_2", []string{"scan_2.png"}}, {"scan_3", []string{"scan_3.png"}}}},
		{"casse et espaces", []string{"Doc.JPG", "doc  (2).jpg"}, true,
			[]Group{{"Doc", []string{"Doc.JPG", "doc  (2).jpg"}}}},
		{"même nom, extensions différentes", []string{"a.png", "a.jpg"}, true,
			[]Group{{"a", []string{"a.jpg", "a.png"}}}},
		{"marque seule", []string{"image (2).jpg"}, true,
			[]Group{{"image", []string{"image (2).jpg"}}}},
		{"page et p", []string{"bl page 2.jpg", "bl.jpg", "bl_p3.jpg", "bl-v4.jpg"}, true,
			[]Group{{"bl", []string{"bl.jpg", "bl page 2.jpg", "bl_p3.jpg", "bl-v4.jpg"}}}},
		{"une seule marque retirée", []string{"x (2) (3).jpg"}, true,
			[]Group{{"x (2)", []string{"x (2) (3).jpg"}}}},
		{"toutes les marques de la règle", []string{"x.jpg", "x (2).jpg", "x(3).jpg", "x v4.jpg", "x_v5.jpg", "x-v6.jpg", "x page 7.jpg", "x_p8.jpg", "x-p99.jpg"}, true,
			[]Group{{"x", []string{"x.jpg", "x (2).jpg", "x(3).jpg", "x v4.jpg", "x_v5.jpg", "x-v6.jpg", "x page 7.jpg", "x_p8.jpg", "x-p99.jpg"}}}},
		{"marques, majuscules et espaces en double", []string{"x.jpg", "x  V2.jpg", "x  PAGE  3.jpg", "x_P4.jpg"}, true,
			[]Group{{"x", []string{"x.jpg", "x  V2.jpg", "x  PAGE  3.jpg", "x_P4.jpg"}}}},
		{"p après un espace : deux parkings", []string{"Parking P1.jpg", "Parking P2.jpg"}, true,
			[]Group{{"Parking P1", []string{"Parking P1.jpg"}}, {"Parking P2", []string{"Parking P2.jpg"}}}},
		{"p après un espace, avec base", []string{"Parking.jpg", "Parking p2.jpg"}, true,
			[]Group{{"Parking", []string{"Parking.jpg"}}, {"Parking p2", []string{"Parking p2.jpg"}}}},
		{"page après un tiret bas", []string{"x.jpg", "x_page 2.jpg"}, true,
			[]Group{{"x", []string{"x.jpg"}}, {"x_page 2", []string{"x_page 2.jpg"}}}},
		{"page après un tiret", []string{"x.jpg", "x-page 2.jpg"}, true,
			[]Group{{"x", []string{"x.jpg"}}, {"x-page 2", []string{"x-page 2.jpg"}}}},
		{"v séparé du numéro", []string{"x.jpg", "x v 2.jpg"}, true,
			[]Group{{"x", []string{"x.jpg"}}, {"x v 2", []string{"x v 2.jpg"}}}},
		{"v séparé du numéro, tiret bas", []string{"x.jpg", "x_v 2.jpg"}, true,
			[]Group{{"x", []string{"x.jpg"}}, {"x_v 2", []string{"x_v 2.jpg"}}}},
		{"page collé au numéro", []string{"x.jpg", "x page2.jpg"}, true,
			[]Group{{"x", []string{"x.jpg"}}, {"x page2", []string{"x page2.jpg"}}}},
		{"v collé au nom", []string{"x.jpg", "xv2.jpg"}, true,
			[]Group{{"x", []string{"x.jpg"}}, {"xv2", []string{"xv2.jpg"}}}},
		// Possible seulement si le système distingue les majuscules.
		{"même nom à la casse près", []string{"a.jpg", "A.jpg"}, true,
			[]Group{{"A", []string{"A.jpg"}}, {"a", []string{"a.jpg"}}}},
		{"même nom à la casse près, avec marques", []string{"a.jpg", "A.jpg", "a (2).jpg", "A_2.jpg", "A v3.jpg"}, true,
			[]Group{{"A", []string{"A.jpg", "A_2.jpg", "A v3.jpg"}}, {"a", []string{"a.jpg", "a (2).jpg"}}}},
		{"même marque à la casse près", []string{"a.jpg", "a (2).jpg", "A (2).jpg"}, true,
			[]Group{{"A", []string{"A (2).jpg"}}, {"a", []string{"a.jpg", "a (2).jpg"}}}},
		{"casse mêlée, numéro simple sans base exacte", []string{"note.jpg", "NOTE.jpg", "Note_2.jpg"}, true,
			[]Group{{"NOTE", []string{"NOTE.jpg"}}, {"Note_2", []string{"Note_2.jpg"}}, {"note", []string{"note.jpg"}}}},
		{"les autres noms ne sont pas touchés", []string{"a.jpg", "A.jpg", "Doc.jpg", "doc (2).jpg"}, true,
			[]Group{{"A", []string{"A.jpg"}}, {"Doc", []string{"Doc.jpg", "doc (2).jpg"}}, {"a", []string{"a.jpg"}}}},
		{"même nom à la casse près, désactivé", []string{"a.jpg", "A.jpg"}, false,
			[]Group{{"A", []string{"A.jpg"}}, {"a", []string{"a.jpg"}}}},
		// « é » en une seule lettre, ou « e » suivi d'un accent (téléphones, Mac) : le même nom.
		{"accents écrits de deux façons", []string{"e\u0301te\u0301.jpg", "\u00e9t\u00e9 (2).jpg"}, true,
			[]Group{{"e\u0301te\u0301", []string{"e\u0301te\u0301.jpg", "\u00e9t\u00e9 (2).jpg"}}}},
		{"accents, numéro simple avec base", []string{"\u00e9t\u00e9.jpg", "e\u0301te\u0301_2.jpg"}, true,
			[]Group{{"\u00e9t\u00e9", []string{"\u00e9t\u00e9.jpg", "e\u0301te\u0301_2.jpg"}}}},
		{"accents et casse", []string{"E\u0301.jpg", "\u00e9.jpg", "e\u0301 (2).jpg"}, true,
			[]Group{{"E\u0301", []string{"E\u0301.jpg"}}, {"\u00e9", []string{"\u00e9.jpg", "e\u0301 (2).jpg"}}}},
		// « Müller » et « Möller » écrits en Latin-1, par un envoi FTP sous Linux.
		{"noms hors UTF-8", []string{"M\xfcller.jpg", "M\xf6ller.png"}, true,
			[]Group{{"M\xf6ller", []string{"M\xf6ller.png"}}, {"M\xfcller", []string{"M\xfcller.jpg"}}}},
		{"noms hors UTF-8, avec marques", []string{"M\xfcller.jpg", "M\xf6ller (2).jpg", "M\xf6ller_3.jpg", "M\xfcller_2.jpg"}, true,
			[]Group{{"M\xf6ller", []string{"M\xf6ller (2).jpg"}}, {"M\xf6ller_3", []string{"M\xf6ller_3.jpg"}}, {"M\xfcller", []string{"M\xfcller.jpg", "M\xfcller_2.jpg"}}}},
		{"regroupement désactivé", []string{"NOTE 4512.jpg", "NOTE 4512 (2).jpg"}, false,
			[]Group{{"NOTE 4512", []string{"NOTE 4512.jpg"}}, {"NOTE 4512 (2)", []string{"NOTE 4512 (2).jpg"}}}},
	}
	for _, c := range cases {
		if got := Make(c.in, c.enabled); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, c.want)
		}
	}
}
