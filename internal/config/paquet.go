package config

import (
	"errors"
	"os"
	"path/filepath"
)

// Packaged indique si le processus a une identité de paquet Windows.
var Packaged = func() bool { return false }

func documentDir(exeDir string, packaged bool) (string, error) {
	if !packaged {
		return exeDir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", errors.New("Le dossier du profil est inconnu.")
	}
	return filepath.Join(home, "Alchidocs"), nil
}
