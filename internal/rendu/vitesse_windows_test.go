package rendu

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestVitesseRendu(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_OCR") != "1" {
		t.Skip("essais Windows désactivés")
	}
	helper(t)
	launch := command
	calls := 0
	command = func(ctx context.Context) (*exec.Cmd, error) { calls++; return launch(ctx) }
	boxes := make([]string, 12)
	for i := range boxes {
		boxes[i] = "/MediaBox [0 0 595 842]"
	}
	pdf := sample(boxes...)
	for _, format := range []string{"png", "jpeg"} {
		// Témoin à protocole identique : ouvrir pour compter puis rouvrir à chaque page.
		opts := Options{Format: format}
		if err := opts.defaults(); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for page := 0; page <= len(boxes); page++ {
			err := session(t.Context(), pdf, opts, page, func(b []byte, problem error) int {
				if problem != nil || len(b) == 0 {
					t.Fatal(page, problem)
				}
				return 0
			})
			if err != nil {
				t.Fatal(page, err)
			}
		}
		before := time.Since(start) / time.Duration(len(boxes))
		calls = 0
		start = time.Now()
		r, err := Render(t.Context(), pdf, Options{Format: format}, func(int, []byte) error { return nil })
		if err != nil || r.Rendered != len(boxes) || calls != 1 {
			t.Fatal(r, err, calls)
		}
		t.Logf("%s, %d pages à 150 ppp : par lancement séparé %v/page, document ouvert %v/page", format, r.Rendered, before, time.Since(start)/time.Duration(r.Rendered))
	}
}
