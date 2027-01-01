package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"alchidocs/internal/run"
)

func TestRepriseRangement(t *testing.T) {
	for _, name := range []string{"Plan.jpg", "Plan (2).jpg"} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.photo(name)
			if err := writeNote(b.w.notePath(), "1\x00Plan.jpg\x00Plan (2).jpg"); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(b.path(name))
			if err != nil {
				t.Fatal(err)
			}
			b.restart()
			b.looks(8)
			f.Close()
			if !exists(b.w.notePath()) {
				t.Error("La note a disparu avant le rangement de la page.")
			}
			b.restart()
			b.looks(8)
			b.wantFolder(b.w.Options.Out)
			b.wantFolder(b.w.Options.Errors, name)
		})
	}
}

func TestRepriseRangementPageModifiee(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("Plan.jpg")
	b.photo("Plan (2).jpg")
	b.stay("Plan.jpg", "Plan (2).jpg")
	b.looks(10)
	b.wantFolder(b.w.Options.Out, "Plan.pdf")
	b.photo("Plan (2).jpg")
	if err := os.Chtimes(b.path("Plan (2).jpg"), b.clock.now(), b.clock.now()); err != nil {
		t.Fatal(err)
	}
	b.looks(10)
	b.wantFolder(b.w.Options.Out, "Plan.pdf", "Plan (2).pdf")
	if pages(t, filepath.Join(b.w.Options.Out, "Plan (2).pdf")) != 2 {
		t.Fatal("La page modifiée est repartie seule.")
	}
}

func TestRepriseRangementSansNote(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("Plan.jpg")
	b.photo("Plan (2).jpg")
	if err := os.MkdirAll(filepath.Join(b.w.notePath(), "occupe"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.looks(8)
	b.wantFolder(b.w.Options.Out)
	b.wantFolder(b.in, "Plan.jpg", "Plan (2).jpg")
}

func TestRepriseRangementVerificationManuelle(t *testing.T) {
	for _, first := range []string{"Plan.jpg", "Plan (2).jpg"} {
		t.Run(first, func(t *testing.T) {
			b := newBench(t)
			b.photo("Plan.jpg")
			b.photo("Plan (2).jpg")
			b.w.execute = func(_ context.Context, o run.Options) (run.Result, error) {
				var doc []run.Entry
				for _, name := range []string{"Plan.jpg", "Plan (2).jpg"} {
					info, err := os.Stat(b.path(name))
					if err != nil {
						t.Fatal(err)
					}
					doc = append(doc, run.Entry{Path: b.path(name), Info: info})
				}
				if !o.Ready(doc, nil) {
					t.Fatal("Le groupe devait être prêt.")
				}
				o.Begin(doc)
				if err := os.MkdirAll(o.Done, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(b.path(first), filepath.Join(o.Done, first)); err != nil {
					t.Fatal(err)
				}
				o.End()
				return run.Result{ManualReview: true}, nil
			}
			b.looks(8)
			if !b.w.manualReview || !exists(b.w.notePath()) {
				t.Fatal("L'arrêt doit conserver la note du groupe.")
			}
			b.restart()
			b.looks(8)
			b.wantFolder(b.w.Options.Out)
			b.wantFolder(b.in)
			b.wantFolder(b.w.Options.Done, first)
			other := "Plan.jpg"
			if first == other {
				other = "Plan (2).jpg"
			}
			b.wantFolder(b.w.Options.Errors, other)
		})
	}
}

func TestRangementEnvoiAbandonne(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("Plan.jpg")
	b.photo("Plan (2).jpg")
	b.stay("Plan.jpg")
	b.looks(10)
	b.wantFolder(b.w.Options.Out, "Plan.pdf")
	for range 2 {
		b.put("Plan (3).jpg.part", "début")
		b.looks(1)
		if err := os.Remove(b.path("Plan (3).jpg.part")); err != nil {
			t.Fatal(err)
		}
		b.looks(10)
	}
	b.wantFolder(b.w.Options.Out, "Plan.pdf")
	b.wantFolder(b.in, "Plan.jpg", "Plan (2).jpg")
}

func TestRepriseSansPremierePage(t *testing.T) {
	b := newBench(t)
	b.photo("Classe_2.jpg")
	b.photo("Classe_3.jpg")
	if err := writeNote(b.w.notePath(), "1\x00Classe.jpg\x00Classe_2.jpg\x00Classe_3.jpg"); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(b.path("Classe_3.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.looks(2)
	f.Close()
	b.wantFolder(b.in, "Classe_2.jpg", "Classe_3.jpg")
	b.wantFolder(b.w.Options.Errors, b.w.noteName())
	b.looks(6)
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Errors, "Classe_2.jpg", "Classe_3.jpg")
	b.wantFolder(b.w.Options.Out)
}
