package watch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/run"
)

// La première page est partie. Le contrôle préalable empêche de ranger la suite.
func repriseBloquee(t *testing.T) *bench {
	t.Helper()
	b := newBench(t)
	b.real()
	b.photo("Plan (2).jpg")
	if err := writeNote(b.w.notePath(), "1\x00Plan.jpg\x00Plan (2).jpg"); err != nil {
		t.Fatal(err)
	}
	b.w.Options.PreCheck = func() error { return os.ErrPermission }
	b.w.recovered = false
	b.looks(1)
	if b.w.recovered || !exists(b.w.notePath()) {
		t.Fatal("La note doit rester disponible pendant le blocage.")
	}
	return b
}

func TestRepriseNomRevenu(t *testing.T) {
	for _, mode := range []string{"regard suivant", "redémarrage"} {
		t.Run(mode, func(t *testing.T) {
			b := repriseBloquee(t)
			b.w.Options.PreCheck = nil
			b.photo("Plan.jpg")
			if mode == "redémarrage" {
				b.restart()
			}
			b.looks(10)
			b.wantFolder(b.w.Options.Out)
			b.wantFolder(b.in, "Plan.jpg", "Plan (2).jpg")
			b.wantFolder(b.w.Options.Errors, b.w.noteName())
			if !b.w.manualReview || !strings.Contains(b.out.String(), b.path("Plan.jpg")) {
				t.Error("La surveillance doit s'arrêter et signaler le nom revenu.")
			}
		})
	}
}

func deplacementIncertain(t *testing.T) *bench {
	t.Helper()
	b := newBench(t)
	b.photo("Plan.jpg")
	b.photo("Plan (2).jpg")
	b.engine = func(_ []string, o run.Options) (run.Result, error) {
		if err := os.MkdirAll(o.Done, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(b.path("Plan.jpg"), filepath.Join(o.Done, "Plan.jpg")); err != nil {
			t.Fatal(err)
		}
		return run.Result{ManualReview: true}, nil
	}
	b.looks(5)
	if !b.w.manualReview || !exists(b.w.notePath()) {
		t.Fatal("La vérification manuelle doit conserver la note.")
	}
	return b
}

func TestDepotAvantRepriseManuelle(t *testing.T) {
	b := deplacementIncertain(t)
	b.photo("Plan.jpg")
	b.restart()
	b.looks(8)
	b.wantFolder(b.w.Options.Out)
	b.wantFolder(b.in, "Plan.jpg", "Plan (2).jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName())
	if !b.w.manualReview {
		t.Error("La nouvelle page doit être signalée avant toute conversion.")
	}
}

// Sortir les pages du dossier surveillé suffit pour reprendre : la note disparaît,
// et les documents suivants sont convertis.
func TestRepriseApresVerificationManuelle(t *testing.T) {
	b := repriseBloquee(t)
	b.w.Options.PreCheck = nil
	b.photo("Plan.jpg")
	b.looks(3)
	if !b.w.manualReview || len(b.journalLines("sortez les pages")) != 1 {
		t.Fatal("La marche à suivre doit être donnée.")
	}
	for _, name := range []string{"Plan.jpg", "Plan (2).jpg"} {
		if err := os.Rename(b.path(name), filepath.Join(t.TempDir(), name)); err != nil {
			t.Fatal(err)
		}
	}
	b.restart()
	b.photo("Cours.jpg")
	b.looks(8)
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Out, "Cours.pdf")
	b.wantFolder(b.w.Options.Errors)
}

func TestRepriseApresArretPropre(t *testing.T) {
	for _, mode := range []string{"attente", "vérification manuelle"} {
		t.Run(mode, func(t *testing.T) {
			var b *bench
			if mode == "attente" {
				b = repriseBloquee(t)
			} else {
				b = deplacementIncertain(t)
			}
			_, _, cancel, stopped := b.running()
			cancel()
			if err := stopped(); (err != nil) != b.w.manualReview {
				t.Fatal(err)
			}
			errs := b.w.Options.Errors
			if err := os.Rename(errs, errs+" absent"); err != nil {
				t.Fatal(err)
			}
			b.w.Options.PreCheck = nil
			old := getpid
			t.Cleanup(func() { getpid = old })
			getpid = func() int { return old() + 1 }
			b.restart()
			b.looks(10)
			if !b.w.fallen || b.w.recovered || exists(errs) || len(b.journalLines("introuvable")) != 1 {
				t.Error("La reprise doit attendre le retour du dossier « Erreurs » et le dire.")
			}
			b.wantFolder(b.w.Options.Out)
			b.wantFolder(b.in, "Plan (2).jpg")
			if err := os.Rename(errs+" absent", errs); err != nil {
				t.Fatal(err)
			}
			b.looks(6)
			b.wantFolder(errs, "Plan (2).jpg")
			b.wantFolder(b.w.Options.Out)
		})
	}
}

func TestReprisePagesNumeroteesSansBase(t *testing.T) {
	b := newBench(t)
	b.photo("Classe_2.jpg")
	b.photo("Classe_3.jpg")
	if err := writeNote(b.w.notePath(), "1\x00Classe.jpg\x00Classe_2.jpg\x00Classe_3.jpg"); err != nil {
		t.Fatal(err)
	}
	b.w.Options.Skip = func(path string, _ os.FileInfo) bool {
		if path == b.path("Classe_3.jpg") {
			b.put("Classe_2.jpg", "page modifiée")
		}
		return false
	}
	b.w.recovered = false
	b.looks(1)
	b.wantFolder(b.in, "Classe_2.jpg", "Classe_3.jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName())
	b.wantFolder(b.w.Options.Out)
}

func TestNouveauDepotApresRangement(t *testing.T) {
	b := newBench(t)
	date := b.clock.now()
	deposit := func() {
		for _, name := range []string{"Atelier.jpg", "Atelier (2).jpg"} {
			b.photo(name)
			if err := os.Chtimes(b.path(name), date, date); err != nil {
				t.Fatal(err)
			}
		}
	}
	deposit()
	b.engine = func(files []string, _ run.Options) (run.Result, error) {
		var res run.Result
		var sources []string
		for _, name := range files {
			path := b.path(name)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			res.Unmoved = append(res.Unmoved, run.Unmoved{Path: path, Info: info})
			sources = append(sources, path)
		}
		res.Made = []run.Made{{Sources: sources, Pages: 2}}
		return res, nil
	}
	b.looks(6)
	b.real()
	if err := os.Chtimes(b.path("Atelier.jpg"), date, date.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.looks(5)
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Out, "Atelier.pdf")
	deposit()
	b.looks(40)
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Out, "Atelier.pdf", "Atelier (2).pdf")
}

func TestPartageCoupePendantLaReprise(t *testing.T) {
	b := repriseBloquee(t)
	errs := b.w.Options.Errors
	b.w.Options.PreCheck = func() error {
		b.w.Options.PreCheck = nil
		return os.Rename(errs, errs+" absent")
	}
	b.looks(8)
	if exists(errs) || b.w.recovered {
		t.Error("La reprise doit attendre le partage qui porte la note.")
	}
	b.wantFolder(b.in, "Plan (2).jpg")
	b.wantFolder(b.w.Options.Out)
}

func TestDeuxInterruptionsDuRangement(t *testing.T) {
	b := newBench(t)
	b.photo("Classe_2.jpg")
	b.photo("Classe_3.jpg")
	if err := writeNote(b.w.notePath(), "2\x00Classe.jpg\x00Classe_2.jpg\x00Classe_3.jpg"); err != nil {
		t.Fatal(err)
	}
	b.w.recovered = false
	b.w.Options.PreCheck = func() error { return os.ErrPermission }
	b.looks(1)
	// La reprise a rangé la deuxième page avant une nouvelle interruption.
	if err := os.Rename(b.path("Classe_2.jpg"), filepath.Join(b.w.Options.Errors, "Classe_2.jpg")); err != nil {
		t.Fatal(err)
	}
	b.looks(1)
	b.w.Options.PreCheck = nil
	b.photo("Classe_2.jpg")
	b.restart()
	b.looks(8)
	b.wantFolder(b.in, "Classe_2.jpg", "Classe_3.jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName(), "Classe_2.jpg")
	b.wantFolder(b.w.Options.Out)
	if !b.w.manualReview {
		t.Error("Le nom revenu doit être reconnu même si une autre page manque encore.")
	}
}

func TestDepotEntreLaChuteEtLePremierRegard(t *testing.T) {
	b := newBench(t)
	b.photo("Fiche.jpg")
	b.photo("Fiche (2).jpg")
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		o.End = func() { panic("arrêt avant le retrait de la note") }
		return run.Execute(ctx, o)
	}
	b.looks(4)
	b.clock.add(b.w.Every)
	b.w.cycle(context.Background())
	b.wantFolder(b.w.Options.Done, "Fiche.jpg", "Fiche (2).jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName())
	b.photo("Fiche.jpg")
	b.restart()
	b.looks(8)
	b.wantFolder(b.in, "Fiche.jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName())
	b.wantFolder(b.w.Options.Out, "Fiche.pdf")
	if !b.w.manualReview {
		t.Error("La page redéposée avant le premier regard doit rester en place.")
	}
}

func TestDepotPendantLeSuiviDeReprise(t *testing.T) {
	b := repriseBloquee(t)
	b.w.Options.PreCheck = nil
	b.w.Options.Report = filepath.Join(filepath.Dir(b.in), "suivi.csv")
	if err := os.WriteFile(b.w.Options.Report, []byte("occupé"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.w.Options.Noted = func(s run.Skipped) bool {
		b.photo("Plan (2).jpg")
		return false
	}
	b.looks(1)
	if !b.w.manualReview {
		t.Fatal("Un avertissement du suivi ne prouve pas que le rangement a échoué.")
	}
	b.wantFolder(b.in, "Plan (2).jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName(), "Plan (2).jpg")
}
