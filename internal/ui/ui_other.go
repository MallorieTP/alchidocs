//go:build !windows

package ui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"alchidocs/internal/cli"
	"alchidocs/internal/run"
)

// Un seul tampon pour toutes les lectures : un second perdrait des lignes.
var stdin = bufio.NewReader(os.Stdin)

// Windows remplace les fenêtres par le clavier et la sortie standard.
type Windows struct{}

// ShowForm montre les dossiers, sans permettre de les changer, et pose ses
// questions au clavier.
func (*Windows) ShowForm(form cli.Form, check func(cli.Form) (string, bool)) (chosen cli.Form, proceed bool, err error) {
	line, ok := check(form)
	fmt.Printf("Fichiers à convertir : %s\nPDF créés : %s\nOriginaux convertis : %s\nFichiers en erreur : %s\n%s\n",
		run.Visible(form.In), run.Visible(form.Out), run.Visible(form.Done), run.Visible(form.Errors), line)
	if form.Report != "" {
		fmt.Printf("Suivi : %s\n", run.Visible(form.Report))
	}
	for _, warning := range cli.RemoteWarnings(form) {
		fmt.Println(warning)
	}
	if !ok || !yes("Convertir ?") {
		return form, false, nil
	}
	form.Group = yes("Regrouper ?")
	return form, true, nil
}

// yes : Entrée ou o vaut oui ; toute autre réponse, ou une entrée fermée, vaut non.
func yes(question string) bool {
	fmt.Print(question + " [O/n] ")
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "o", "oui":
		return true
	}
	return false
}

func (*Windows) Progress(done, total int) { fmt.Println(progressText(done, total)) }

func (*Windows) CloseProgress() {}

func (*Windows) Show(message string, _ cli.Kind) { fmt.Println(message) }

// Streams rend la sortie standard et la sortie d'erreur.
func Streams() (stdout, stderr io.Writer) { return os.Stdout, os.Stderr }
