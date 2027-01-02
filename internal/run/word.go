package run

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	pdfread "alchidocs/internal/lecture"
	"alchidocs/internal/plainfile"
	"alchidocs/internal/tableau"
	"alchidocs/internal/word"
)

// PreferExcel ne décide que du choix initial. Une lecture lente ne doit pas
// bloquer la fenêtre. Le canal signale la libération du fichier à ExportPDF.
func PreferExcel(path string) (bool, <-chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	result := make(chan bool, 1)
	released := make(chan struct{})
	go func() { result <- hasGrid(ctx, path, released) }()
	select {
	case found := <-result:
		return found && ctx.Err() == nil, released
	case <-ctx.Done():
		return false, released
	}
}

// Un appel système peut dépasser le délai. Vérifier l’arrêt entre les blocs
// et signaler la fermeture avant même l’analyse du PDF en mémoire.
func readForDetection(ctx context.Context, path string, released chan<- struct{}) []byte {
	defer close(released)
	if stream(path) || checkPDFPath(path, false) != nil {
		return nil
	}
	info, err := plainfile.Lstat(path)
	if err != nil || info.Size() > tableau.MaxBytes || ctx.Err() != nil || !os.SameFile(info, info) {
		return nil
	}
	if inUse(probe(path)) || ctx.Err() != nil {
		return nil
	}
	f, err := plainfile.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if ctx.Err() != nil {
		return nil
	}
	pdf := make([]byte, info.Size())
	for rest := pdf; len(rest) > 0; {
		if ctx.Err() != nil {
			return nil
		}
		n, err := f.Read(rest[:min(len(rest), 64<<10)])
		if err != nil || n == 0 {
			return nil
		}
		rest = rest[n:]
	}
	if ctx.Err() != nil || changed(path, info) {
		return nil
	}
	return pdf
}

func hasGrid(ctx context.Context, path string, released chan<- struct{}) (detected bool) {
	// Une erreur de détection ne doit pas faire tomber la fenêtre.
	defer func() {
		if recover() != nil {
			detected = false
		}
	}()

	pdf := readForDetection(ctx, path, released)
	if len(pdf) == 0 || ctx.Err() != nil {
		return false
	}
	// La sélection 1-10 refuserait les PDF plus courts. Arrêter la lecture
	// dès la première grille sûre ou après la dixième page.
	scan, stop := context.WithCancel(ctx)
	defer stop()
	found := false
	err := pdfread.Read(scan, pdf, pdfread.Options{}, false, func(n int, page *pdfread.Drawing, _ bool) {
		found = tableau.HasTable(page)
		if found || n == 10 {
			stop()
		}
	})
	return found && errors.Is(err, context.Canceled) && ctx.Err() == nil
}

var makeWord = word.Convert

func (f *PDFFile) convertWord(ctx, limited context.Context, e Entry, out string, pdf []byte, pages []int) {
	r, err := makeWord(limited, pdf, word.Options{Pages: pages})
	f.Pages = r.Pages
	scans := map[int]bool{}
	f.Issues = make([]tableau.Issue, 0, len(r.Issues))
	for _, issue := range r.Issues {
		if issue.Reason == pdfread.Scan {
			scans[issue.Page] = true
		}
		f.Issues = append(f.Issues, tableau.Issue(issue))
	}
	const failure = "création du document Word impossible"
	if f.readFailed(ctx, limited, err, failure) {
		return
	}
	if len(pages) > 0 && r.Pages != len(pages) {
		f.refuse("nombre de pages Word différent de la sélection")
		return
	}
	empty, err := emptySections(limited, r.DOCX, r.Pages)
	if f.readFailed(ctx, limited, err, failure) {
		return
	}
	for _, n := range empty {
		if len(pages) > 0 {
			n = pages[n-1]
		}
		if !scans[n] {
			f.Issues = append(f.Issues, tableau.Issue{Page: n, Reason: "page sans texte repris"})
		}
	}
	if r.Lines == 0 || len(empty) == r.Pages {
		f.refuse("aucun texte repris, les scans ne sont pas lus")
		return
	}
	f.DOCX = f.publish(ctx, e, out, pdf, r.DOCX, ".docx", "document Word non écrit")
	if f.DOCX != "" {
		f.Lines = r.Lines
	}
}

// Le moteur donne un total de lignes. Vérifier le texte réellement écrit
// dans chaque section (une par page), y compris dans les cellules.
func emptySections(ctx context.Context, data []byte, pages int) ([]int, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	doc, err := z.Open("word/document.xml")
	if err != nil {
		return nil, err
	}
	defer doc.Close()
	d := xml.NewDecoder(doc)
	var empty []int
	const ns = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	n := 0
	text := false
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Space != ns {
			continue
		}
		switch start.Name.Local {
		case "t":
			if !text {
				var s string
				if err := d.DecodeElement(&s, &start); err != nil {
					return nil, err
				}
				text = strings.TrimSpace(s) != ""
			}
		case "sectPr":
			n++
			if !text {
				empty = append(empty, n)
			}
			text = false
		}
	}
	if n != pages || n == 0 || text {
		return nil, errors.New("sections Word incohérentes")
	}
	return empty, nil
}
