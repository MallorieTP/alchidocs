package plainfile

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestJonction(t *testing.T) {
	dir := t.TempDir()
	target, junction := filepath.Join(dir, "cible"), filepath.Join(dir, "jonction")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(target, "a.txt"), "x")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, target).CombinedOutput(); err != nil {
		t.Fatalf("%v : %s", err, out)
	}
	info, err := Lstat(junction)
	if !errors.Is(err, ErrSpecial) || !IsFolder(junction, info) || !IsLink(junction) {
		t.Errorf("jonction : %v", err)
	}
	if IsLink(target) || IsLink(filepath.Join(junction, "a.txt")) {
		t.Error("un vrai dossier, ou un fichier vu par la jonction, n'est pas un lien")
	}
	if data, err := Read(filepath.Join(junction, "a.txt"), 512); err != nil || string(data) != "x" {
		t.Errorf("à travers la jonction : %q, %v", data, err)
	}
}

// Une prise est un fichier spécial, sous Windows aussi.
func TestPrise(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prise")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	if _, err := Read(path, 512); !errors.Is(err, ErrSpecial) {
		t.Errorf("lecture : %v", err)
	}
}
