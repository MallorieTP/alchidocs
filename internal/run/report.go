package run

// Fichier de suivi : une ligne par fichier d'origine, ajoutée à la fin d'un CSV
// qu'un flux peut relire. L'outil n'en regarde que la première ligne (et la fin),
// pour ne pas écrire dans un fichier qui n'est pas le sien.

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"alchidocs/internal/plainfile"
)

const (
	bom          = "\ufeff" // sans elle, Excel abîme les accents
	reportHeader = "date;statut;fichier;pdf;pages;raison"
)

// now donne la date des lignes ; les tests la remplacent.
var now = time.Now

var errForeign = errors.New("pas un fichier de suivi")

// report ajoute les lignes du lancement au fichier de suivi, s'il est demandé et
// s'il y a quelque chose à noter. Un échec n'annule rien : il devient un
// avertissement.
func (r *Result) report(o Options, start time.Time) {
	// En surveillance, réutiliser le canal existant du journal. Compter les
	// incidents avant de transmettre aussi la simple réserve de relecture.
	if o.BureauWarning != nil && BureauInstalled() {
		defer func() {
			if r.ExitCode() != 0 {
				*o.BureauWarning = true
			}
			for _, m := range r.Made {
				for _, note := range m.Office {
					r.Warnings = append(r.Warnings, filepath.Base(m.Sources[0])+" — "+note)
				}
			}
		}()
	}
	path := o.Report
	if path == "" {
		return
	}
	date := start.Format("2006-01-02 15:04:05")
	var rows [][]string
	for _, m := range r.Made {
		for _, source := range m.Sources {
			reason := m.OCR.String()
			if len(m.Office) != 0 {
				reason = strings.TrimSpace(reason + " " + strings.Join(m.Office, " "))
			}
			rows = append(rows, []string{date, "converti", source, m.PDF, strconv.Itoa(m.Pages), reason})
		}
	}
	for _, s := range r.Skipped {
		if o.Noted != nil && o.Noted(s) {
			continue
		}
		rows = append(rows, []string{date, "non_converti", s.File, "", "", s.Reason})
	}

	if len(rows) == 0 {
		return
	}

	name := filepath.Base(path)
	switch err := o.appendReport(rows); {
	case errors.Is(err, errForeign):
		r.Warnings = append(r.Warnings, fmt.Sprintf("Le fichier de suivi %s existe déjà et n'est pas un fichier de suivi : rien n'y a été écrit.", name))
	case errors.Is(err, plainfile.ErrSpecial):
		r.Warnings = append(r.Warnings, fmt.Sprintf("Le fichier de suivi %s est un lien ou un fichier spécial : rien n'y a été écrit.", name))
	case err != nil:
		r.Warnings = append(r.Warnings, fmt.Sprintf("Le fichier de suivi %s n'a pas pu être écrit (est-il ouvert dans un autre programme ?).", name))
	default:
		r.ReportWritten = path
	}
}

// appendReport ajoute les lignes en une seule écriture, à la fin : un échec ne
// laisse pas un lancement à moitié noté, et deux lancements simultanés ne mêlent
// pas leurs lignes. Un fichier absent ou vide reçoit d'abord l'entête.
func (o Options) appendReport(rows [][]string) (err error) {
	path := o.Report
	if err := o.makeDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := plainfile.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return err
	}

	var b bytes.Buffer
	if size := info.Size(); size == 0 {
		b.WriteString(bom + reportHeader + "\r\n")
	} else {
		head := make([]byte, len(bom)+len(reportHeader)+len("\r\n"))
		n, err := f.ReadAt(head, 0)
		if err != nil && err != io.EOF {
			return err
		}
		first, _, _ := strings.Cut(strings.TrimPrefix(string(head[:n]), bom), "\n")
		if strings.TrimSuffix(first, "\r") != reportHeader {
			return errForeign
		}
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, size-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			b.WriteString("\r\n")
		}
	}

	w := csv.NewWriter(&b)
	w.Comma, w.UseCRLF = ';', true
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	_, err = f.Write(b.Bytes())
	return err
}
