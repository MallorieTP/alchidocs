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
	if form.Excel || form.Word {
		label, note := "PDF → Excel (tableaux)", cli.ExcelNote
		if form.Word {
			label, note = "PDF → Word (modifiable)", cli.WordNote
		}
		fmt.Printf("%s\n%s\nEntrée : %s\nSortie : %s\n%s\n",
			label, note, run.Visible(form.In), run.Visible(form.Out), line)
		if !ok {
			return form, false, nil
		}
		fmt.Print("Convertir ? [O/n, w pour Word, e pour Excel, odt ou ods pour LibreOffice, pptx pour PowerPoint] ")
		switch answer() {
		case "pptx":
			form.Excel, form.Word, form.ODF, form.PPTX = false, false, false, true
		case "odt":
			form.Excel, form.Word, form.ODF = false, true, true
		case "ods":
			form.Excel, form.Word, form.ODF = true, false, true
		case "w", "word":
			form.Excel, form.Word = false, true
		case "e", "excel":
			form.Excel, form.Word = true, false
		case "", "o", "oui":
			return form, true, nil
		default:
			return form, false, nil
		}
		_, ok = check(form)
		return form, ok, nil
	}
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
	switch answer() {
	case "", "o", "oui":
		return true
	}
	return false
}

func answer() string {
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		return "n"
	}
	return strings.ToLower(strings.TrimSpace(line))
}

func (*Windows) Progress(done, total int) { fmt.Println(progressText(done, total)) }

func (*Windows) CloseProgress() {}

func (*Windows) Show(message string, _ cli.Kind) { fmt.Println(message) }

// Streams rend la sortie standard et la sortie d'erreur.
func Streams() (stdout, stderr io.Writer) { return os.Stdout, os.Stderr }
