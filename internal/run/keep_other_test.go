//go:build !windows

package run

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Un lien mis à la place de la copie : ni les droits ni la date de sa cible ne changent.
func TestDroitsEtDateSansSuivreUnLien(t *testing.T) {
	dir := t.TempDir()
	plain, target, link := filepath.Join(dir, "copie"), filepath.Join(dir, "cible"), filepath.Join(dir, "lien")
	for _, path := range []string{plain, target} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	model, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	date := time.Date(2301, 2, 3, 4, 5, 6, 0, time.UTC) // au-delà de ce que UnixNano sait compter
	for _, path := range []string{plain, link} {
		keepDate(path, date)
		keepAttributes(path, model)
	}
	if after, err := os.Stat(target); err != nil || after.Mode() != before.Mode() || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("cible changée : %v, %v", after, err)
	}
	if after, err := os.Stat(plain); err != nil || after.Mode().Perm() != 0o750 || !after.ModTime().Equal(date) {
		t.Errorf("copie : %v, %v", after, err)
	}
}
