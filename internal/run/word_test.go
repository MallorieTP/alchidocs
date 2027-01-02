package run

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"alchidocs/internal/tableau"
	"alchidocs/internal/word"
)

func TestDetectionTournee(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.pdf")
	const body = "10 10 200 80 re 110 10 m 110 90 l 10 50 m 210 50 l S BT /F0 10 Tf 20 30 Td (17) Tj ET"
	data := []byte(fmt.Sprintf("%%PDF-1.6\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n"+
		"2 0 obj\n<</Type/Pages/Count 1/Kids[3 0 R]>>\nendobj\n"+
		"3 0 obj\n<</Type/Page/Parent 2 0 R/Rotate 270/MediaBox[0 0 300 300]/Resources<</Font<</F0<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>/Contents 4 0 R>>\nendobj\n"+
		"4 0 obj\n<</Length %d>>\nstream\n%s\nendstream\nendobj\ntrailer\n<</Size 5/Root 1 0 R>>\nstartxref\n0\n%%%%EOF\n", len(body), body))
	if r, err := tableau.Extract(t.Context(), data, tableau.Options{}); err != nil || len(r.Tables) != 1 {
		t.Fatal(err, r.Issues)
	}
	write(t, path, data)
	if excel, _ := PreferExcel(path); !excel {
		t.Fatal("grille tournée écartée")
	}
}

func TestExportODTLienTourneSeul(t *testing.T) {
	in, o := dirs(t)
	const body = "BT /F 10 Tf 0 1 -1 0 50 50 Tm (Entretien) Tj ET"
	data := fmt.Sprintf("%%PDF-1.6\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n"+
		"2 0 obj\n<</Type/Pages/Count 1/Kids[3 0 R]>>\nendobj\n"+
		"3 0 obj\n<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 300]/Resources<</Font<</F<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>"+
		"/Annots[<</Subtype/Link/Rect[35 45 60 130]/A<</S/URI/URI(https://example.org/plan)>>>>]/Contents 4 0 R>>\nendobj\n"+
		"4 0 obj\n<</Length %d>>\nstream\n%s\nendstream\nendobj\ntrailer\n<</Size 5/Root 1 0 R>>\nstartxref\n0\n%%%%EOF\n", len(body), body)
	write(t, filepath.Join(in, "entretien.pdf"), []byte(data))
	res, err := ExportPDF(t.Context(), PDFOptions{Word: true, ODF: true, In: o.In, Out: o.Out})
	if err != nil || res.ExitCode() != 0 || len(res.Files) != 1 {
		t.Fatal(res, err)
	}
	f := res.Files[0]
	if f.Lines != 1 || f.ODT != filepath.Join(o.Out, "entretien.odt") {
		t.Fatal(f)
	}
	wantNames(t, o.Out, "entretien.odt")
}

func TestWordDelaiDuChoix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "entretien.pdf")
	write(t, path, heavyPDF(1))
	old := probe
	t.Cleanup(func() { probe = old })
	synctest.Test(t, func(t *testing.T) {
		unblock := make(chan struct{})
		defer close(unblock)
		probe = func(string) error { <-unblock; return nil }
		start := time.Now()
		if excel, _ := PreferExcel(path); excel || time.Since(start) != 2*time.Second {
			t.Fatal("délai de détection", time.Since(start))
		}
	})
}

func TestWordPublication(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte("<w:document xmlns:w=\"http://schemas.openxmlformats.org/wordprocessingml/2006/main\"><w:body><w:p><w:r><w:t>16</w:t></w:r></w:p><w:sectPr/></w:body></w:document>")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"modification", "arrêt", "document incomplet", "panique"} {
		t.Run(action, func(t *testing.T) {
			in, o := dirs(t)
			path := filepath.Join(in, "stock.pdf")
			write(t, path, []byte("16"))
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			old := makeWord
			t.Cleanup(func() { makeWord = old })
			makeWord = func(context.Context, []byte, word.Options) (word.Result, error) {
				result := word.Result{Pages: 1, Lines: 1, DOCX: b.Bytes()}
				switch action {
				case "modification":
					write(t, path, []byte("17"))
					if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil || changed(path, before) {
						t.Fatal(err)
					}
				case "arrêt":
					cancel()
				case "document incomplet":
					result.Pages = 2
				case "panique":
					panic("lecture")
				}
				return result, nil
			}
			res, err := ExportPDF(ctx, PDFOptions{Word: true, In: o.In, Out: o.Out})
			if action == "arrêt" {
				if !errors.Is(err, ErrInterrupted) {
					t.Fatal(err)
				}
			} else if err != nil || res.ExitCode() != 1 {
				t.Fatal(res, err)
			}
			f := res.Files[0]
			if f.DOCX != "" || f.Lines != 0 || len(f.Issues) != 1 || action == "modification" && f.Issues[0].Reason != changing {
				t.Fatal(f)
			}
			wantNames(t, o.Out)
		})
	}
}

func TestPDFDetectionBloquee(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := PDFOptions{Detection: make(chan struct{})}
		start := time.Now()
		if _, err := ExportPDF(t.Context(), o); err == nil || time.Since(start) != 2*time.Second {
			t.Fatal("attente non bornée", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Millisecond, cancel)
		start = time.Now()
		if _, err := ExportPDF(ctx, o); !errors.Is(err, ErrInterrupted) || time.Since(start) != time.Millisecond {
			t.Fatal("attente non annulée", err)
		}
	})
}
