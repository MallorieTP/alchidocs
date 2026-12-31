package main

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestSettingsDir(t *testing.T) {
	name := "XDG_CONFIG_HOME"
	switch runtime.GOOS {
	case "windows":
		name = "LOCALAPPDATA"
	case "linux":
	default:
		t.Skip("dossier d'un autre système")
	}
	dir := t.TempDir()
	t.Setenv(name, dir)
	if got, want := settingsDir(), filepath.Join(dir, "Alchidocs"); got != want {
		t.Errorf("%q, attendu %q", got, want)
	}
	t.Setenv(name, "relatif")
	if got := settingsDir(); got != "" {
		t.Errorf("chemin relatif : %q", got)
	}
}
