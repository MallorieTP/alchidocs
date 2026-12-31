// Commande alchidocs : transforme des images en PDF.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"alchidocs/internal/cli"
	"alchidocs/internal/ui"
)

func main() { os.Exit(start(os.Args[1:])) }

// start rend le code de sortie.
func start(args []string) int {
	cli.MemoryCapped = limitMemory()
	mode := cli.ModeOf(args)
	windows := &ui.Windows{}
	var stdout, stderr io.Writer = os.Stdout, os.Stderr
	if mode == cli.CommandLine {
		stdout, stderr = ui.Streams()
	}

	exe, err := os.Executable()
	if err != nil {
		const message = "Impossible de trouver le dossier d’Alchidocs."
		if mode == cli.DoubleClick {
			windows.Show(message, cli.Error)
		} else {
			fmt.Fprintln(stderr, message)
		}
		return 2
	}
	return cli.Main(args, filepath.Dir(exe), settingsDir(), stdout, stderr, windows)
}

// settingsDir rend le dossier des réglages de la personne, vide s'il est inconnu. Sous
// Windows, celui de ce PC (LOCALAPPDATA) : l'autre peut être redirigé vers un partage.
func settingsDir() string {
	parent := os.UserConfigDir
	if runtime.GOOS == "windows" {
		parent = os.UserCacheDir
	}
	dir, err := parent()
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, "Alchidocs")
}
