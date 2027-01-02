package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"alchidocs/internal/plainfile"
	"alchidocs/internal/rendu"
	"alchidocs/internal/tableau"
)

type PDFOptions struct {
	Dropped   bool
	Detection <-chan struct{} // fermé dès que la détection a libéré le fichier
	PPTX      bool
	Image     string
	DPI       int
	Word      bool
	ODF       bool // ODT pour le texte, ODS pour les tableaux
	In        []string
	Out       string
	Pages     []int
	Progress  func(done, total int)
}

type PDFResult struct {
	Files []PDFFile `json:"files"`
}

type PDFFile struct {
	PDF    string          `json:"pdf"`
	ODT    string          `json:"odt,omitempty"`
	ODS    string          `json:"ods,omitempty"`
	PPTX   string          `json:"pptx,omitempty"`
	Slides int             `json:"slides,omitempty"`
	Images []string        `json:"images,omitempty"`
	DOCX   string          `json:"docx,omitempty"`
	Lines  int             `json:"lines,omitempty"`
	XLSX   string          `json:"xlsx,omitempty"`
	Pages  int             `json:"pages"`
	Tables int             `json:"tables"`
	Rows   int             `json:"rows"`
	Issues []tableau.Issue `json:"issues"`
	Empty  []int           `json:"pages_without_table,omitempty"` // pages lues, sans tableau

	RepeatedRowsRemoved []int `json:"repeated_rows_removed,omitempty"`
}

func (r PDFResult) ExitCode() int {
	for _, f := range r.Files {
		if f.PPTX == "" && len(f.Images) == 0 && f.XLSX == "" && f.DOCX == "" && f.ODT == "" && f.ODS == "" || len(f.Issues) > 0 {
			return 1
		}
	}
	return 0
}

var extractTables = tableau.Extract
var encodeTables = tableau.XLSX

const pdfReviewPrefix = "sortie à vérifier : "

func PDFReview(issue tableau.Issue) bool {
	return strings.HasPrefix(issue.Reason, pdfReviewPrefix)
}

var errPDFName = errors.New("Nom de fichier ou de dossier non représentable en UTF-8.")

// Abs efface « lien/.. » alors que le système remonte depuis la cible du lien.
// Pour une sortie à créer, comparer le premier parent existant.
func checkPDFPath(path string, output bool) error {
	if !utf8.ValidString(path) {
		return errPDFName
	}
	for strings.Contains(path, "..") {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		raw, rawErr := stat(path)
		clean, cleanErr := stat(abs)
		if rawErr == nil && cleanErr == nil && os.SameFile(raw, clean) {
			return nil
		}
		dir, name := filepath.Split(strings.TrimRight(path, "/"+string(filepath.Separator)))
		if !output || !os.IsNotExist(rawErr) || !os.IsNotExist(cleanErr) || name == ".." || dir == path {
			return fmt.Errorf("Le chemin ne désigne pas le même fichier ou dossier après simplification : %s", path)
		}
		path = dir
	}
	return nil
}

// Un dossier peut aussi contenir des images. Seuls ses PDF font partie du lot.
func pdfInputs(o *Options, pages []int) ([]Entry, []Skipped, error) {
	if len(o.In) == 0 {
		return nil, nil, errors.New("Indiquez un PDF ou un dossier avec --in.")
	}
	if len(o.In) > maxInputEntries {
		return nil, nil, errors.New("Lot limité à 1000 entrées.")
	}
	if len(pages) > 0 && (len(o.In) != 1 || !isPDF(o.In[0])) {
		return nil, nil, errors.New("--pages exige un seul fichier PDF.")
	}
	for i, p := range pages {
		if p < 1 || i > 0 && pages[i-1] >= p {
			return nil, nil, errors.New("Pages attendues à partir de 1, triées et sans doublon.")
		}
	}
	o.FilesOnly = o.pdfDrop || len(pages) > 0
	for _, path := range o.In {
		base := filepath.Base(path)
		if stream(path) || base != "." && base != ".." && trailing(base) {
			return nil, nil, fmt.Errorf("Nom d’entrée refusé : %s", path)
		}
		if err := checkPDFPath(path, false); err != nil {
			return nil, nil, err
		}
		info, err := os.Stat(path)
		if err == nil && info.IsDir() {
			if len(pages) > 0 {
				return nil, nil, errors.New("--pages exige un seul fichier PDF, pas un dossier.")
			}
			if plainfile.IsLink(filepath.Clean(path)) {
				return nil, nil, fmt.Errorf("Indiquez le vrai dossier d’entrée : %s", path)
			}
		} else if !isPDF(path) {
			return nil, nil, fmt.Errorf("Fichier PDF attendu : %s", path)
		}
	}
	if stream(o.Out) {
		return nil, nil, errors.New("Nom du dossier de sortie refusé.")
	}
	if err := checkPDFPath(o.Out, true); err != nil {
		return nil, nil, err
	}
	folders, ignored, err := list(o)
	if err != nil {
		return nil, nil, err
	}
	var files []Entry
	for _, f := range folders {
		for _, e := range f.entries(f.names) {
			if isPDF(e.Path) {
				if !utf8.ValidString(e.Path) {
					return nil, nil, errPDFName
				}
				files = append(files, e)
			}
		}
	}
	var refused []Skipped
	for _, s := range ignored {
		if isPDF(s.File) || trailing(s.File) && isPDF(strings.TrimRight(s.File, ". ")) {
			if !utf8.ValidString(s.File) {
				return nil, nil, errPDFName
			}
			refused = append(refused, s)
		}
	}
	return files, refused, nil
}

func (o PDFOptions) validate() error {
	if o.Image != "" {
		if runtime.GOOS != "windows" {
			return rendu.ErrUnsupported
		}
		if o.Word || o.ODF || o.PPTX || o.Image != "png" && o.Image != "jpeg" || o.DPI != 0 && (o.DPI < 72 || o.DPI > 600) {
			return rendu.ErrOptions
		}
	} else if o.DPI != 0 || o.PPTX && (o.Word || o.ODF) {
		return errors.New("Options de conversion PDF incompatibles.")
	}
	return nil
}

func PreviewPDF(o PDFOptions) (int, int, error) {
	if err := o.validate(); err != nil {
		return 0, 0, err
	}
	files, refused, err := pdfInputs(&Options{In: o.In, Out: o.Out, LimitInputs: true, pdfDrop: o.Dropped}, o.Pages)
	return len(files), len(refused), err
}

func ExportPDF(ctx context.Context, o PDFOptions) (PDFResult, error) {
	res := PDFResult{Files: []PDFFile{}}
	if err := o.validate(); err != nil {
		return res, err
	}
	// Sous Windows, notre propre lecture empêcherait le contrôle de disponibilité.
	if o.Detection != nil {
		select {
		case <-o.Detection:
		case <-ctx.Done():
			return res, ErrInterrupted
		case <-time.After(2 * time.Second):
			return res, errors.New("Détection encore en cours. Aucun PDF converti. Réessayez après la fermeture du fichier.")
		}
	}
	if ctx.Err() != nil {
		return res, ErrInterrupted
	}
	opts := Options{In: o.In, Out: o.Out, LimitInputs: true, pdfDrop: o.Dropped}
	files, refused, err := pdfInputs(&opts, o.Pages)
	if err != nil {
		return res, err
	}
	for _, s := range refused {
		res.Files = append(res.Files, PDFFile{PDF: s.File, Issues: []tableau.Issue{{Reason: s.Reason}}})
	}
	if len(files) == 0 {
		return res, nil
	}
	release, err := opts.hold(append(opts.dirs, opts.Out)...)
	defer release()
	if err != nil {
		return res, err
	}
	if o.Progress != nil {
		o.Progress(0, len(files))
	}
	for i, e := range files {
		if ctx.Err() != nil {
			return res, ErrInterrupted
		}
		file := convertPDF(ctx, e, opts.Out, o)
		res.Files = append(res.Files, file)
		if ctx.Err() != nil {
			return res, ErrInterrupted
		}
		if o.Progress != nil {
			o.Progress(i+1, len(files))
		}
	}
	return res, nil
}

func (f *PDFFile) refuse(reason string) {
	f.Issues = append(f.Issues, tableau.Issue{Reason: reason})
}

func convertPDF(ctx context.Context, e Entry, out string, o PDFOptions) (f PDFFile) {
	f.PDF = e.Path
	defer func() {
		if recover() != nil {
			f.refuse(unexpected)
		}
	}()
	if e.Info == nil || !os.SameFile(e.Info, e.Info) || changed(e.Path, e.Info) {
		f.refuse(changing)
		return
	}
	if inUse(probe(e.Path)) {
		f.refuse(unavailable)
		return
	}
	pdf, err := plainfile.Read(e.Path, tableau.MaxBytes)
	if err != nil {
		switch {
		case errors.Is(err, plainfile.ErrTooBig):
			f.refuse("PDF trop volumineux (plus de 128 Mo)")
		case errors.Is(err, plainfile.ErrSpecial):
			f.refuse(special)
		default:
			f.refuse(unavailable)
		}
		return
	}
	if int64(len(pdf)) != e.Info.Size() || changed(e.Path, e.Info) {
		f.refuse(changing)
		return
	}
	limited, cancel := context.WithTimeout(ctx, maxBuild)
	defer cancel()
	if o.Image != "" {
		f.convertImages(ctx, limited, e, out, pdf, o)
		return
	}
	if o.Word || o.PPTX {
		f.convertWord(ctx, limited, e, out, pdf, o)
		return
	}
	result, err := extractTables(limited, pdf, tableau.Options{Pages: o.Pages})
	f.Pages, f.Empty = result.Pages, result.Empty
	f.Issues = append([]tableau.Issue{}, result.Issues...)
	if f.readFailed(ctx, limited, err, "extraction des tableaux impossible") {
		return
	}
	if len(result.Tables) == 0 {
		if len(f.Issues) == 0 {
			f.refuse("aucun tableau repris")
		}
		return
	}
	f.save(ctx, e, out, pdf, result.Tables, o.ODF)
	if f.XLSX != "" || f.ODS != "" {
		f.RepeatedRowsRemoved = result.RepeatedRowsRemoved
	}
	return
}

func (f *PDFFile) readFailed(ctx, limited context.Context, err error, failure string) bool {
	switch {
	case ctx.Err() != nil:
		f.refuse("conversion interrompue")
	case limited.Err() != nil:
		f.refuse(slowPDF)
	case errors.Is(err, tableau.ErrEncrypted):
		f.refuse("PDF chiffré")
	case errors.Is(err, tableau.ErrTooBig):
		f.refuse("PDF trop volumineux ou trop complexe")
	case errors.Is(err, tableau.ErrPages):
		f.refuse("page demandée inexistante")
	case errors.Is(err, tableau.ErrUnreadable):
		f.refuse("PDF illisible")
	case err != nil:
		f.refuse(failure)
	default:
		return false
	}
	return true
}

func (f *PDFFile) save(ctx context.Context, e Entry, out string, pdf []byte, tables []tableau.Table, odf bool) {
	encode, ext, dest := encodeTables, ".xlsx", &f.XLSX
	if odf {
		encode, ext, dest = tableau.ODS, ".ods", &f.ODS
	}
	data, err := encode(tables)
	if err != nil || len(data) == 0 {
		f.refuse("création du classeur impossible")
		return
	}
	path := f.publish(ctx, e, out, pdf, data, ext, "classeur non écrit")
	if path == "" {
		return
	}
	// Ne compter que les lignes effectivement livrées.
	*dest = path
	f.Tables = len(tables)
	for _, t := range tables {
		f.Rows += len(t.Rows)
	}
}

func (f *PDFFile) publish(ctx context.Context, e Entry, out string, pdf, data []byte, ext, failure string) string {
	path, err := writeOutput(ctx, e, out, pdf, data, ext)
	var residual *moveResidual
	switch {
	case errors.As(err, &residual):
		f.refuse(fmt.Sprintf("%s« %s » et « %s »", pdfReviewPrefix, residual.src, residual.dst))
	case needsReview(err):
		f.refuse(pdfReviewPrefix + err.Error())
	case errors.Is(err, errChanged):
		f.refuse(changing)
	case errors.Is(err, ErrInterrupted):
		f.refuse("conversion interrompue")
	case err != nil:
		f.refuse(failure)
	default:
		return path
	}
	return ""
}

// Une modification peut garder la taille et la date. Relire par blocs pour
// ne pas garder deux PDF entiers en mémoire.
func checkOriginalPDF(ctx context.Context, e Entry, pdf []byte) error {
	if ctx.Err() != nil {
		return ErrInterrupted
	}
	f, err := plainfile.Open(e.Path)
	if err != nil {
		return errChanged
	}
	defer f.Close()
	var buf [64 << 10]byte
	for len(pdf) > 0 {
		if ctx.Err() != nil {
			return ErrInterrupted
		}
		n := min(len(pdf), len(buf))
		if _, err := io.ReadFull(f, buf[:n]); err != nil || !bytes.Equal(buf[:n], pdf[:n]) {
			return errChanged
		}
		pdf = pdf[n:]
	}
	if _, err := f.Read(buf[:1]); err != io.EOF || changed(e.Path, e.Info) {
		return errChanged
	}
	return nil
}

func writeOutput(ctx context.Context, e Entry, out string, pdf, data []byte, ext string) (path string, err error) {
	if ctx.Err() != nil {
		return "", ErrInterrupted
	}
	f, err := os.CreateTemp(out, tempPattern)
	if err != nil {
		return "", err
	}
	defer func() {
		f.Close()
		if path == "" && !errors.Is(err, errMoveResidual) {
			err = cleanupTemp(f.Name(), err)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return "", err
	}
	openToOthers(f)
	if err = f.Sync(); err != nil {
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	markZone(f.Name(), zoneOf(e.Path))
	before, err := plainfile.Lstat(f.Name())
	if err != nil || !os.SameFile(before, before) {
		return "", errors.New("identité du fichier temporaire indisponible")
	}
	stem := strings.TrimSuffix(filepath.Base(e.Path), filepath.Ext(e.Path))
	if ctx.Err() != nil {
		return "", ErrInterrupted
	}
	dst, err := putFree(out, func(i int) string {
		if i == 0 {
			return fitName(stem, ext)
		}
		return fitName(stem, fmt.Sprintf(" (%d)%s", i+1, ext))
	}, func(dst string) error {
		if err := checkOriginalPDF(ctx, e, pdf); err != nil {
			return err
		}
		if inUse(probe(e.Path)) {
			return errChanged
		}
		if ctx.Err() != nil {
			return ErrInterrupted
		}
		if changed(f.Name(), before) {
			return &moveResidual{src: f.Name(), dst: dst}
		}
		return renameChecked(f.Name(), dst, before)
	})
	if err != nil {
		return "", err
	}
	return dst, nil
}
