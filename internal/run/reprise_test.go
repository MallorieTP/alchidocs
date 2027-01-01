package run

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Le partage disparaît après le rangement, juste avant le suivi.
func TestRepriseSuiviSousErreurs(t *testing.T) {
	errs := filepath.Join(t.TempDir(), "Erreurs")
	o := Options{
		Errors: errs, Report: filepath.Join(errs, "suivi", "pages.csv"),
		FilesOnly: true, BeforeMove: func(int) error { return nil },
	}
	res := Result{Skipped: []Skipped{{File: "Plan.jpg", Reason: "Rangement interrompu."}}}
	res.report(o, time.Now())
	if _, err := os.Stat(errs); !os.IsNotExist(err) || len(res.Warnings) != 1 {
		t.Error("Le suivi doit signaler l'absence du dossier sans le recréer.")
	}
	if err := os.Mkdir(errs, 0o755); err != nil {
		t.Fatal(err)
	}
	res.report(o, time.Now())
	if _, err := os.Stat(o.Report); err != nil {
		t.Fatal(err)
	}
}
