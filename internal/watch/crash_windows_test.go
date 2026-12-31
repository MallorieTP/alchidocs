package watch

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"golang.org/x/sys/windows"

	"alchidocs/internal/linktest"
)

// redirect fait de link un autre nom du dossier target : une jonction, qui ne demande
// aucun droit particulier.
func redirect(t *testing.T, target, link string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("%v : %s", err, out)
	}
	t.Cleanup(func() { os.Remove(link) }) // la jonction seule, pas son contenu
}

// Du démarrage à l'arrêt, le dossier du journal, s'il est sous le dossier surveillé, ne peut
// pas être échangé contre une jonction, même vidé de son journal : les noms des documents
// s'écriraient ailleurs. Une surveillance refusée ne le tient plus.
func TestDossierDuJournalTenu(t *testing.T) {
	var out bytes.Buffer
	in, c := config(t, &out)
	c.Options.Log = filepath.Join(in, "Journal", "2026", "journal.txt")
	dirs := []string{filepath.Join(in, "Journal", "2026"), filepath.Join(in, "Journal")}
	w, err := start(c, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	pid := getpid
	getpid = func() int { return pid() + 1 }
	_, err = start(c, time.Now)
	getpid = pid
	if err == nil {
		t.Error("seconde surveillance acceptée")
	}
	text, _ := os.ReadFile(c.Options.Log)
	os.Remove(c.Options.Log)
	elsewhere := t.TempDir()
	if linktest.InPlace(dirs[0], elsewhere) == nil {
		t.Error("dossier du journal devenu une jonction")
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("écrit ailleurs : %v", entries)
	}
	for _, dir := range dirs {
		if os.Rename(dir, dir+"2") == nil {
			t.Errorf("%s échangé pendant la surveillance", dir)
			os.Rename(dir+"2", dir)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.run(ctx, nil, nil); err != nil {
		t.Error(err)
	}
	for _, dir := range dirs {
		if err := os.Rename(dir, dir+"2"); err != nil {
			t.Errorf("dossier encore tenu : %v", err)
		}
		os.Rename(dir+"2", dir)
	}
	end, _ := os.ReadFile(c.Options.Log)
	text = append(text, end...)
	for _, want := range []string{"Surveillance démarrée", "Démarrage refusé", "Surveillance arrêtée"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("%s : absent du journal %q", want, text)
		}
	}
}

// Une demande d'arrêt tenue par un autre programme ne peut pas être retirée : la
// surveillance démarre, et l'ignore tant qu'elle ne change pas.
func TestDemandeImpossibleARetirer(t *testing.T) {
	b := newBench(t)
	b.put(stopName, "")
	p, _ := windows.UTF16PtrFromString(b.path(stopName))
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	b.restart()
	if got := b.journalLines(stopName); len(got) != 1 {
		t.Errorf("journal %q", got)
	}
	if err := b.w.beat(); err != nil {
		t.Errorf("arrêtée par l'ancienne demande : %v", err)
	}
	// Une nouvelle demande ne peut pas créer le fichier : elle en change la date.
	if err := stop(b.in, b.clock.now()); err != nil {
		t.Fatal(err)
	}
	if err := b.w.beat(); err != errStop {
		t.Errorf("nouvelle demande : %v", err)
	}
}

// Une note tenue par un autre programme au démarrage : tant qu'elle ne peut pas être lue,
// rien n'est converti. La page restante d'un document interrompu sortirait seule.
func TestNoteTenueAuDemarrage(t *testing.T) {
	b := newBench(t)
	b.real()
	if err := os.MkdirAll(b.w.Options.Errors, 0o755); err != nil {
		t.Fatal(err)
	}
	b.photo("NOTE 1 (2).jpg")
	b.photo("z.jpg")
	if err := writeNote(b.w.notePath(), "1\x00NOTE 1.jpg\x00NOTE 1 (2).jpg"); err != nil {
		t.Fatal(err)
	}
	p, _ := windows.UTF16PtrFromString(b.w.notePath())
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.looks(6)
	windows.CloseHandle(h)
	b.wantFolder(b.w.Options.Out)
	unread := "Le fichier " + b.w.noteName() + " de « Erreurs » ne peut pas être lu, et il dit quel document était en cours à l'arrêt du programme : rien n'est converti en attendant."
	if got := b.journalLines(b.w.noteName()); len(got) != 1 || got[0] != "Erreur : "+unread+" Nouvel essai au prochain regard." {
		t.Errorf("journal %q", got)
	}
	b.looks(6)
	b.wantFolder(b.w.Options.Out, "z.pdf")
	b.wantFolder(b.w.Options.Errors, "NOTE 1 (2).jpg")
	if got := b.journalLines("Fin de l'erreur"); len(got) != 1 {
		t.Errorf("journal %q", got)
	}
}

// Une vidéo laissée ouverte par un autre programme reste en place, signalée une fois ; elle
// part dans « Erreurs » au premier regard qui la trouve libre.
func TestFormatInconnuTenuPuisLibre(t *testing.T) {
	b := newBench(t)
	b.real()
	b.put("film.mp4", "film")
	p, _ := windows.UTF16PtrFromString(b.path("film.mp4"))
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.looks(10)
	windows.CloseHandle(h)
	b.wantFolder(b.in, "film.mp4")
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : film.mp4 (fichier indisponible (ouvert dans un autre programme ?))")
	b.looks(1)
	b.wantFolder(b.w.Options.Errors, "film.mp4")
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : film.mp4 (format non pris en charge)")
}

const everyone = "*S-1-1-0"

func TestPDFTemporaireNonRetirable(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("page.jpg")
	out := b.w.Options.Out
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	allow := deny(t, out, "(OI)(CI)(DE,DC)")
	for i := 1; i <= 2; i++ {
		b.looks(20)
		files, err := filepath.Glob(filepath.Join(out, ".alchidocs-*.tmp"))
		if err != nil || len(files) != i || !b.w.manualReview {
			t.Fatalf("temporaires %v, arrêt %v : %v", files, b.w.manualReview, err)
		}
		if err := b.w.run(context.Background(), nil, nil); err == nil {
			t.Fatal("arrêt attendu")
		}
		if _, err := os.Stat(b.w.notePath()); !os.IsNotExist(err) {
			t.Errorf("un arrêt contrôlé ne doit pas laisser de note : %v", err)
		}
		b.restart()
	}
	allow()
	b.looks(10)
	b.wantFolder(b.w.Options.Errors)
	b.wantFolder(b.w.Options.Done, "page.jpg")
	if n := pages(t, filepath.Join(out, "page.pdf")); n != 1 {
		t.Errorf("PDF de %d pages, attendu 1", n)
	}
}

// deny retire un droit sur path jusqu'à l'appel de allow, au plus tard à la fin de l'essai.
func deny(t *testing.T, path, right string) (allow func()) {
	t.Helper()
	if out, err := exec.Command("icacls", path, "/deny", everyone+":"+right).CombinedOutput(); err != nil {
		t.Skipf("%v : %s", err, out)
	}
	allow = func() { exec.Command("icacls", path, "/remove:d", everyone).Run() }
	t.Cleanup(allow)
	return allow
}

// stay empêche de retirer ces fichiers du dossier surveillé.
func (b *bench) stay(names ...string) {
	b.Helper()
	deny(b.T, b.in, "(DE,DC)")
	for _, name := range names {
		deny(b.T, b.path(name), "(DE)")
	}
}

// Un document refusé, que ses droits retiennent dans le dossier, est essayé à nouveau
// entier quand l'une de ses pages est réparée : jamais avec cette seule page.
func TestDocumentRefusePuisRepare(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("NOTE.jpg")
	b.put("NOTE (2).jpg", "abîmé")
	b.photo("NOTE (3).jpg")
	b.stay("NOTE.jpg", "NOTE (2).jpg", "NOTE (3).jpg")
	b.looks(200)
	if n := len(b.calls); n != 1 {
		t.Errorf("%d essais du document refusé", n)
	}
	b.wantFolder(b.w.Options.Out)
	b.photo("NOTE (2).jpg")
	b.looks(4)
	b.wantFolder(b.w.Options.Out)
	b.looks(6)
	b.wantFolder(b.w.Options.Out, "NOTE.pdf")
	b.wantFolder(b.in, "NOTE.jpg", "NOTE (2).jpg", "NOTE (3).jpg")
	if text := b.out.String(); strings.Contains(text, "change encore") {
		t.Errorf("journal :\n%s", text)
	}
	if n := pages(t, filepath.Join(b.w.Options.Out, "NOTE.pdf")); n != 3 {
		t.Errorf("PDF de %d pages, attendu 3", n)
	}
}

// Une page ajoutée à un document refusé ne part pas seule non plus.
func TestDocumentRefusePuisComplete(t *testing.T) {
	b := newBench(t)
	b.real()
	b.put("NOTE.jpg", "abîmé")
	b.stay("NOTE.jpg")
	b.looks(10)
	b.photo("NOTE (2).jpg")
	b.looks(20)
	if n := len(b.calls); n != 2 {
		t.Errorf("%d essais, attendu un pour chaque état du document", n)
	}
	b.wantFolder(b.w.Options.Out)
	b.wantFolder(b.in, "NOTE.jpg", "NOTE (2).jpg")
}

// La page abîmée est retirée à la main, comme le journal le demande : les autres, bonnes,
// sont converties.
func TestDocumentRefusePageRetiree(t *testing.T) {
	for want, names := range map[string][]string{
		"NOTE.pdf":     {"NOTE.jpg", "NOTE (2).jpg", "NOTE (3).jpg"},
		"facture.pdf": {"facture.jpg", "facture.pdf"},
	} {
		b := newBench(t)
		b.real()
		for _, name := range names {
			b.photo(name)
		}
		b.put(names[1], "abîmé")
		allowDir := deny(t, b.in, "(DE,DC)")
		allowPage := deny(t, b.path(names[1]), "(DE)")
		for _, name := range slices.Delete(slices.Clone(names), 1, 2) {
			deny(t, b.path(name), "(DE)")
		}
		b.looks(10)
		b.wantFolder(b.w.Options.Out)
		allowDir()
		allowPage()
		if err := os.Remove(b.path(names[1])); err != nil {
			t.Fatal(err)
		}
		deny(t, b.in, "(DE,DC)")
		b.looks(4)
		b.wantFolder(b.w.Options.Out) // la page de remplacement peut encore arriver
		b.looks(6)
		b.wantFolder(b.w.Options.Out, want)
		if path := filepath.Join(b.w.Options.Out, want); exists(path) {
			if n := pages(t, path); n != len(names)-1 {
				t.Errorf("%s : %d pages, attendu %d", want, n, len(names)-1)
			}
		}
	}
}

// Les droits ne retiennent qu'une page : les autres restent avec elle.
func TestDocumentRefuseResteEntier(t *testing.T) {
	b := newBench(t)
	b.real()
	b.put("NOTE.jpg", "abîmé")
	b.photo("NOTE (2).jpg")
	b.photo("NOTE (3).jpg")
	held := b.path("NOTE (3).jpg")
	deny(t, b.in, "(DC)")
	deny(t, held, "(DE)")
	b.looks(20)
	if n := len(b.calls); n != 1 {
		t.Errorf("%d essais du document refusé", n)
	}
	b.wantFolder(b.in, "NOTE.jpg", "NOTE (2).jpg", "NOTE (3).jpg")
	b.wantFolder(b.w.Options.Errors)
	b.photo("NOTE.jpg")
	b.looks(10)
	if n := pages(t, filepath.Join(b.w.Options.Out, "NOTE.pdf")); n != 3 {
		t.Errorf("PDF de %d pages, attendu 3", n)
	}
}

// Le document qui fait tomber le programme deux fois, retenu par ses droits, est lui aussi
// repris entier quand une page change.
func TestDeuxChutesPuisRepare(t *testing.T) {
	b := newBench(t)
	b.real()
	if err := os.MkdirAll(b.w.Options.Errors, 0o755); err != nil {
		t.Fatal(err)
	}
	b.photo("NOTE.jpg")
	b.photo("NOTE (2).jpg")
	b.stay("NOTE.jpg", "NOTE (2).jpg")
	if err := writeNote(b.w.notePath(), "2\x00NOTE.jpg\x00NOTE (2).jpg"); err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.real()
	b.looks(10)
	b.wantFolder(b.w.Options.Out)
	b.put("NOTE (2).jpg", "abîmé")
	b.looks(10)
	b.wantFolder(b.w.Options.Out)
	b.photo("NOTE (2).jpg")
	b.looks(10)
	if n := pages(t, filepath.Join(b.w.Options.Out, "NOTE.pdf")); n != 2 {
		t.Errorf("PDF de %d pages, attendu 2", n)
	}
}

// pages compte les pages d'un PDF.
func pages(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n, err := api.PageCount(context.Background(), f, nil)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Ce sont les droits d'« Erreurs » qui manquent, pas ceux du fichier : il est rangé dès
// qu'ils sont rétablis, sans relancer la surveillance.
func TestErreursSansDroitPuisRetabli(t *testing.T) {
	b := newBench(t)
	b.real()
	errorsDir := b.w.Options.Errors
	if err := os.MkdirAll(errorsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	allow := deny(t, errorsDir, "(WD)")
	b.put("film.mp4", "x")
	b.put("a.jpg", "abîmé")
	b.looks(10)
	b.wantFolder(b.in, "a.jpg", "film.mp4")
	allow()
	b.looks(1)
	b.wantFolder(b.in)
	b.wantFolder(errorsDir, "a.jpg", "film.mp4")
}
