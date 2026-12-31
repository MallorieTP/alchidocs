package plainfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"alchidocs/internal/linktest"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	file, huge := filepath.Join(dir, "a.txt"), filepath.Join(dir, "gros")
	write(t, file, "12345")
	write(t, huge, "")
	if err := os.Truncate(huge, 64<<20); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for name, c := range map[string]struct {
		path string
		most int64
		want error
	}{
		"juste assez": {file, 5, nil},
		"un de trop":  {file, 4, ErrTooBig},
		"gros":        {huge, 512, ErrTooBig},
		"dossier":     {dir, 512, ErrSpecial},
		"absent":      {filepath.Join(dir, "absent"), 512, fs.ErrNotExist},
	} {
		data, err := Read(c.path, c.most)
		if !errors.Is(err, c.want) || err == nil && string(data) != "12345" {
			t.Errorf("%s : %q, %v", name, data, err)
		}
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Errorf("%d Mo pris : le gros fichier a été lu", n>>20)
	}
	// Un nom de plus pour le même fichier ne se distingue pas du premier.
	hard := filepath.Join(dir, "b.txt")
	if err := os.Link(file, hard); err != nil {
		t.Skip(err)
	}
	if data, err := Read(hard, 5); err != nil || string(data) != "12345" {
		t.Errorf("lien physique : %q, %v", data, err)
	}
}

func TestOpenFileCreation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	for range 2 { // créé, puis complété
		f, err := OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("x")
		f.Close()
	}
	if data, _ := os.ReadFile(path); string(data) != "xx" {
		t.Errorf("%q", data)
	}
}

// fakeInfo est la description d'un fichier de ce genre, sans qu'il existe.
type fakeInfo struct {
	fs.FileInfo
	mode fs.FileMode
}

func (i fakeInfo) Mode() fs.FileMode { return i.mode }
func (i fakeInfo) Sys() any          { return nil }

// Tout ce que le système ne décrit pas comme un fichier est refusé d'après cette seule
// description, lien compris.
func TestCheck(t *testing.T) {
	for mode, want := range map[fs.FileMode]error{
		0o644:                             nil,
		0o644 | fs.ModeSymlink:            ErrSpecial,
		0o644 | fs.ModeDir:                ErrSpecial,
		0o644 | fs.ModeNamedPipe:          ErrSpecial,
		0o644 | fs.ModeSocket:             ErrSpecial,
		0o644 | fs.ModeDevice:             ErrSpecial,
		fs.ModeDevice | fs.ModeCharDevice: ErrSpecial,
	} {
		if err := check("a.jpg", fakeInfo{mode: mode}); err != want {
			t.Errorf("%v : %v, attendu %v", mode, err, want)
		}
	}
}

// Ni un lien vers un fichier, ni un lien vers rien : la cible n'est ni lue ni créée.
func TestLien(t *testing.T) {
	dir := t.TempDir()
	target, absent := filepath.Join(dir, "cible"), filepath.Join(dir, "absent")
	write(t, target, "secret")
	for name, to := range map[string]string{"vers un fichier": target, "vers rien": absent} {
		link := filepath.Join(dir, name)
		linktest.Symlink(t, to, link)
		if _, err := Read(link, 512); !errors.Is(err, ErrSpecial) {
			t.Errorf("%s, lecture : %v", name, err)
		}
		if _, err := OpenFile(link, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644); !errors.Is(err, ErrSpecial) {
			t.Errorf("%s, écriture : %v", name, err)
		}
		if info, err := Lstat(link); !errors.Is(err, ErrSpecial) || IsFolder(link, info) || !IsLink(link) {
			t.Errorf("%s : %v", name, err)
		}
	}
	if _, err := os.Lstat(absent); err == nil {
		t.Error("la cible a été créée")
	}
}
