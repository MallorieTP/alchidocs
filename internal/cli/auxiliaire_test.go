package cli

import (
	"context"
	"os"
	"testing"
	"time"

	"alchidocs/internal/auxiliaire"
	"alchidocs/internal/ocr"
	"alchidocs/internal/rendu"
)

func TestMain(m *testing.M) {
	// Ce binaire ne pose pas le plafond mémoire du programme.
	if len(os.Args) == 2 && (os.Args[1] == rendu.Command || os.Args[1] == ocr.Command) {
		os.Exit(4)
	}
	os.Exit(m.Run())
}

func TestBinaireAuxiliaire(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, name := range []string{rendu.Command, ocr.Command} {
		cmd, err := auxiliaire.Command(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.Output()
		if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 4 || len(out) != 0 {
			t.Fatal(name, err, "sortie inattendue")
		}
	}
}
