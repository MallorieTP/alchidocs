package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"alchidocs/internal/config"
	"alchidocs/internal/run"
)

// Form est ce que montre la fenêtre de lancement.
type Form struct {
	Excel, Word, ODF  bool
	PPTX              bool
	Image             string
	Bureau            bool
	OCR               bool
	In                string // dossier à convertir ; si Dropped, ce qui a été déposé
	Out, Done, Errors string // chemins complets
	Report            string // fichier de suivi, vide s'il n'y en a pas ; ne se change pas
	Dropped           bool   // fichiers déposés sur le programme : In ne se change pas
	Group             bool
}

// Display montre le mode double-clic à la personne : dans des fenêtres, sans
// console.
type Display interface {
	// ShowForm montre les dossiers et permet de les changer. check est appelée à
	// l'ouverture et à chaque changement de dossier : elle rend la ligne à
	// afficher et dit si « Convertir » est permis. proceed est faux si la personne
	// renonce ; err dit que la fenêtre n'a pas pu être affichée.
	ShowForm(initial Form, check func(Form) (line string, ok bool)) (chosen Form, proceed bool, err error)
	// Progress montre l'avancement ; le premier appel ouvre la fenêtre.
	Progress(done, total int)
	// CloseProgress ferme cette fenêtre ; sans effet si elle n'est pas ouverte.
	CloseProgress()
	// Show affiche un message et attend que la personne le ferme.
	Show(message string, kind Kind)
}

// Kind est la nature d'un message affiché.
type Kind int

const (
	Info Kind = iota
	Warning
	Error
)

// maxLines est le nombre de lignes de la fenêtre finale : une fenêtre plus haute que
// l'écran cacherait son bouton. Quand le bilan est raccourci, maxWarnings laisse
// de la place aux fichiers laissés de côté.
const (
	maxLines    = 25
	maxWarnings = 8
)

// doubleClick convertit les chemins donnés (glisser-déposer), sinon le dossier
// des réglages. Les dossiers choisis sont retenus dans userDir. Sans d, tout s'écrit sur stdout, sans rien demander.
func doubleClick(paths []string, exeDir, userDir string, stdout io.Writer, d Display, system string) (code int) {
	show := func(kind Kind, message string) {
		message = run.Visible(message)
		if d == nil {
			fmt.Fprintln(stdout, message)
			return
		}
		d.Show(message, kind)
	}
	// Le programme ne supprime jamais un original : il ne fait que le déplacer.
	defer func() {
		if r := recover(); r != nil {
			if d != nil {
				d.CloseProgress()
			}
			show(Error, fmt.Sprintf("Erreur inattendue : %v. Aucun fichier n'a été supprimé. Des originaux ont pu être rangés dans « Traités » ou « Erreurs ».", r))
			code = 2
		}
	}()

	cfg, err := config.LoadForPreview(exeDir, userDir, len(paths) == 0)
	if err != nil {
		show(Error, err.Error())
		return 2
	}
	pdf := pdfDrop(paths)
	var excel bool
	var detection <-chan struct{}
	if pdf {
		excel, detection = run.PreferExcel(paths[0])
	}
	if d == nil && pdf {
		return convertDrop(run.PDFOptions{In: paths, Out: cfg.Out, Word: !excel, Dropped: true, Detection: detection}, stdout, nil)
	}
	withoutOCR := cfg.OCR && system != "windows"
	if withoutOCR {
		cfg.OCR = false
	}
	var opts run.Options
	unsaved := false
	ocrChanged := false
	if d == nil {
		opts = runOptions(cfg, paths)
		convertibles, autres, err := run.Preview(opts)
		switch {
		case err != nil:
			show(Error, err.Error())
			return 2
		case convertibles+autres == 0:
			show(Info, "Aucun fichier à convertir.")
			return 0
		}
		fmt.Fprintln(stdout, "Conversion en cours…")
	} else {
		apply := func(f Form) config.Config {
			c := cfg
			c.Out = f.Out
			c.OCR = f.OCR
			c.Done, c.Errors = f.Done, f.Errors
			if !f.Dropped {
				c.In = f.In
			}
			return c
		}
		initial := Form{Excel: excel, Word: pdf && !excel, In: cfg.In, Out: cfg.Out, Done: cfg.Done, Errors: cfg.Errors, Report: cfg.Report, Group: true, OCR: cfg.OCR}
		if len(paths) > 0 {
			initial.In, initial.Dropped = dropped(paths), true
		}
		chosen, proceed, err := d.ShowForm(initial, func(f Form) (string, bool) {
			if f.PDFExport() {
				return previewPDF(pdfOptions(f, paths, pdf))
			}
			candidate := runOptions(apply(f), paths)
			chooseBureau(&candidate, f.Bureau)
			return preview(candidate)
		})
		switch {
		case err != nil:
			show(Error, "La fenêtre n'a pas pu être affichée : rien n'a été fait.")
			return 2
		case !proceed:
			return 0
		}
		if chosen.PDFExport() {
			o := pdfOptions(chosen, paths, pdf)
			o.Detection = detection
			return convertDrop(o, stdout, d)
		}
		ocrChanged = chosen.OCR != cfg.OCR
		cfg = apply(chosen)
		saved := cfg
		if withoutOCR {
			saved.OCR = true
		}
		if chosen.Dropped { // ce qui a été déposé n'est jamais retenu
			saved.In = ""
		}
		_, err = config.Save(exeDir, userDir, saved)
		unsaved = err != nil
		opts = runOptions(cfg, paths)
		chooseBureau(&opts, chosen.Bureau)
		opts.Group = chosen.Group
		opts.Progress = d.Progress
	}

	res, err := run.Execute(context.Background(), opts)
	if d != nil {
		d.CloseProgress()
	}
	if err != nil {
		show(Error, err.Error())
		return 2
	}
	out, err := filepath.Abs(cfg.Out)
	if err != nil {
		out = cfg.Out
	}
	kind := Info
	if withoutOCR {
		res.Warnings = append([]string{"Ce système ne propose pas la reconnaissance de texte. Conversion sans OCR. Pour désactiver l’option, indiquez ocr = non dans alchidocs.ini."}, res.Warnings...)
	}
	code = res.ExitCode()
	if unsaved && run.BureauInstalled() {
		code = 1
	}
	if code != 0 {
		kind = Warning
	}
	if d == nil {
		fmt.Fprint(stdout, run.Bilan(res, out))
	} else {
		text := summary(res, out, cfg.Errors)
		if unsaved {
			if ocrChanged {
				text = "Attention : les réglages choisis, dont la reconnaissance de texte, n’ont pas pu être enregistrés.\n" + text
			} else {
				text = "Attention : les dossiers choisis n'ont pas pu être enregistrés.\n" + text
			}
		}
		d.Show(text, kind)
	}
	return code
}

// runOptions rend ce qu'il faut convertir : les chemins donnés, sinon le dossier des
// réglages.
func runOptions(cfg config.Config, paths []string) run.Options {
	if len(paths) == 0 {
		paths = []string{cfg.In}
	}
	return run.Options{
		In:          paths,
		Out:         cfg.Out,
		Done:        cfg.Done,
		Errors:      cfg.Errors,
		Report:      cfg.Report,
		OCR:         cfg.OCR,
		Quality:     cfg.Quality,
		ImagesOnly:  true,
		LimitInputs: true,
	}
}

// dropped nomme ce qui a été déposé sur le programme : un dossier seul par son
// chemin, le reste par son nombre.
func dropped(paths []string) string {
	noun := "fichier"
	for _, p := range paths {
		if !isDir(p) {
			continue
		}
		if len(paths) == 1 {
			return p
		}
		noun = "élément"
	}
	if len(paths) == 1 {
		return "1 " + noun + " déposé"
	}
	return fmt.Sprintf("%d %ss déposés", len(paths), noun)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func pluralRefus(n int) string {
	if n > 1 {
		return "refusés"
	}
	return "refusé"
}

// preview rend la ligne de la fenêtre de lancement et dit si la conversion est
// possible.
func preview(o run.Options) (line string, ok bool) {
	convertibles, autres, surPlace, err := run.PreviewDetails(o)
	if err != nil {
		return run.Visible(err.Error()), false
	}
	if run.BureauInstalled() {
		line = fmt.Sprintf("%d à convertir · %d %s · %d sur place.", convertibles, autres, pluralRefus(autres), surPlace)
		if autres > 0 {
			if o.Errors != "" {
				line += fmt.Sprintf(" Refus vers « %s ».", run.FolderName(o.Errors))
			} else {
				line += " Les refus restent sur place."
			}
		}
		return run.Visible(line), convertibles+autres > 0
	}
	dir := ""
	if len(o.In) == 1 && isDir(o.In[0]) {
		dir = o.In[0]
	}
	return run.Visible(countLine(dir, o.Errors, convertibles, autres) + " Les PDF reçus restent en place."), convertibles+autres > 0
}

// Conserver les noms et les chiffres même si le suivi n'a pas pu être écrit.
func textIssue(note string) bool {
	return strings.Contains(note, " mot ") || strings.Contains(note, " mots ") || strings.Contains(note, "texte du PDF") || strings.Contains(note, "texte en trop")
}

func officeDetails(res run.Result) []string {
	var details []string
	for _, priority := range []bool{true, false} {
		for _, m := range res.Made {
			for j, note := range m.Office {
				if !strings.HasPrefix(note, run.ReviewPrefix) || textIssue(note) != priority {
					continue
				}
				name := m.PDF
				if j < len(m.Sources) {
					name = m.Sources[j]
				}
				detail := strings.Replace(note, run.WordNotice, "", 1)
				details = append(details, filepath.Base(name)+" — "+strings.Join(strings.Fields(detail), " "))
				if len(details) == maxWarnings {
					return details
				}
			}
		}
	}
	return details
}

// summary rend le bilan de la fenêtre finale : le bilan entier s'il tient en
// maxLines lignes ; sinon le nombre de PDF, les premiers avertissements, autant de
// fichiers laissés de côté que possible, puis le fichier de suivi.
func summary(res run.Result, outDir, errorsDir string) string {
	full := strings.TrimSuffix(run.Bilan(res, outDir), "\n")
	if strings.Count(full, "\n") < maxLines {
		return full
	}

	var lines []string
	switch n := len(res.Made); {
	case n == 1:
		lines = append(lines, fmt.Sprintf("1 PDF créé dans « %s ».", run.FolderName(outDir)))
	case n > 1:
		lines = append(lines, fmt.Sprintf("%d PDF créés dans « %s ».", n, run.FolderName(outDir)))
	}
	for _, m := range res.Made {
		if len(m.Office) > 0 {
			lines = append(lines, run.WordNotice)
			break
		}
	}
	if n := res.OfficeChecks(); n > 0 {
		label := "documents bureautiques"
		if n == 1 {
			label = "document bureautique"
		}
		lines = append(lines, fmt.Sprintf("%d %s à vérifier.", n, label))
	}
	if run.BureauInstalled() || res.OfficeChecks() > 0 {
		for _, s := range res.Skipped {
			if strings.Contains(s.Reason, "ancien format") || strings.Contains(s.Reason, "Excel et PowerPoint") {
				lines = append(lines, "Format refusé ("+filepath.Ext(s.File)+"). Exportez le document depuis son application.")
				break
			}
		}
	}
	var total run.Reading
	for _, m := range res.Made {
		if m.OCR != nil {
			total.Add(m.OCR)
		}
	}
	if total.Notice != "" {
		lines = append(lines, total.String())
	}
	details := officeDetails(res)
	lines = append(lines, details...)
	if n := res.OfficeChecks() - len(details); n > 0 {
		lines = append(lines, fmt.Sprintf("… %d autres documents à vérifier.", n))
	}
	limit := maxWarnings - len(details)
	for _, w := range res.Warnings[:min(len(res.Warnings), limit)] {
		lines = append(lines, "Attention : "+w)
	}
	switch rest := len(res.Warnings) - limit; {
	case rest == 1:
		lines = append(lines, "… et 1 autre avertissement.")
	case rest > 1:
		lines = append(lines, fmt.Sprintf("… et %d autres avertissements.", rest))
	}
	switch n := len(res.Skipped); {
	case n == 1:
		lines = append(lines, "1 fichier laissé de côté :")
	case n > 1:
		lines = append(lines, fmt.Sprintf("%d fichiers laissés de côté :", n))
	}

	shown, room := len(res.Skipped), maxLines-len(lines)
	if res.ReportWritten != "" {
		room--
	}
	if shown > room {
		shown = room - 1 // une ligne pour dire combien manquent : 2 au moins
	}
	// En mode bureau seulement, montrer les refus de texte en premier.
	priority := run.BureauInstalled() || res.OfficeChecks() > 0
	left := shown
	for _, first := range []bool{true, false} {
		for _, s := range res.Skipped {
			if left == 0 {
				break
			}
			if (priority && textIssue(s.Reason)) == first {
				lines = append(lines, fmt.Sprintf("  %s   (%s)", filepath.Base(s.File), s.Reason))
				left--
			}
		}
	}
	if rest := len(res.Skipped) - shown; rest > 0 {
		text := fmt.Sprintf("… et %d autres fichiers laissés de côté.", rest)
		// Ceux qui n'ont pas pu être rangés sont restés à leur place.
		if errorsDir == "" {
			text += " Regardez le dossier de départ."
		} else {
			text += fmt.Sprintf(" Regardez le dossier « %s » et le dossier de départ.", run.FolderName(errorsDir))
		}
		lines = append(lines, text)
	}
	if res.ReportWritten != "" {
		lines = append(lines, fmt.Sprintf("Suivi ajouté dans « %s ».", filepath.Base(res.ReportWritten)))
	}
	for i := range lines {
		lines[i] = run.Visible(lines[i])
	}
	return strings.Join(lines, "\n")
}

// countLine dit ce qui va être fait. dir est le dossier d'entrée, vide pour des
// fichiers déposés.
func countLine(dir, errorsDir string, convertibles, autres int) string {
	var text string
	switch {
	case convertibles == 1:
		text = "1 fichier à convertir."
	case convertibles > 1:
		text = fmt.Sprintf("%d fichiers à convertir.", convertibles)
	case autres == 0 && dir != "":
		text = fmt.Sprintf("Aucun fichier à convertir dans « %s ».", run.FolderName(dir))
	default:
		text = "Aucun fichier à convertir."
	}
	switch {
	case autres == 1:
		text += fmt.Sprintf(" 1 autre fichier ira dans « %s ».", run.FolderName(errorsDir))
	case autres > 1:
		text += fmt.Sprintf(" %d autres fichiers iront dans « %s ».", autres, run.FolderName(errorsDir))
	}
	return text
}

func chooseBureau(o *run.Options, enabled bool) {
	if enabled && run.BureauReady() {
		o.ImagesOnly = false
		o.RefusePDF = true
	}
}
