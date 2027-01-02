package word

import (
	"os"
	"testing"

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
