package run

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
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

func (f *PDFFile) convertWord(ctx, limited context.Context, e Entry, out string, pdf []byte, o PDFOptions) {
	pages, odt := o.Pages, o.ODF
	convert, kind, ext, dest := makeWord, "Word", ".docx", &f.DOCX
	if o.PPTX {
		convert, kind, ext, dest = word.ConvertPPTX, "PowerPoint", ".pptx", &f.PPTX
	} else if odt {
		convert, kind, ext, dest = word.ConvertODT, "ODT", ".odt", &f.ODT
	}
	r, err := convert(limited, pdf, word.Options{Pages: pages})
	f.Pages = r.Pages
	f.Issues = make([]tableau.Issue, 0, len(r.Issues))
	for _, issue := range r.Issues {
		if issue.Reason == pdfread.Scan && o.PPTX {
			issue.Reason = "page scannée : texte non lu"
		}
		f.Issues = append(f.Issues, tableau.Issue(issue))
	}
	failure := "création du document " + kind + " impossible"
	if f.readFailed(ctx, limited, err, failure) {
		return
	}
	if len(pages) > 0 && r.Pages != len(pages) {
		f.refuse("nombre de pages " + kind + " différent de la sélection")
		return
	}
	data := r.DOCX
	var empty []int
	if o.PPTX {
		data = r.PPTX
		empty, err = emptySlides(limited, data, r.Pages)
	} else {
		if odt {
			data = r.ODT
		}
		empty, err = emptySections(limited, data, r.Pages, odt)
	}
	if f.readFailed(ctx, limited, err, failure) {
		return
	}
	empty = append(empty, r.BackgroundOnly...)
	slices.Sort(empty)
	empty = slices.Compact(empty)
	for _, n := range empty {
		if len(pages) > 0 {
			n = pages[n-1]
		}
		reason := "page vide, sans texte repris ni dessin"
		if o.PPTX {
			reason = "diapositive vide, aucun élément repris"
		}
		f.Issues = append(f.Issues, tableau.Issue{Page: n, Reason: reason})
	}
	if len(empty) == r.Pages {
		f.refuse("aucune page reprise")
		return
	}
	if o.PPTX {
		*dest = f.publish(ctx, e, out, pdf, data, ext, "présentation non écrite")
		if *dest != "" {
			f.Slides, f.Lines = r.Pages, r.Lines
		}
		return
	}
	*dest = f.publish(ctx, e, out, pdf, data, ext, "document "+kind+" non écrit")
	if *dest != "" {
		f.Lines = r.Lines
	}
}

// Une diapositive vide garde sa place. Une pièce manquante invalide le fichier.
func emptySlides(ctx context.Context, data []byte, count int) ([]int, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || count < 1 {
		return nil, errors.New("présentation invalide")
	}
	var empty []int
	for i := 1; i <= count; i++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slide, err := z.Open(fmt.Sprintf("ppt/slides/slide%d.xml", i))
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(slide)
		slide.Close()
		if err != nil || !bytes.Contains(b, []byte("</p:spTree>")) {
			return nil, errors.New("diapositive incomplète")
		}
		if !bytes.Contains(b, []byte("<p:pic>")) && !bytes.Contains(b, []byte("<p:sp>")) && !bytes.Contains(b, []byte("<p:graphicFrame>")) {
			empty = append(empty, i)
		}
	}
	return empty, nil
}

// Vérifier le contenu effectivement écrit, y compris les dessins et les cellules.
func emptySections(ctx context.Context, data []byte, pages int, odt bool) ([]int, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	name, ns, tag := "word/document.xml", "http://schemas.openxmlformats.org/wordprocessingml/2006/main", "t"
	if odt {
		name, ns, tag = "content.xml", "urn:oasis:names:tc:opendocument:xmlns:text:1.0", "span"
	}
	doc, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	defer doc.Close()
	d := xml.NewDecoder(doc)
	var empty []int

	n := 0
	textDepth := 0
	content := false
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
		// Un lien tourné peut contenir tout le texte d'un span ODT.
		switch v := token.(type) {
		case xml.CharData:
			if textDepth > 0 && !content && len(bytes.TrimSpace(v)) > 0 {
				content = true
			}
		case xml.EndElement:
			if v.Name.Space == ns && v.Name.Local == tag {
				textDepth--
			}
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !odt && start.Name.Space == ns && start.Name.Local == "drawing" {
			content = true
		}
		if odt && start.Name.Space == "urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" {
			switch start.Name.Local {
			case "image", "line", "rect", "path":
				content = true
			}
		}
		if start.Name.Space != ns {
			continue
		}
		switch start.Name.Local {
		case "p":
			// Dans l'ODT, l'ancre marque le début de page, avant les dessins et les cadres.
			if odt {
				for _, a := range start.Attr {
					if a.Name.Space == ns && a.Name.Local == "style-name" && strings.HasPrefix(a.Value, "Page") {
						if n > 0 && !content {
							empty = append(empty, n)
						}
						n++
						if a.Value != fmt.Sprintf("Page%d", n) {
							return nil, errors.New("pages ODT incohérentes")
						}
						content = false
					}
				}
			}
		case tag:
			textDepth++
		case "sectPr":
			n++
			if !content {
				empty = append(empty, n)
			}
			content = false
		}
	}
	if odt && !content {
		empty = append(empty, n)
	}
	if n != pages || n == 0 || !odt && content {
		return nil, errors.New("sections Word incohérentes")
	}
	return empty, nil
}
