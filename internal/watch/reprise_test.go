package watch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/run"
)

func TestRepriseJournalSousErreurs(t *testing.T) {
	for _, inside := range []bool{false, true} {
		t.Run(fmt.Sprint(inside), func(t *testing.T) {
			b := repriseBloquee(t)
			if err := b.w.marker.pause(b.clock.now(), true); err != nil {
				t.Fatal(err)
			}
			errs := b.w.Options.Errors
			if inside {
				b.w.Options.Errors = b.path("Erreurs")
			}
			b.w.Options.Log = filepath.Join(b.w.Options.Errors, "journaux", "journal.log")
			if err := os.Rename(errs, errs+" absent"); err != nil {
				t.Fatal(err)
			}
			b.w.Options.PreCheck = nil
			b.restart()
			defer func() { b.w.release() }()
			b.looks(8)
			if exists(b.w.Options.Errors) || b.w.recovered || b.w.manualReview {
				t.Fatal("La surveillance doit attendre le retour du dossier sans le recréer.")
			}
			if err := os.Rename(errs+" absent", b.w.Options.Errors); err != nil {
				t.Fatal(err)
			}
			b.looks(8)
			b.wantFolder(b.w.Options.Out)
			if !exists(filepath.Join(b.w.Options.Errors, "Plan (2).jpg")) || !exists(b.w.Options.Log) {
				t.Error("La page et le journal doivent rejoindre le dossier revenu.")
			}
		})
	}
}

func TestRepriseSansNote(t *testing.T) {
	b := repriseBloquee(t)
	if err := b.w.marker.pause(b.clock.now(), true); err != nil {
		t.Fatal(err)
	}
	errs := b.w.Options.Errors
	if err := os.Rename(errs, errs+" absent"); err != nil {
		t.Fatal(err)
	}
	b.w.Options.PreCheck = nil
	b.restart()
	if err := os.Mkdir(errs, 0o755); err != nil {
		t.Fatal(err)
	}
	b.looks(8)
	b.wantFolder(b.w.Options.Out)
	b.wantFolder(b.in, "Plan (2).jpg")
	if !b.w.manualReview || len(b.journalLines("manuellement")) == 0 {
		t.Error("La marque de reprise sans note doit imposer une vérification manuelle.")
	}
}

func TestRepriseMarqueRecente(t *testing.T) {
	b := newBench(t)
	if err := b.w.marker.pause(b.clock.now(), true); err != nil {
		t.Fatal(err)
	}
	now := b.clock.now()
	if err := os.Chtimes(b.w.marker.path, now, now); err != nil {
		t.Fatal(err)
	}
	old := getpid
	defer func() { getpid = old }()
	getpid = func() int { return old() + 1 }
	if _, previous, err := claim(b.in, now); err != nil || previous != pendingRecovery {
		t.Error("La reprise doit être reconnue même si la date de la marque est récente.")
	}
}

func TestRepriseNoteIncomprehensible(t *testing.T) {
	var old strings.Builder
	old.WriteString("1")
	for i := 1; i <= 291; i++ {
		fmt.Fprintf(&old, "\x00%s (%03d).jpg", strings.Repeat("a", 214), i)
	}
	for kind, note := range map[string]string{
		"départ sans nom marqué":  "P\x00Plan (2).jpg",
		"premier octet nul":       "\x00\x00Plan (2).jpg",
		"départ sans marque":      "1/Plan.jpg\x00Plan (2).jpg",
		"séparateur après départ": "P/Plan (2).jpg/",
		"marque tronquée":         "P",
		"inconnue":                "X\x00Plan (2).jpg",
		"tronquée":                "P/Plan.jpg\x00Plan (2).jp",
		"séparateur final":        "1\x00Plan (2).jpg\x00",
		"séparateur double":       "1\x00Plan.jpg\x00\x00Plan (2).jpg",
		"trop grosse":             strings.Repeat("x", 1<<20+1),
		"ancienne limite":         old.String(),
	} {
		t.Run(kind, func(t *testing.T) {
			b := newBench(t)
			b.photo("Plan (2).jpg")
			path := b.w.notePath()
			if err := writeNote(path, note); err != nil {
				t.Fatal(err)
			}
			b.restart()
			b.looks(8)
			b.wantFolder(b.w.Options.Out)
			b.wantFolder(b.in, "Plan (2).jpg")
			if !b.w.manualReview || !exists(path) {
				t.Fatal("La surveillance doit conserver la note et demander une vérification manuelle.")
			}
			for _, hint := range []string{path, "sortez les pages", "supprimez la note", "relancez"} {
				if !strings.Contains(b.out.String(), hint) {
					t.Errorf("Le journal doit indiquer %q.", hint)
				}
			}
		})
	}
}

func TestReprisePublicationNote(t *testing.T) {
	b := newBench(t)
	path := b.w.notePath()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeNote(path, "1\x00Plan.jpg"); err == nil {
		t.Error("La publication de la note a supprimé le dossier qui occupait son nom.")
	}
	b.wantFolder(b.w.Options.Errors, b.w.noteName())
}

func TestRepriseDepotIdentiqueApresRefus(t *testing.T) {
	for _, when := range []string{"page seule", "groupe", "avant le bilan"} {
		t.Run(when, func(t *testing.T) {
			b := newBench(t)
			b.real()
			names := []string{"Atelier.jpg", "Atelier (2).jpg"}
			if when == "page seule" {
				names = names[:1]
			}
			date := b.clock.now()
			deposit := func() {
				for _, name := range names {
					b.put(name, "illisible")
					if err := os.Chtimes(b.path(name), date, date); err != nil {
						t.Fatal(err)
					}
				}
			}
			deposit()
			for _, name := range names {
				info, err := os.Stat(b.path(name))
				if err != nil {
					t.Fatal(err)
				}
				b.w.stuck[b.path(name)] = stampOf(info)
			}
			if err := os.Chtimes(b.path(names[0]), date, date.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			if when == "avant le bilan" {
				b.w.Options.Progress = func(done, total int) {
					if done == total {
						deposit()
						b.w.Options.Progress = nil
					}
				}
			}
			b.looks(5)
			b.wantFolder(b.w.Options.Errors, names...)
			if when != "avant le bilan" {
				b.wantFolder(b.in)
				deposit()
			}
			b.looks(8)
			b.wantFolder(b.in)
		})
	}
}

func TestRepriseRetraitNote(t *testing.T) {
	b := newBench(t)
	path := b.w.notePath()
	block := filepath.Join(path, "occupation")
	if err := os.MkdirAll(block, 0o755); err != nil {
		t.Fatal(err)
	}
	b.w.end()
	if !strings.Contains(b.out.String(), path) {
		t.Error("Le journal doit signaler la note restée en place.")
	}
	if err := os.Rename(path, filepath.Join(t.TempDir(), "occupation")); err != nil {
		t.Fatal(err)
	}
	if err := writeNote(path, "P/Fiche.jpg/Fiche (2).jpg"); err != nil {
		t.Fatal(err)
	}
	b.real()
	b.photo("Fiche.jpg")
	b.photo("Fiche (2).jpg")
	b.looks(1)
	if exists(path) {
		t.Error("Le regard suivant doit réessayer le retrait.")
	}
	b.looks(6)
	b.wantFolder(b.w.Options.Out, "Fiche.pdf")
}

func TestRepriseIdentiteDeLaNote(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("Plan (2).jpg")
	b.photo("Plan (3).jpg")
	if err := writeNote(b.w.notePath(), "1\x00Plan.jpg\x00Plan (2).jpg\x00Plan (3).jpg"); err != nil {
		t.Fatal(err)
	}
	b.w.Options.Skip = func(path string, _ os.FileInfo) bool {
		if path == b.path("Plan (2).jpg") {
			b.photo("Plan.jpg")
			p := b.path("Plan (3).jpg")
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(p, filepath.Join(t.TempDir(), "page.jpg")); err != nil {
				t.Fatal(err)
			}
			b.photo("Plan (3).jpg")
			if err := os.Chtimes(p, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}
		return false
	}
	b.w.recovered = false
	b.looks(8)
	b.wantFolder(b.in, "Plan.jpg", "Plan (2).jpg", "Plan (3).jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName())
	b.wantFolder(b.w.Options.Out)
	if !b.w.manualReview {
		t.Error("Le nouveau dépôt doit rester en place pour vérification.")
	}
}

func TestRepriseDepotApresBlocage(t *testing.T) {
	b := repriseBloquee(t)
	page := b.path("Plan (2).jpg")
	info, err := os.Stat(page)
	if err != nil {
		t.Fatal(err)
	}
	b.w.Options.PreCheck = nil
	b.w.recoverNote()
	b.wantFolder(b.in)
	b.photo("Plan (2).jpg")
	if err := os.Chtimes(page, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	b.looks(8)
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Out, "Plan.pdf")
}

func TestRepriseJournalRefus(t *testing.T) {
	b := repriseBloquee(t)
	errs := b.w.Options.Errors
	if err := os.Rename(errs, errs+" absent"); err != nil {
		t.Fatal(err)
	}
	b.w.Options.Log = filepath.Join(errs, "journaux", "journal.log")
	b.w.Options.Out = b.in
	if _, err := start(b.w.Config, b.clock.now); err == nil || exists(errs) {
		t.Error("Un refus de démarrage ne doit pas recréer le dossier disparu.")
	}
}

func TestRepriseApresSuppressionNoteAbimee(t *testing.T) {
	b := newBench(t)
	b.photo("Fiche.jpg")
	path := b.w.notePath()
	if err := writeNote(path, "1\x00Fiche.jpg\x00"); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if !b.w.manualReview {
		t.Fatal("La surveillance doit demander une vérification.")
	}
	_, _, _, stopped := b.running()
	if err := stopped(); err == nil {
		t.Fatal("La surveillance doit signaler son arrêt.")
	}
	if err := os.Rename(b.path("Fiche.jpg"), filepath.Join(t.TempDir(), "Fiche.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.photo("Cours.jpg")
	b.looks(8)
	b.wantFolder(b.w.Options.Out, "Cours.pdf")
}

func TestRepriseSansRangementEnAttente(t *testing.T) {
	b := newBench(t)
	b.photo("Cours.jpg")
	b.engine = func([]string, run.Options) (run.Result, error) {
		return run.Result{ManualReview: true}, nil
	}
	b.looks(5)
	_, _, _, stopped := b.running()
	if err := stopped(); err == nil {
		t.Fatal("La surveillance doit signaler son arrêt.")
	}
	b.restart()
	b.looks(8)
	b.wantFolder(b.w.Options.Out, "Cours.pdf")
}

func TestRepriseAnnonceeNoteVide(t *testing.T) {
	b := repriseBloquee(t)
	if err := b.w.marker.pause(b.clock.now(), true); err != nil {
		t.Fatal(err)
	}
	if err := writeNote(b.w.notePath(), ""); err != nil {
		t.Fatal(err)
	}
	b.w.Options.PreCheck = nil
	b.restart()
	b.looks(8)
	b.wantFolder(b.w.Options.Out)
	if !b.w.manualReview || !exists(b.w.notePath()) {
		t.Fatal("Une note vide ne permet pas de terminer une reprise annoncée.")
	}
}

func TestRepriseCoupureAuRetrait(t *testing.T) {
	b := newBench(t)
	b.real()
	errs := b.w.Options.Errors
	path := b.w.notePath()
	if err := writeNote(path, "P/Classe.jpg/Classe (2).jpg"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(errs, errs+" absent"); err != nil {
		t.Fatal(err)
	}
	b.w.end()
	if !strings.Contains(b.out.String(), path) {
		t.Error("La disparition du partage ne confirme pas le retrait de la note.")
	}
	if err := os.Rename(errs+" absent", errs); err != nil {
		t.Fatal(err)
	}
	b.photo("Classe.jpg")
	b.photo("Classe (2).jpg")
	b.looks(1)
	if exists(path) {
		t.Error("La note devait disparaître au retour du partage.")
	}
	b.looks(6)
	b.wantFolder(b.w.Options.Out, "Classe.pdf")
}

func TestRepriseJournalControlePrealable(t *testing.T) {
	b := repriseBloquee(t)
	errs := b.w.Options.Errors
	if err := os.Rename(errs, errs+" absent"); err != nil {
		t.Fatal(err)
	}
	b.w.Options.Log = filepath.Join(errs, "journaux", "journal.log")
	if _, err := start(b.w.Config, b.clock.now); err != os.ErrPermission || exists(errs) {
		t.Error("La surveillance doit respecter le refus du contrôle préalable même si le journal attend.")
	}
}

// Un dépôt qui remplace une page entre deux regards n'est ni rangé ni converti.
func TestRepriseDepotEntreDeuxRegards(t *testing.T) {
	b := repriseBloquee(t)
	p := b.path("Plan (2).jpg")
	if err := os.Rename(p, filepath.Join(t.TempDir(), "ancienne.jpg")); err != nil {
		t.Fatal(err)
	}
	b.photo("Plan (2).jpg")
	b.w.Options.PreCheck = nil
	b.looks(3)
	b.photo("Plan.jpg")
	b.looks(5)
	b.wantFolder(b.in, "Plan.jpg", "Plan (2).jpg")
	b.wantFolder(b.w.Options.Out)
	if !b.w.manualReview || len(b.journalLines("a changé pendant la reprise")) != 1 {
		t.Error("Le nouveau dépôt doit être signalé.")
	}
}

// Un partage peut refuser de changer les dates. Sans note en attente, la marque
// est alors retirée : elle paraîtrait celle d'une surveillance active.
func TestPauseSansDate(t *testing.T) {
	b := newBench(t)
	old := setTime
	t.Cleanup(func() { setTime = old })
	setTime = func(string, time.Time) error { return os.ErrPermission }
	if err := b.w.marker.pause(b.clock.now(), false); err != nil || exists(b.w.marker.path) {
		t.Fatal("La marque doit être retirée.", err)
	}
	b.restart()
	if b.w.expectNote || b.w.fallen {
		t.Error("Aucune reprise n'est due.")
	}
}

// « Erreurs » inaccessible, puis un arrêt propre : sans note ni chute, aucune
// reprise n'est due.
func TestErreursInaccessibleSansReprise(t *testing.T) {
	for _, fallen := range []bool{false, true} {
		b := newBench(t)
		b.w.recovered, b.w.fallen = false, fallen
		share := filepath.Join(t.TempDir(), "partage") // un fichier tient la place du dossier parent
		if err := os.WriteFile(share, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		b.w.Options.Errors = filepath.Join(share, "Erreurs")
		b.looks(1)
		if b.w.recovered {
			t.Fatal("« Erreurs » doit être inaccessible.")
		}
		_, _, cancel, stopped := b.running()
		cancel()
		if err := stopped(); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(share); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(b.w.Options.Errors, 0o755); err != nil {
			t.Fatal(err)
		}
		old := getpid
		getpid = func() int { return old() + 1 }
		b.restart()
		getpid = old
		b.photo("Cours.jpg")
		b.looks(5)
		b.wantFolder(b.w.Options.Out, "Cours.pdf")
		if b.w.fallen != fallen || b.w.manualReview {
			t.Errorf("chute %v : %+v", fallen, b.w.fallen)
		}
	}
}
