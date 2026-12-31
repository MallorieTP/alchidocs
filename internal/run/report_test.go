package run

import (
	"context"
	"encoding/csv"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const head = "\ufeffdate;statut;fichier;pdf;pages;raison\r\n"

// clock fige la date des lignes du fichier de suivi.
func clock(t *testing.T) {
	t.Helper()
	old := now
	now = func() time.Time { return time.Date(2026, 12, 22, 14, 5, 9, 0, time.Local) }
	t.Cleanup(func() { now = old })
}

// reportDirs rend des options avec un fichier de suivi hors du dossier d'entrée,
// dans un dossier qui n'existe pas encore.
func reportDirs(t *testing.T) (in string, o Options) {
	t.Helper()
	clock(t)
	in, o = dirs(t)
	o.Report = filepath.Join(filepath.Dir(in), "Suivi", "suivi.csv")
	return in, o
}

// rows relit le fichier de suivi avec un lecteur CSV.
func rows(t *testing.T, path string) [][]string {
	t.Helper()
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(read(t, path)), "\ufeff")))
	r.Comma = ';'
	all, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	if got := string(read(t, path)); got != want {
		t.Errorf("%s :\n%q\nattendu :\n%q", filepath.Base(path), got, want)
	}
}

func TestSuiviNouveauPuisAjout(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))

	res := execute(t, o)

	converted := "2026-12-22 14:05:09;converti;" + filepath.Join(in, "a.jpg") + ";" + filepath.Join(o.Out, "a.pdf") + ";1;\r\n"
	skipped := "2026-12-22 14:05:09;non_converti;" + filepath.Join(in, "notes.docx") + ";;;format non pris en charge\r\n"
	wantFile(t, o.Report, head+converted+skipped)
	if res.ReportWritten != o.Report || len(res.Warnings) != 0 {
		t.Errorf("Result = %+v", res)
	}

	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	execute(t, o)

	again := "2026-12-22 14:05:09;converti;" + filepath.Join(in, "a.jpg") + ";" + filepath.Join(o.Out, "a (2).pdf") + ";1;\r\n"
	wantFile(t, o.Report, head+converted+skipped+again)
	wantNames(t, filepath.Dir(o.Report), "suivi.csv")
}

func TestSuiviGroupe(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "NOTE 1.jpg"))
	put(t, "scan.png", filepath.Join(in, "NOTE 1 (2).png"))

	execute(t, o)

	const date = "2026-12-22 14:05:09"
	pdf := filepath.Join(o.Out, "NOTE 1.pdf")
	want := [][]string{
		{"date", "statut", "fichier", "pdf", "pages", "raison"},
		{date, "converti", filepath.Join(in, "NOTE 1.jpg"), pdf, "2", ""},
		{date, "converti", filepath.Join(in, "NOTE 1 (2).png"), pdf, "2", ""},
	}
	if got := rows(t, o.Report); !reflect.DeepEqual(got, want) {
		t.Errorf("lignes = %q, attendu %q", got, want)
	}
}

// Windows interdit le guillemet dans un nom de fichier : le résultat est fabriqué.
func TestSuiviGuillemetsEtPointVirgule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "suivi.csv")
	res := Result{Skipped: []Skipped{{File: `C:\x\BL ; "urgent".docx`, Reason: "format non pris en charge"}}}

	res.report(Options{Report: path}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local))

	wantFile(t, path, head+`2026-01-02 03:04:05;non_converti;"C:\x\BL ; ""urgent"".docx";;;format non pris en charge`+"\r\n")
	if got := rows(t, path)[1][2]; got != res.Skipped[0].File {
		t.Errorf("fichier relu %q", got)
	}
}

func TestSuiviFichierEtranger(t *testing.T) {
	for name, content := range map[string]string{
		"autre CSV":          "client;montant\r\nX;12\r\n",
		"entête prolongée":   "date;statut;fichier;pdf;pages;raison;client\r\n",
		"entête sans fin":    "date;statut;fichier;pdf;pages;raisonx",
		"autre texte":        "x",
		"entête en 2e ligne": "\r\ndate;statut;fichier;pdf;pages;raison\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			in, o := reportDirs(t)
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			write(t, o.Report, []byte(content))

			res := execute(t, o)

			wantFile(t, o.Report, content)
			want := []string{"Le fichier de suivi suivi.csv existe déjà et n'est pas un fichier de suivi : rien n'y a été écrit."}
			if !reflect.DeepEqual(res.Warnings, want) || res.ExitCode() != 1 || res.ReportWritten != "" {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
			wantNames(t, o.Out, "a.pdf")
		})
	}
}

// Ce qu'un fichier déjà là devient après un lancement : before + added.
func TestSuiviFichierExistant(t *testing.T) {
	const plain = "date;statut;fichier;pdf;pages;raison"
	for name, c := range map[string]struct{ before, start string }{
		"vide":                   {"", head},
		"entête seule":           {head, head},
		"entête sans fin":        {plain, plain + "\r\n"},
		"sans saut de ligne":     {head + "a;b", head + "a;b\r\n"},
		"sans BOM, fins de Unix": {plain + "\na;b\n", plain + "\na;b\n"},
	} {
		t.Run(name, func(t *testing.T) {
			in, o := reportDirs(t)
			write(t, filepath.Join(in, "notes.docx"), []byte("x"))
			write(t, o.Report, []byte(c.before))

			res := execute(t, o)

			wantFile(t, o.Report, c.start+"2026-12-22 14:05:09;non_converti;"+filepath.Join(in, "notes.docx")+";;;format non pris en charge\r\n")
			if len(res.Warnings) != 0 {
				t.Errorf("Warnings = %q", res.Warnings)
			}
		})
	}
}

func TestSuiviRienAConvertir(t *testing.T) {
	_, o := reportDirs(t)
	res := execute(t, o)
	wantNames(t, filepath.Dir(filepath.Dir(o.Report)), "entree", "PDF", "Traités", "Erreurs") // pas de « Suivi »
	if res.ReportWritten != "" || res.ExitCode() != 0 {
		t.Errorf("Result = %+v", res)
	}

	write(t, o.Report, []byte("intact"))
	execute(t, o)
	wantFile(t, o.Report, "intact")
}

func TestSuiviRefus(t *testing.T) {
	const inside = "Le fichier de suivi ne peut pas être dans le dossier des fichiers à convertir : "
	const isDir = "Le fichier de suivi ne peut pas être un dossier : "
	cases := map[string]func(in string, o *Options) string{
		"dans l'entrée": func(in string, o *Options) string {
			o.Report = filepath.Join(in, "suivi.csv")
			return inside + o.Report
		},
		"dans l'entrée, casse": func(in string, o *Options) string {
			o.Report = filepath.Join(filepath.Dir(in), "ENTREE", "suivi.csv")
			return inside + o.Report
		},
		"à côté d'un fichier donné": func(in string, o *Options) string {
			o.In = []string{filepath.Join(in, "a.jpg")}
			o.Report = filepath.Join(in, "suivi.csv")
			return inside + o.Report
		},
		"un dossier": func(in string, o *Options) string {
			o.Report = filepath.Dir(in)
			return isDir + o.Report
		},
		"un dossier absent": func(in string, o *Options) string {
			o.Report = filepath.Join(filepath.Dir(in), "nouveau") + string(filepath.Separator)
			return isDir + o.Report
		},
		"dans Traités": func(in string, o *Options) string {
			o.Report = filepath.Join(o.Done, "suivi.csv")
			return "Le fichier de suivi ne peut pas être dans le dossier « Traités » : " + o.Report
		},
		"dans Erreurs, au nom d'un original vide": func(in string, o *Options) string {
			o.Report = filepath.Join(filepath.Dir(in), "ERREURS", "a.jpg")
			return "Le fichier de suivi ne peut pas être dans le dossier « Erreurs » : " + o.Report
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			in, o := reportDirs(t)
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			want := change(in, &o)

			_, err := Execute(context.Background(), o)

			if err == nil || err.Error() != want {
				t.Errorf("erreur %v, attendu %q", err, want)
			}
			wantNames(t, in, "a.jpg")
			wantNames(t, filepath.Dir(in), "entree") // rien n'a été créé
		})
	}
}

// Le dossier de sortie, lui, est permis.
func TestSuiviDansLaSortie(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	o.Report = filepath.Join(o.Out, "suivi.csv")
	execute(t, o)
	wantNames(t, o.Out, "a.pdf", "suivi.csv")
}

func TestSuiviCheminRelatif(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	root := filepath.Dir(in)
	t.Chdir(root)
	o.Report = "suivi.csv"

	res := execute(t, o)

	if res.ReportWritten != filepath.Join(root, "suivi.csv") || len(rows(t, res.ReportWritten)) != 2 {
		t.Errorf("Result = %+v", res)
	}
}

// Le dossier du fichier de suivi ne peut pas être créé : les PDF restent faits.
func TestSuiviDossierImpossible(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	write(t, filepath.Dir(o.Report), []byte("un fichier à la place du dossier"))

	res := execute(t, o)

	want := []string{"Le fichier de suivi suivi.csv n'a pas pu être écrit (est-il ouvert dans un autre programme ?)."}
	if !reflect.DeepEqual(res.Warnings, want) || res.ExitCode() != 1 || res.ReportWritten != "" {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
	wantNames(t, o.Out, "a.pdf")
}

// Un nom venu de l'extérieur ne doit pas devenir une formule dans un tableur.
func TestSuiviPasDeFormule(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "=cmd.jpg"))
	for _, n := range []string{"+a.docx", "-a.docx", "@a.docx"} {
		write(t, filepath.Join(in, n), []byte("x"))
	}
	t.Chdir(in)
	o.In = []string{"."}

	execute(t, o)

	all := rows(t, o.Report)
	if len(all) != 5 {
		t.Fatalf("lignes = %q", all)
	}
	for _, row := range all {
		for _, cell := range row {
			if cell != "" && strings.ContainsRune("=+-@", rune(cell[0])) {
				t.Errorf("cellule %q", cell)
			}
		}
	}
}

// Ce qui a déjà été rangé avant l'interruption est noté.
func TestSuiviInterrompu(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))
	ctx, cancel := context.WithCancel(context.Background())
	date := now()
	now = func() time.Time { cancel(); return date } // interrompu juste après le départ

	if _, err := Execute(ctx, o); err == nil {
		t.Fatal("erreur attendue")
	}

	if got := rows(t, o.Report); len(got) != 2 || got[1][2] != filepath.Join(in, "notes.docx") {
		t.Errorf("lignes = %q", got)
	}
}
