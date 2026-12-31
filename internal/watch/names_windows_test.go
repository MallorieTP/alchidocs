package watch

import (
	"os"
	"testing"
)

// Un nom à point final, que Windows prend pour un autre : une seule ligne au journal,
// que le vrai fichier existe ou non.
func TestNomAPointFinal(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("NOTE 77.jpg")
	path := `\\?\` + b.path("NOTE 77.jpg.")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
	b.looks(12)
	if got := b.journalLines("NOTE 77.jpg."); len(got) != 1 {
		t.Errorf("journal %q", got)
	}
	b.wantFolder(b.w.Options.Out, "NOTE 77.pdf")
	b.wantFolder(b.in, "NOTE 77.jpg.")
}
