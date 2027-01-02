package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"alchidocs/internal/plainfile"
	"alchidocs/internal/rendu"
	"alchidocs/internal/tableau"
)

var renderImages = rendu.Render

// Une réservation par PDF, seulement au premier rendu réussi.
func imageFolder(out, path string) (string, *os.File, error) {
	stem := strings.TrimRight(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), ". ")
	if stem == "" {
		stem = "PDF"
	}
	dir, err := putFree(out, func(i int) string {
		if i == 0 {
			return stem
		}
		return fitName(stem, fmt.Sprintf(" (%d)", i+1))
	}, func(dst string) error { return os.Mkdir(dst, 0700) })
	if err != nil {
		return "", nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || plainfile.IsLink(dir) {
		return "", nil, errChanged
	}
	held, err := pin(dir)
	if err != nil {
		return "", nil, err
	}
	if plainfile.IsLink(dir) || !inPlace(held, dir, info) {
		held.Close()
		return "", nil, errChanged
	}
	return dir, held, nil
}

func (f *PDFFile) convertImages(ctx, limited context.Context, e Entry, out string, pdf []byte, o PDFOptions) {
	dir := out
	var held *os.File
	defer func() {
		if held != nil {
			held.Close()
		}
	}()
	f.Images = []string{}
	f.Issues = []tableau.Issue{}
	accounted := map[int]bool{}
	opts := rendu.Options{Pages: o.Pages, DPI: o.DPI, Format: o.Image}
	opts.OnCount = func(n int) {
		f.Pages = n
		if len(o.Pages) > 0 {
			f.Pages = len(o.Pages)
		}
	}
	opts.OnError = func(n int, err error) {
		f.Issues = append(f.Issues, tableau.Issue{Page: n, Reason: err.Error()})
	}
	stop := errors.New("publication arrêtée")
	r, err := renderImages(limited, pdf, opts, func(n int, data []byte) error {
		if limited.Err() != nil {
			return limited.Err()
		}
		if f.Pages > 1 && held == nil {
			var err error
			dir, held, err = imageFolder(out, e.Path)
			if err != nil {
				opts.OnError(n, errors.New("création du dossier d’images impossible"))
				return stop
			}
		}
		suffix := fmt.Sprintf("-page-%03d.%s", n, o.Image)
		path := f.publish(limited, e, dir, pdf, data, suffix, "image non écrite")
		if path != "" {
			accounted[n] = true
			f.Images = append(f.Images, path)
			return nil
		}
		issue := &f.Issues[len(f.Issues)-1]
		issue.Page = n
		if limited.Err() != nil && ctx.Err() == nil && issue.Reason == "conversion interrompue" {
			issue.Reason = slowPDF
		}
		// Une erreur locale ne doit pas priver les pages suivantes de leur chance.
		if issue.Reason == "image non écrite" {
			return nil
		}
		return stop
	})
	var interrupted string
	switch {
	case ctx.Err() != nil:
		interrupted = "conversion interrompue"
		f.refuse(interrupted)
	case limited.Err() != nil:
		interrupted = slowPDF
		f.refuse(interrupted)
	case err == stop:
		interrupted = stop.Error()
	case errors.Is(err, rendu.ErrMissing) && len(r.Failed) == 0:
		for _, n := range o.Pages {
			if n > r.Pages {
				opts.OnError(n, rendu.ErrMissing)
			}
		}
		interrupted = "sélection invalide, aucune image créée"
		f.refuse(interrupted)
	case err != nil && len(r.Failed) > 0:
		interrupted = "rendu interrompu"
	case err != nil:
		f.readFailed(ctx, limited, err, err.Error())
		interrupted = f.Issues[len(f.Issues)-1].Reason
	}
	if interrupted == "" {
		return
	}
	// Un échec déjà localisé garde son motif, même si la suite est interrompue.
	for _, issue := range f.Issues {
		accounted[issue.Page] = true
	}
	for i := range max(f.Pages, len(o.Pages)) {
		n := i + 1
		if len(o.Pages) > 0 {
			n = o.Pages[i]
		}
		if !accounted[n] {
			f.Issues = append(f.Issues, tableau.Issue{Page: n, Reason: interrupted})
		}
	}
}
