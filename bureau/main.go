// Alchidocs Bureautique convertit les images et les documents Word en PDF.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"alchidocs/internal/cli"
	"alchidocs/internal/run"
	"alchidocs/internal/ui"
)

func main() { os.Exit(start(os.Args[1:])) }

// start rend le code de sortie.
func start(args []string) int {
	if len(args) == 1 && args[0] == aux {
		return serve()
	}
	cli.MemoryCapped = limitMemory()
	configureBureau()
	mode := cli.ModeOf(args)
	windows := &display{}
	var stdout, stderr io.Writer = os.Stdout, os.Stderr
	if mode == cli.CommandLine {
		stdout, stderr = ui.Streams()
		fmt.Fprintln(stderr, notice())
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

func configureBureau() {
	run.AdditionalFormat = recognized
	run.AdditionalPDF = convert
	run.BureauUnavailable = unavailable()
}
func unavailable() string {
	if runtime.GOOS != "windows" {
		return "Conversion bureautique indisponible hors Windows. Documents laissés sur place."
	}
	if !cli.MemoryCapped {
		return "Conversion bureautique refusée sans plafond mémoire du programme principal. Documents laissés sur place."
	}
	return ""
}
func notice() string {
	if run.BureauUnavailable != "" {
		return run.BureauUnavailable
	}
	return run.BureauLabel
}

type display struct{ ui.Windows }

func (d *display) ShowForm(f cli.Form, check func(cli.Form) (string, bool)) (cli.Form, bool, error) {
	return d.Windows.ShowForm(f, func(f cli.Form) (string, bool) {
		s, ok := check(f)
		if run.BureauUnavailable != "" {
			s = run.BureauUnavailable + " " + s
		}
		return s, ok
	})
}

func (d *display) Show(s string, k cli.Kind) { d.Windows.Show(notice()+"\n"+s, k) }
