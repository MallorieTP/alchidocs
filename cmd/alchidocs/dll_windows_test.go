package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// Une DLL posée dans le dossier courant, ou à côté du programme, n'est pas chargée ;
// celles de Windows le sont.
func TestDLLPosee(t *testing.T) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(system, "version.dll"))
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	current := t.TempDir()
	t.Chdir(current)
	for name, dir := range map[string]string{"alchidocs-essai-courant.dll": current, "alchidocs-essai-programme.dll": filepath.Dir(exe)} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(path) })
		if h, err := windows.LoadLibrary(name); err == nil {
			windows.FreeLibrary(h)
			t.Errorf("%s a été chargée", path)
		}
	}
	h, err := windows.LoadLibrary("version.dll")
	if err != nil {
		t.Fatalf("version.dll de Windows : %v", err)
	}
	windows.FreeLibrary(h)
}
