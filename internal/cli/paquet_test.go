package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/config"
)

func TestPaquetPremierLancement(t *testing.T) {
	home, exe, user := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	before := config.Packaged
	defer func() { config.Packaged = before }()
	config.Packaged = func() bool { return true }
	base := filepath.Join(home, "Alchidocs")
	in, out := t.TempDir(), filepath.Join(t.TempDir(), "Plans")
	photo, err := os.ReadFile(filepath.Join("..", "..", "testdata", "photo.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(in, "plan.jpg"), photo)
	if code, _, stderr := call(t, exe, "--in", in, "--out", out); code != 0 {
		t.Fatalf("Commande : %d, %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "plan.pdf")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("La commande a créé le dossier.")
	}
	d := &fakeDisplay{answer: closeForm}
	if code := Main(nil, exe, user, io.Discard, io.Discard, d); code != 0 || d.allowed || !strings.Contains(d.line, "Aucun fichier à convertir") || !isDir(base) || d.form.In != base {
		t.Fatalf("Premier lancement : %d, %+v", code, d)
	}
	put(t, filepath.Join(base, "devis.jpg"), photo)
	d.answer = convert(false, nil)
	if code := Main(nil, exe, user, io.Discard, io.Discard, d); code != 0 || !d.allowed {
		t.Fatalf("Conversion : %d, %+v", code, d)
	}
	for _, path := range []string{"PDF/devis.pdf", "Traités/devis.jpg", "Erreurs"} {
		if _, err := os.Stat(filepath.Join(base, path)); err != nil {
			t.Fatal(err)
		}
	}
	if entries, err := os.ReadDir(exe); err != nil || len(entries) != 0 {
		t.Fatal("Le dossier du programme doit rester vide.")
	}
}
