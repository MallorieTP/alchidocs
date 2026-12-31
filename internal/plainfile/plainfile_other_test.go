//go:build !windows

package plainfile

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"alchidocs/internal/linktest"
)

// Aucun de ces fichiers ne doit bloquer le programme ni être lu.
func TestFichiersSpeciaux(t *testing.T) {
	guard := time.AfterFunc(10*time.Second, func() { panic("ouverture bloquée") })
	defer guard.Stop()
	dir := t.TempDir()
	fifo, sock := filepath.Join(dir, "tube"), filepath.Join(dir, "prise")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, path := range []string{fifo, sock, "/dev/zero"} {
		if _, err := Read(path, 512); !errors.Is(err, ErrSpecial) {
			t.Errorf("%s, lecture : %v", path, err)
		}
		if _, err := OpenFile(path, os.O_WRONLY|os.O_APPEND, 0); !errors.Is(err, ErrSpecial) {
			t.Errorf("%s, écriture : %v", path, err)
		}
		if _, err := Lstat(path); !errors.Is(err, ErrSpecial) {
			t.Errorf("%s : %v", path, err)
		}
	}
}

// Un fichier qui grandit pendant la lecture : celui-ci s'annonce vide et ne l'est pas.
func TestReadPlusGrosQueDit(t *testing.T) {
	const path = "/proc/self/status"
	all, err := Read(path, 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip(err)
	}
	if err != nil || len(all) <= 10 {
		t.Fatalf("%q, %v", all, err)
	}
	if data, err := Read(path, 10); !errors.Is(err, ErrTooBig) {
		t.Errorf("%q, %v", data, err)
	}
	// Un gros fichier du même genre : la lecture s'arrête à la limite.
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if data, err := Read("/proc/kallsyms", 10); !errors.Is(err, ErrTooBig) {
		t.Skipf("%q, %v", data, err)
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Errorf("%d Mo pris : le gros fichier a été lu", n>>20)
	}
}

// À travers un dossier qui est un lien, le fichier reste ordinaire. Sous Windows, voir
// TestJonction.
func TestLienVersUnDossier(t *testing.T) {
	dir, folder := t.TempDir(), filepath.Join(t.TempDir(), "dossier")
	write(t, filepath.Join(dir, "a.txt"), "x")
	linktest.Symlink(t, dir, folder)
	if data, err := Read(filepath.Join(folder, "a.txt"), 512); err != nil || string(data) != "x" {
		t.Errorf("par un dossier : %q, %v", data, err)
	}
	if info, _ := Lstat(folder); !IsFolder(folder, info) {
		t.Error("lien vers un dossier non reconnu")
	}
}
