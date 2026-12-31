//go:build !windows

package run

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Un PDF, ou un original copié sur un autre disque, reste lisible par les mêmes
// personnes que les autres fichiers : les fichiers temporaires sont privés.
func TestDroitsDesFichiers(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	path := filepath.Join(in, "a.jpg")
	put(t, "petit.jpg", path)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	execute(t, o)
	for path, want := range map[string]os.FileMode{
		filepath.Join(o.Out, "a.pdf"):  0o666 &^ umask,
		filepath.Join(o.Done, "a.jpg"): 0o640,
	} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s : %v, %v ; attendu %v", path, info, err, want)
		}
	}
}

// Un dossier d'où rien ne peut être retiré : l'original n'est pas copié pour rien.
func TestMoveIntoDossierProtege(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("l'administrateur passe outre les droits")
	}
	forceCopy(t)
	old := verify
	verify = func(string, []byte) error { t.Error("copie faite pour rien"); return nil }
	t.Cleanup(func() { verify = old })
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "film.mp4")
	write(t, path, []byte("film"))
	if err := os.Chmod(src, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(src, 0o755) })

	if err := moveInto(path, dst, nil); !errors.Is(err, os.ErrPermission) {
		t.Errorf("erreur %v", err)
	}
	wantNames(t, src, "film.mp4")
	wantNames(t, dst)
}
