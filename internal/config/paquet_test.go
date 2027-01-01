package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPaquetDossiers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	before := Packaged
	defer func() { Packaged = before }()
	Packaged = func() bool { return true }
	exe := writeIni(t, "entree = Atelier\nsuivi = suivi.csv\n")
	user := writeIni(t, "sortie = Devis\n")
	base := filepath.Join(home, "Alchidocs")
	got := Default(exe)
	if got.In != base || got.Out != filepath.Join(base, "PDF") || got.Done != filepath.Join(base, "Traités") || got.Errors != filepath.Join(base, "Erreurs") {
		t.Fatalf("Dossiers proposés inattendus : %+v", got)
	}
	got, err := Load(exe, user)
	if err != nil || got.In != filepath.Join(base, "Atelier") || got.Out != filepath.Join(base, "Devis") || got.Report != filepath.Join(base, "suivi.csv") {
		t.Fatalf("Chemins relatifs incorrects : %+v, %v", got, err)
	}
	got.Done = filepath.Join(base, "Classés")
	got.Errors = t.TempDir()
	if changed, err := Save(exe, user, got); err != nil || !changed {
		t.Fatalf("Enregistrement : %v, %v", changed, err)
	}
	data, err := os.ReadFile(filepath.Join(user, fileName))
	if err != nil || !strings.Contains(string(data), "traites = Classés") {
		t.Fatalf("Chemin relatif attendu : %s, %v", data, err)
	}
	if again, err := Load(exe, user); err != nil || again != got {
		t.Fatalf("Relecture : %+v, %v", again, err)
	}
	if changed, err := Save(exe, user, got); err != nil || changed {
		t.Fatalf("Réécriture inattendue : %v, %v", changed, err)
	}
	t.Setenv("USERPROFILE", "relatif")
	t.Setenv("HOME", "relatif")
	if _, err := Load(exe, user); err == nil {
		t.Fatal("Un profil sans chemin complet doit être refusé.")
	}
	Packaged = func() bool { return false }
	if simple, err := Load(exe, user); err != nil || simple.In != filepath.Join(exe, "Atelier") || simple.Done != filepath.Join(exe, "Classés") {
		t.Fatalf("Fichier simple : %+v, %v", simple, err)
	}
}
