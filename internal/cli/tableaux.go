package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"alchidocs/internal/conversion"
	"alchidocs/internal/plainfile"
	"alchidocs/internal/run"
	"alchidocs/internal/tableau"
	"alchidocs/internal/watch"
)

const ExcelNote = "Vrai texte et quadrillage nécessaires. Pas de scans. Vérifiez les chiffres et les colonnes avant usage."

const WordNote = conversion.WordObjective + " Scans en image, texte non lu. Vérifiez le bilan et la mise en page."

const wordHelp = `
PDF vers Word modifiable :
  alchidocs --word --in <PDF ou dossier> --out <dossier> [--pages 2-4,7] [--json]
  --pages exige un seul PDF. Par défaut, toutes les pages sont lues.
  --odt à la place de --word pour LibreOffice.
  Un .docx ou .odt par PDF avec au moins une page reprise, sans déplacer les originaux.
  ` + WordNote + "\n  " + conversion.WordFormat + "\n"

const excelHelp = `
Tableaux PDF vers Excel :
  alchidocs --excel --in <PDF ou dossier> --out <dossier> [--pages 2-4,7] [--json]
  --pages exige un seul PDF. Par défaut, toutes les pages sont lues.
  --ods à la place de --excel pour LibreOffice.
  Un .xlsx ou .ods par PDF avec tableaux repris, sans déplacer les originaux.
  ` + ExcelNote + "\n  " + conversion.ExcelSheets + "\n"

const slideImageHelp = `
PDF vers PowerPoint modifiable ou images :
  alchidocs --pptx --in <PDF ou dossier> --out <dossier> [--pages 2-4,7] [--json]
  Une diapositive par page. Scans conservés en images, texte non lu.
  alchidocs --png --in <PDF ou dossier> --out <dossier> [--dpi 150] [--pages 2-4,7] [--json]
  --png ou --jpeg sous Windows, de 72 à 600 ppp (150 par défaut).
  Une image par page, dans un sous-dossier si plusieurs pages sont demandées.
  --pages exige un seul PDF. Les originaux restent en place.
`

func (f Form) PDFExport() bool { return f.Excel || f.Word || f.PPTX || f.Image != "" }

var exportPDF = run.ExportPDF

func parsePages(value string) ([]int, error) {
	if value == "" {
		return nil, nil
	}
	invalid := errors.New("Sélection --pages invalide. Exemple : 2-4,7 (à partir de 1).")
	var pages []int
	for part := range strings.SplitSeq(value, ",") {
		a, b, span := strings.Cut(part, "-")
		if !span {
			b = a
		}
		first, e1 := strconv.ParseUint(a, 10, 31)
		last, e2 := strconv.ParseUint(b, 10, 31)
		if e1 != nil || e2 != nil || first == 0 || last < first {
			return nil, invalid
		}
		// Borner l’expansion avant d’allouer, même pour une plage très courte à écrire.
		if last-first+1 > 1_000_000-uint64(len(pages)) {
			return nil, errors.New("--pages dépasse un million de numéros.")
		}
		for n := first; n <= last; n++ {
			pages = append(pages, int(n))
		}
	}
	slices.Sort(pages)
	return slices.Compact(pages), nil
}

func pdfCommand(o options, stdout, stderr io.Writer) int {
	pages, err := parsePages(o.pages)
	if err != nil {
		return fail(stderr, err)
	}
	ctx, stop := watch.NotifyStop(context.Background())
	defer stop()
	opts := run.PDFOptions{In: o.in, Out: o.out, Pages: pages, Word: o.word, ODF: o.odf, PPTX: o.pptx, Image: o.image}
	if o.dpi != "" {
		dpi, e := strconv.ParseUint(o.dpi, 10, 16)
		if e != nil || dpi < 72 || dpi > 600 {
			return fail(stderr, errors.New("--dpi attend un entier de 72 à 600."))
		}
		opts.DPI = int(dpi)
	}
	res, err := exportPDF(ctx, opts)
	if ctx.Err() != nil {
		err = run.ErrInterrupted
	}
	if err != nil && (!errors.Is(err, run.ErrInterrupted) || len(res.Files) == 0) {
		return fail(stderr, err)
	}
	code := res.ExitCode()
	if o.json {
		var report any = res
		if o.pptx || o.image != "" {
			report = visualReport(res, o.pptx)
		} else if o.word {
			report = wordReport(res)
		}
		code = printJSON(stdout, stderr, report, code)
	} else if _, writeErr := fmt.Fprintln(stdout, formatSummary(res, opts)); writeErr != nil {
		code = fail(stderr, fmt.Errorf("Le résultat n'a pas pu être écrit : %w", writeErr))
	}
	if err != nil {
		return fail(stderr, err)
	}
	return code
}

func pdfDrop(paths []string) bool {
	if len(paths) == 0 || run.BureauInstalled() {
		return false
	}
	for _, p := range paths {
		if !strings.EqualFold(filepath.Ext(p), ".pdf") {
			return false
		}
		if _, err := plainfile.Lstat(p); errors.Is(err, plainfile.ErrSpecial) {
			return false
		}
	}
	return true
}

func pdfOptions(f Form, paths []string, pdfDrop bool) run.PDFOptions {
	if len(paths) == 0 {
		paths = []string{f.In}
	}
	return run.PDFOptions{In: paths, Out: f.Out, Word: f.Word, ODF: f.ODF, PPTX: f.PPTX, Image: f.Image, Dropped: pdfDrop}
}

func convertDrop(o run.PDFOptions, stdout io.Writer, d Display) int {
	if d != nil {
		o.Progress = d.Progress
	}
	ctx, stop := watch.NotifyStop(context.Background())
	defer stop()
	res, err := exportPDF(ctx, o)
	if ctx.Err() != nil {
		err = run.ErrInterrupted
	}
	if d != nil {
		d.CloseProgress()
	}
	code, kind := res.ExitCode(), Info
	var message string
	if err != nil {
		code, kind, message = 2, Error, run.Visible(err.Error())
		if errors.Is(err, run.ErrInterrupted) && len(res.Files) > 0 {
			message = formatSummary(res, o) + "\n" + message
		}
	} else {
		message = formatSummary(res, o)
		if code != 0 {
			kind = Warning
		}
	}
	if d != nil {
		d.Show(message, kind)
	} else if _, err := fmt.Fprintln(stdout, message); err != nil {
		return 2
	}
	return code
}

func previewPDF(o run.PDFOptions) (string, bool) {
	n, refused, err := run.PreviewPDF(o)
	if err != nil {
		return run.Visible(err.Error()), false
	}
	line := fmt.Sprintf("%d PDF à lire.", n)
	if refused > 0 {
		line += fmt.Sprintf(" %d PDF à laisser de côté.", refused)
	}
	return line, n > 0 || o.Dropped && refused > 0
}

func quantity(n int, unit string) string {
	if n > 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// Garder le contrat Excel intact et indiquer zéro ligne même en cas de refus.
type wordFile struct {
	PDF    string          `json:"pdf"`
	ODT    string          `json:"odt,omitempty"`
	DOCX   string          `json:"docx,omitempty"`
	Pages  int             `json:"pages"`
	Lines  int             `json:"lines"`
	Issues []tableau.Issue `json:"issues"`
}

func wordReport(res run.PDFResult) map[string][]wordFile {
	files := make([]wordFile, len(res.Files))
	for i, f := range res.Files {
		files[i] = wordFile{f.PDF, f.ODT, f.DOCX, f.Pages, f.Lines, f.Issues}
	}
	return map[string][]wordFile{"files": files}
}

func visualReport(res run.PDFResult, pptx bool) map[string][]map[string]any {
	files := make([]map[string]any, 0, len(res.Files))
	for _, f := range res.Files {
		file := map[string]any{"pdf": f.PDF, "pages": f.Pages, "issues": f.Issues}
		if pptx {
			file["slides"], file["lines"] = f.Slides, f.Lines
			if f.PPTX != "" {
				file["pptx"] = f.PPTX
			}
		} else {
			file["images"] = append([]string{}, f.Images...)
		}
		files = append(files, file)
	}
	return map[string][]map[string]any{"files": files}
}

func pdfSummary(res run.PDFResult, out string, word bool) string {
	return formatSummary(res, run.PDFOptions{Out: out, Word: word})
}

func pageNumbers(pages []int) string {
	numbers := make([]string, len(pages))
	for i, p := range pages {
		numbers[i] = strconv.Itoa(p)
	}
	return strings.Join(numbers, ", ")
}

func formatSummary(res run.PDFResult, o run.PDFOptions) string {
	out, word, odf := o.Out, o.Word, o.ODF
	if len(res.Files) == 0 {
		return "Aucun PDF à convertir."
	}
	var lines []string
	note := "Seuls les tableaux quadrillés sont repris. Vérifiez les chiffres et les colonnes avant usage."
	if o.Image != "" {
		note = "Vérifiez les images et les pages signalées."
	} else if word || o.PPTX {
		note = "Vérifiez le texte et la mise en page avant usage."
	}
	lines = append(lines, note+" Sortie : "+run.Visible(out))
	names := make(map[string]int)
	for _, f := range res.Files {
		names[run.Visible(filepath.Base(f.PDF))]++
	}
	for _, f := range res.Files {
		label := run.Visible(filepath.Base(f.PDF))
		if names[label] > 1 {
			label = run.Visible(f.PDF)
		}
		if o.Image != "" {
			dest := ""
			if len(f.Images) > 0 {
				name := f.Images[0]
				if f.Pages > 1 {
					name = filepath.Dir(name)
				}
				dest = " → " + run.Visible(filepath.Base(name))
			}
			lines = append(lines, fmt.Sprintf("%s%s : %s sur %s.", label, dest, quantity(len(f.Images), "image"), quantity(f.Pages, "page")))
		} else if o.PPTX {
			if !slices.ContainsFunc(f.Issues, run.PDFReview) {
				dest := "— Aucune présentation créée"
				if f.PPTX != "" {
					dest = "→ " + run.Visible(filepath.Base(f.PPTX))
				}
				lines = append(lines, fmt.Sprintf("%s %s (%s, %s).", label, dest, quantity(f.Slides, "diapositive"), quantity(f.Lines, "ligne")))
			}
		} else if word {
			if !slices.ContainsFunc(f.Issues, run.PDFReview) {
				dest := "— Aucun document Word créé"
				if odf {
					dest = "— Aucun document ODT créé"
				}
				if f.ODT != "" {
					dest = "→ " + run.Visible(filepath.Base(f.ODT))
				} else if f.DOCX != "" {
					dest = "→ " + run.Visible(filepath.Base(f.DOCX))
				}
				lines = append(lines, fmt.Sprintf("%s %s (%s, %s).", label, dest, quantity(f.Pages, "page"), quantity(f.Lines, "ligne")))
			}
		} else if f.XLSX == "" && f.ODS == "" {
			if !slices.ContainsFunc(f.Issues, run.PDFReview) {
				lines = append(lines, label+" : 0 tableau, 0 ligne. Aucun classeur créé.")
			}
		} else {
			tables := "tableau"
			if f.Tables > 1 {
				tables = "tableaux"
			}
			lines = append(lines, fmt.Sprintf("%s → %s : %d %s, %s.", label, run.Visible(filepath.Base(cmp.Or(f.XLSX, f.ODS))), f.Tables, tables, quantity(f.Rows, "ligne")))
		}
		if len(f.RepeatedRowsRemoved) > 0 {
			unit := "page"
			if len(f.RepeatedRowsRemoved) > 1 {
				unit = "pages"
			}
			lines = append(lines, "  Rangée répétée retirée, "+unit+" "+pageNumbers(f.RepeatedRowsRemoved)+".")
		}
		if (f.XLSX != "" || f.ODS != "") && len(f.Empty) > 0 {
			// Une page de texte est normale, un tableau non reconnu ne l'est pas : la citer.
			lines = append(lines, "  Sans tableau reconnu : page "+pageNumbers(f.Empty)+".")
		}
		for _, issue := range f.Issues {
			if run.PDFReview(issue) {
				if issue.Page > 0 {
					lines = append(lines, fmt.Sprintf("%s (page %d) : %s", label, issue.Page, run.Visible(issue.Reason)))
				} else {
					lines = append(lines, label+" : "+run.Visible(issue.Reason))
				}
				continue
			}
			where := ""
			if issue.Page > 0 {
				where = fmt.Sprintf(" (page %d)", issue.Page)
			}
			prefix := "non repris : "
			if word || o.PPTX || o.Image != "" {
				prefix = ""
			}
			lines = append(lines, fmt.Sprintf("  %s%s — %s%s.", label, where, prefix, run.Visible(issue.Reason)))
		}
	}
	return strings.Join(lines, "\n")
}
