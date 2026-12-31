package run

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"alchidocs/internal/linktest"
)

const specialReason = "fichier ignoré (lien ou fichier spécial)"

// secrets pose, hors de l'entrée, un PDF et une image à ne jamais sortir.
func secrets(t *testing.T) (pdf, photo string) {
	t.Helper()
	dir := t.TempDir()
	pdf, photo = filepath.Join(dir, "secret.pdf"), filepath.Join(dir, "secret.jpg")
	write(t, pdf, photoPDF(t))
	put(t, "petit.jpg", photo)
	return pdf, photo
}

// Un lien posé dans le dossier d'entrée ne fait sortir aucun fichier : ni PDF, ni
// copie, ni déplacement.
func TestExecuteLiens(t *testing.T) {
	for name, prepare := range map[string]func(*testing.T){
		"même volume":  func(*testing.T) {},
		"autre volume": forceCopy,
	} {
		t.Run(name, func(t *testing.T) {
			prepare(t)
			in, o := reportDirs(t)
			pdf, photo := secrets(t)
			before := [][32]byte{sum(t, pdf), sum(t, photo)}
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			linktest.Symlink(t, pdf, filepath.Join(in, "b.pdf"))
			linktest.Symlink(t, photo, filepath.Join(in, "c.jpg"))
			linktest.Symlink(t, photo, filepath.Join(in, "d.docx"))
			linktest.Symlink(t, filepath.Join(in, "absent"), filepath.Join(in, "e.jpg"))
			redirect(t, filepath.Dir(pdf), filepath.Join(in, "dossier.jpg")) // comme un dossier : en silence

			res := execute(t, o)

			want := map[string]string{"b.pdf": specialReason, "c.jpg": specialReason, "d.docx": specialReason, "e.jpg": specialReason}
			if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Skipped) != 4 {
				t.Errorf("Skipped = %+v", res.Skipped)
			}
			wantNames(t, in, "b.pdf", "c.jpg", "d.docx", "e.jpg", "dossier.jpg")
			wantNames(t, o.Out, "a.pdf")
			wantNames(t, o.Done, "a.jpg")
			wantNames(t, o.Errors)
			if sum(t, pdf) != before[0] || sum(t, photo) != before[1] {
				t.Error("une cible a changé")
			}
			if n := strings.Count(string(read(t, o.Report)), specialReason); n != 4 {
				t.Errorf("%d lignes de suivi, attendu 4", n)
			}
			if bilan := Bilan(res, o.Out); strings.Count(bilan, "b.pdf   ("+specialReason+")") != 1 {
				t.Errorf("bilan %q", bilan)
			}
		})
	}
}

// Un fichier désigné un à un suit la même règle, même si le lien ne mène à rien.
func TestExecuteLienDesigne(t *testing.T) {
	in, o := dirs(t)
	_, photo := secrets(t)
	link, broken := filepath.Join(in, "c.jpg"), filepath.Join(in, "e.jpg")
	linktest.Symlink(t, photo, link)
	linktest.Symlink(t, filepath.Join(in, "absent"), broken)
	o.In = []string{link, broken}

	res := execute(t, o)

	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"c.jpg": specialReason, "e.jpg": specialReason}) {
		t.Errorf("Skipped = %+v", res.Skipped)
	}
	wantNames(t, o.Out)
	wantNames(t, in, "c.jpg", "e.jpg")
}

// Le fichier devient un lien entre la liste et la lecture : la cible n'est pas lue.
func TestExecuteLienApresLaListe(t *testing.T) {
	in, o := dirs(t)
	pdf, _ := secrets(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "b.pdf"))
	linktest.Symlink(t, pdf, filepath.Join(in, "x"))
	os.Remove(filepath.Join(in, "x"))
	afterRead(t, "a.jpg", func() {
		os.Remove(filepath.Join(in, "b.pdf"))
		linktest.Symlink(t, pdf, filepath.Join(in, "b.pdf"))
	})

	res := execute(t, o)

	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"b.pdf": specialReason}) {
		t.Errorf("Skipped = %+v", res.Skipped)
	}
	wantNames(t, o.Out, "a.pdf")
	wantNames(t, in, "b.pdf")
	wantNames(t, o.Errors)
}

// Après sa lecture, le fichier est remplacé par un lien : la cible n'est pas copiée,
// et la page lue n'est pas publiée.
func TestExecuteLienApresLaLecture(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	_, photo := secrets(t)
	a := filepath.Join(in, "a.jpg")
	put(t, "petit.jpg", a)
	linktest.Symlink(t, photo, filepath.Join(in, "x"))
	os.Remove(filepath.Join(in, "x"))
	afterRead(t, "a.jpg", func() {
		os.Remove(a)
		linktest.Symlink(t, photo, a)
	})

	execute(t, o)

	wantNames(t, o.Out)
	wantNames(t, o.Done)
	wantNames(t, o.Errors)
	wantNames(t, in, "a.jpg")
}

// La copie vers un autre volume ne suit pas un lien.
func TestMoveIntoLien(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	_, photo := secrets(t)
	link := filepath.Join(in, "a.jpg")
	linktest.Symlink(t, photo, link)
	mkdir(t, o.Done)
	if err := moveInto(link, o.Done, nil); err == nil {
		t.Error("lien rangé")
	}
	wantNames(t, o.Done)
	wantNames(t, in, "a.jpg")
}

// Le fichier de suivi n'est pas écrit à travers un lien, qu'il mène à un fichier de
// suivi, ou à rien.
func TestSuiviLien(t *testing.T) {
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	real, absent := filepath.Join(t.TempDir(), "vrai.csv"), filepath.Join(t.TempDir(), "absent.csv")
	write(t, real, []byte(reportHeader+"\r\n"))
	o.Done = ""
	mkdir(t, filepath.Dir(o.Report))
	for _, target := range []string{real, absent} {
		linktest.Symlink(t, target, o.Report)
		res := execute(t, o)
		if want := "Le fichier de suivi suivi.csv est un lien ou un fichier spécial : rien n'y a été écrit."; len(res.Warnings) != 1 || res.Warnings[0] != want {
			t.Errorf("avertissements %q", res.Warnings)
		}
		os.Remove(o.Report)
	}
	wantFile(t, real, reportHeader+"\r\n")
	if _, err := os.Lstat(absent); err == nil {
		t.Error("la cible a été créée")
	}
}

// Un dossier de rangement placé dans l'entrée ne peut pas être un lien, ni être
// derrière un lien. Hors de l'entrée, il le peut. Pareil pour le dossier du suivi et du
// journal, où les noms des documents seraient écrits.
func TestDossierDeRangementLien(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	elsewhere := t.TempDir()
	redirect(t, elsewhere, filepath.Join(in, "Ailleurs"))
	link := filepath.Join(filepath.Dir(in), "Lien")
	redirect(t, elsewhere, link)
	inside := filepath.Join(in, "Ailleurs")

	for want, change := range map[string]func(*Options){
		"Le dossier « Traités » est un raccourci vers un autre dossier : indiquez le vrai dossier.":          func(o *Options) { o.Done = inside },
		"Le dossier « Erreurs » est un raccourci vers un autre dossier : indiquez le vrai dossier.":          func(o *Options) { o.Errors = filepath.Join(inside, "x", "y") },
		"Le dossier de sortie est un raccourci vers un autre dossier : indiquez le vrai dossier.":            func(o *Options) { o.Out = inside },
		"Le dossier « Traités » est un raccourci vers un autre dossier : indiquez le vrai dossier. ":         func(o *Options) { o.Done = inside; o.In = []string{filepath.Join(in, "a.jpg")} },
		"Le dossier du fichier de suivi est un raccourci vers un autre dossier : indiquez le vrai dossier.":  func(o *Options) { o.Report = filepath.Join(inside, "suivi.csv") },
		"Le dossier du fichier de suivi est un raccourci vers un autre dossier : indiquez le vrai dossier. ": func(o *Options) { o.Report = filepath.Join(inside, "2026", "suivi.csv") },
		"Le dossier du journal est un raccourci vers un autre dossier : indiquez le vrai dossier.":           func(o *Options) { o.Log = filepath.Join(inside, "journal.txt") },
	} {
		bad := o
		change(&bad)
		if _, err := Execute(context.Background(), bad); err == nil || err.Error() != strings.TrimRight(want, " ") {
			t.Errorf("erreur %v, attendu %q", err, want)
		}
	}
	wantNames(t, elsewhere)

	o.Done = link
	o.Out = filepath.Join(in, "PDF") // un vrai dossier dans l'entrée
	o.Report = filepath.Join(in, "Suivi", "suivi.csv")
	if res := execute(t, o); res.ExitCode() != 0 || res.ReportWritten != o.Report {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, elsewhere, "a.jpg")

	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	o.Done, o.Report = "", filepath.Join(link, "suivi.csv")
	if res := execute(t, o); res.ExitCode() != 0 {
		t.Errorf("suivi hors de l'entrée : %+v", res)
	}
	wantNames(t, elsewhere, "a.jpg", "suivi.csv")
}

// Un fichier ignoré est annoncé par Preview comme par Execute.
func TestIgnoredHook(t *testing.T) {
	in, o := dirs(t)
	_, photo := secrets(t)
	link := filepath.Join(in, "c.jpg")
	linktest.Symlink(t, photo, link)
	var got []Skipped
	o.Ignored = func(s Skipped) { got = append(got, s) }
	if _, _, err := Preview(o); err != nil {
		t.Fatal(err)
	}
	execute(t, o)
	if want := (Skipped{File: link, Reason: specialReason}); len(got) != 2 || got[0] != want || got[1] != want {
		t.Errorf("%+v", got)
	}
}

// SetAside ne reçoit que des fichiers : à travers un lien vers un dossier, il viderait
// ce dossier dans « Erreurs ».
func TestSetAsideLienVersUnDossier(t *testing.T) {
	in, o := reportDirs(t)
	pdf, _ := secrets(t)
	victim := filepath.Dir(pdf)
	link, folder, file := filepath.Join(in, "x.jpg"), filepath.Join(in, "sous"), filepath.Join(in, "y.jpg")
	redirect(t, victim, link)
	write(t, filepath.Join(folder, "z.jpg"), []byte("z"))
	write(t, file, []byte("y"))

	res, err := SetAside(o, []string{link, folder, file}, "raison")

	if err != nil {
		t.Fatal(err)
	}
	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"x.jpg": specialReason, "sous": specialReason, "y.jpg": "raison"}) {
		t.Errorf("Skipped = %+v", res.Skipped)
	}
	wantNames(t, victim, "secret.pdf", "secret.jpg")
	wantNames(t, folder, "z.jpg")
	wantNames(t, in, "x.jpg", "sous")
	wantNames(t, o.Errors, "y.jpg")
}

// Un fichier remplacé entre la liste et le rangement n'est plus celui qu'on voulait
// ranger : il reste en place, et c'est dit. Skip est appelé pendant la liste.
func TestSetAsideRemplaceApresLaListe(t *testing.T) {
	in, o := dirs(t)
	pdf, _ := secrets(t)
	victim := filepath.Dir(pdf)
	at := func(name string) string { return filepath.Join(in, name) }
	for _, name := range []string{"lien.jpg", "change.jpg", "parti.jpg", "z.jpg"} {
		write(t, at(name), []byte("x"))
	}
	o.Skip = func(path string, _ fs.FileInfo) bool {
		if filepath.Base(path) == "z.jpg" {
			os.Remove(at("lien.jpg"))
			redirect(t, victim, at("lien.jpg"))
			write(t, at("change.jpg"), []byte("nouvelle version"))
			os.Remove(at("parti.jpg"))
		}
		return false
	}

	res, err := SetAside(o, []string{at("lien.jpg"), at("change.jpg"), at("parti.jpg"), at("z.jpg")}, "raison")

	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"lien.jpg": specialReason, "change.jpg": changing, "parti.jpg": unavailable, "z.jpg": "raison"}
	if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Warnings) != 0 {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, o.Errors, "z.jpg")
	wantNames(t, in, "lien.jpg", "change.jpg")
	wantNames(t, victim, "secret.pdf", "secret.jpg")
}

// swap met à la place du dossier dir un lien vers target, comme un autre programme le
// ferait ; faux si le système refuse.
func swap(t *testing.T, target, dir string) bool {
	t.Helper()
	if err := os.Rename(dir, dir+" d'avant"); err != nil {
		return false
	}
	redirect(t, target, dir)
	return true
}

// Un dossier de rangement remplacé par un lien après le contrôle de la liste : tout est
// refusé avant la première conversion. Skip est appelé pendant la liste.
func TestDossierDeRangementEchangeApresLaListe(t *testing.T) {
	for name, launch := range map[string]func(Options) (Result, error){
		"Execute": func(o Options) (Result, error) { return Execute(context.Background(), o) },
		"SetAside": func(o Options) (Result, error) {
			return SetAside(o, []string{filepath.Join(o.In[0], "a.docx")}, "raison")
		},
	} {
		in, o := dirs(t)
		elsewhere := t.TempDir()
		write(t, filepath.Join(in, "a.docx"), []byte("x"))
		o.Errors = filepath.Join(in, "Erreurs")
		mkdir(t, o.Errors)
		o.Skip = func(string, fs.FileInfo) bool {
			if !swap(t, elsewhere, o.Errors) {
				t.Errorf("%s : échange impossible", name)
			}
			return false
		}
		_, err := launch(o)
		if want := "Le dossier « Erreurs » est un raccourci vers un autre dossier : indiquez le vrai dossier."; err == nil || err.Error() != want {
			t.Errorf("%s : erreur %v, attendu %q", name, err, want)
		}
		wantNames(t, elsewhere)
		wantNames(t, in, "a.docx", "Erreurs", "Erreurs d'avant")
	}
}

// Check est appelé une fois les dossiers créés, et avant toute conversion. Celui du suivi
// ne l'est d'avance que sous l'entrée, où un lien pourrait être posé à sa place.
func TestCheckHook(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	refusal := errors.New("refus")
	below, beside := filepath.Join(in, "Suivi"), filepath.Join(filepath.Dir(in), "Suivi")
	for _, dir := range []string{below, beside} {
		o.Report = filepath.Join(dir, "suivi.csv")
		o.Check = func() error {
			for _, dir := range []string{o.Out, o.Done, o.Errors, below} {
				if _, err := os.Stat(dir); err != nil {
					t.Error(err)
				}
			}
			return refusal
		}
		if res, err := Execute(context.Background(), o); err != refusal || len(res.Made) != 0 {
			t.Errorf("%+v, %v", res, err)
		}
	}
	if _, err := os.Stat(beside); err == nil {
		t.Error("dossier du suivi créé pour rien")
	}
	wantNames(t, in, "a.jpg", "Suivi")
	wantNames(t, o.Out)
}

// Un lien vers l'entrée, placé dans l'entrée, n'est pas l'entrée : un dossier de rangement
// atteint par lui l'est par un lien, que le déposant peut faire mener ailleurs.
func TestLienVersLEntree(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	redirect(t, in, filepath.Join(in, "Retour"))
	o.Done = filepath.Join(in, "Retour", "Traités")
	want := "Le dossier « Traités » est un raccourci vers un autre dossier : indiquez le vrai dossier."
	if _, err := Execute(context.Background(), o); err == nil || err.Error() != want {
		t.Errorf("erreur %v, attendu %q", err, want)
	}
	wantNames(t, in, "a.jpg", "Retour")
}

// Des originaux pris dans beaucoup de dossiers : tenir ces dossiers ne demande pas de les
// comparer tous entre eux. Le temps croîtrait comme le carré de leur nombre.
func TestBeaucoupDeDossiers(t *testing.T) {
	calls := 0
	old := stat
	stat = func(path string) (os.FileInfo, error) { calls++; return old(path) }
	t.Cleanup(func() { stat = old })
	count := func(folders int) int {
		in, o := dirs(t)
		o.In = nil
		for i := range folders {
			path := filepath.Join(in, fmt.Sprintf("client %d", i), "a.docx")
			write(t, path, []byte("x"))
			o.In = append(o.In, path)
		}
		calls = 0
		if res := execute(t, o); len(res.Skipped) != folders || len(res.Warnings) != 0 {
			t.Fatalf("Result = %+v", res)
		}
		return calls
	}
	if few, many := count(10), count(40); many > 5*few {
		t.Errorf("%d accès au disque pour 10 dossiers, %d pour 40", few, many)
	}
}
