package run

import (
	"path/filepath"
	"testing"
)

func TestBilan(t *testing.T) {
	in := func(name string) string { return filepath.Join("entree", name) }
	r := Result{
		Made: []Made{
			{PDF: filepath.Join("PDF", "NOTE 4512.pdf"), Pages: 3, Sources: []string{in("NOTE 4512.jpg"), in("NOTE 4512 (2).jpg"), in("NOTE 4512 (3).heic")}},
			{PDF: filepath.Join("PDF", "BL 778.pdf"), Pages: 1, Sources: []string{in("BL 778.jpg")}},
		},
		Skipped: []Skipped{{File: in("notes.docx"), Reason: "format non pris en charge"}},
	}
	want := "2 PDF créés dans « PDF » :\n" +
		"  NOTE 4512.pdf   (3 pages : NOTE 4512.jpg, NOTE 4512 (2).jpg, NOTE 4512 (3).heic)\n" +
		"  BL 778.pdf   (1 page)\n" +
		"1 fichier laissé de côté :\n" +
		"  notes.docx   (format non pris en charge)\n"
	if got := Bilan(r, filepath.Join("racine", "PDF")); got != want {
		t.Errorf("Bilan :\n%q\nattendu :\n%q", got, want)
	}
}

// Une racine n'a pas de nom : le lecteur la désigne.
func TestBilanRacine(t *testing.T) {
	if filepath.VolumeName(`D:\`) == "" {
		t.Skip("lecteurs de Windows")
	}
	r := Result{Made: []Made{{PDF: `D:\a.pdf`, Pages: 1, Sources: []string{"a.jpg"}}}}
	want := "1 PDF créé dans « D:\\ » :\n  a.pdf   (1 page)\n"
	if got := Bilan(r, `D:\`); got != want {
		t.Errorf("Bilan = %q, attendu %q", got, want)
	}
}

func TestBilanVide(t *testing.T) {
	if got, want := Bilan(Result{}, "PDF"), "Aucun fichier à convertir.\n"; got != want {
		t.Errorf("Bilan = %q, attendu %q", got, want)
	}
}

func TestBilanSingulier(t *testing.T) {
	r := Result{Made: []Made{{PDF: "trois-pages.pdf", Pages: 3, Sources: []string{"trois-pages.tiff"}}}}
	want := "1 PDF créé dans « PDF » :\n  trois-pages.pdf   (3 pages)\n"
	if got := Bilan(r, "PDF"); got != want {
		t.Errorf("Bilan = %q, attendu %q", got, want)
	}
}

func TestBilanLaissesEtAvertissements(t *testing.T) {
	r := Result{
		Skipped:  []Skipped{{File: "a.docx", Reason: "format non pris en charge"}, {File: "vide.jpg", Reason: "fichier illisible"}},
		Warnings: []string{"a.docx n'a pas pu être rangé."},
	}
	want := "2 fichiers laissés de côté :\n" +
		"  a.docx   (format non pris en charge)\n" +
		"  vide.jpg   (fichier illisible)\n" +
		"Attention : a.docx n'a pas pu être rangé.\n"
	if got := Bilan(r, "PDF"); got != want {
		t.Errorf("Bilan = %q, attendu %q", got, want)
	}
}

func TestBilanSuivi(t *testing.T) {
	r := Result{
		Made:          []Made{{PDF: "a.pdf", Pages: 1, Sources: []string{"a.jpg"}}},
		Warnings:      []string{"x."},
		ReportWritten: filepath.Join("racine", "suivi.csv"),
	}
	want := "1 PDF créé dans « PDF » :\n  a.pdf   (1 page)\nAttention : x.\nSuivi ajouté dans « suivi.csv ».\n"
	if got := Bilan(r, "PDF"); got != want {
		t.Errorf("Bilan = %q, attendu %q", got, want)
	}
}

// Aucun nom ne commande le terminal, ne fabrique une fausse ligne ni n'inverse le sens
// d'écriture dans le bilan.
func TestBilanNomsHostiles(t *testing.T) {
	const nasty = "a\n1 PDF créé\x1b[31m\u202egpj.exe"
	got := Bilan(Result{
		Made:          []Made{{PDF: nasty + ".pdf", Pages: 2, Sources: []string{nasty, "b\u061c.jpg"}}},
		Skipped:       []Skipped{{File: nasty, Reason: "groupe incomplet : " + nasty + " est illisible"}},
		Warnings:      []string{nasty + " n'a pas pu être rangé."},
		ReportWritten: nasty,
	}, nasty)
	const clean = "a?1 PDF créé?[31m?gpj.exe"
	want := "1 PDF créé dans « " + clean + " » :\n  " + clean + ".pdf   (2 pages : " + clean + ", b?.jpg)\n" +
		"1 fichier laissé de côté :\n  " + clean + "   (groupe incomplet : " + clean + " est illisible)\n" +
		"Attention : " + clean + " n'a pas pu être rangé.\nSuivi ajouté dans « " + clean + " ».\n"
	if got != want {
		t.Errorf("%q\nattendu\n%q", got, want)
	}
}

func TestVisible(t *testing.T) {
	for _, r := range "\x00\x1b\n\x7f\u0085\u009b\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u2028\u2029" {
		if got := Visible("a" + string(r) + "b"); got != "a?b" {
			t.Errorf("%U : %q", r, got)
		}
	}
	if s := "Été n° 12 – « NOTE » 🚚 \u00a0e\u0301"; Visible(s) != s {
		t.Errorf("%q", Visible(s))
	}
}
