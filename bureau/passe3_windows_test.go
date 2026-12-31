package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/run"
)

func TestConversionAccessoires(t *testing.T) {
	note := checkDocument(t, "cycles.docx", avecAccessoires(t))
	if !strings.Contains(note, "vectorielles") || !strings.Contains(note, "à l’œil") {
		t.Fatal(note)
	}
}

func TestSansPlafondParent(t *testing.T) {
	_, _, why, e := convert(t.Context(), "absent.docx")
	if e != nil || !strings.Contains(why, "plafond") {
		t.Fatal(e, why)
	}
}

func TestVarianteMacro(t *testing.T) {
	p := wordParts("Horticulture")
	p[0][1] = strings.Replace(p[0][1], wordMIME, macroMIME, 1)
	p = append(p, [2]string{"word/vbaProject.bin", "inerte"})
	pdf, note, why, e := prepare(t.Context(), "atelier.docm", zipData(t, p), func(ctx context.Context, data []byte) ([]byte, error) { return exchange(ctx, target(t), data, nil) })
	if e != nil || why != "" || !strings.Contains(note, "macros") || !strings.Contains(pdfText(t, pdf), "Horticulture") {
		t.Fatal(e, why, note)
	}
}

func TestFormatsRefusesEtImagesSeules(t *testing.T) {
	o := folders(t)
	for _, ext := range []string{"docx", "docm", "xlsx", "xlsm", "pptx", "pptm", "doc", "xls", "ppt"} {
		if err := os.WriteFile(filepath.Join(o.In[0], "objet."+ext), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	o.ImagesOnly = true
	r, err := run.Execute(t.Context(), o)
	if err != nil || len(r.Skipped) != 9 || len(r.Made) != 0 {
		t.Fatal(err, r)
	}
	for _, item := range r.Skipped {
		if b, e := os.ReadFile(item.File); e != nil || string(b) != "original" {
			t.Fatal(item.File, e)
		}
	}
	o.ImagesOnly = false
	r, err = run.Execute(t.Context(), o)
	if err != nil || len(r.Skipped) != 9 || len(r.Made) != 0 || r.ExitCode() != 1 {
		t.Fatal(err, r)
	}
	count := 0
	for _, item := range r.Skipped {
		if strings.Contains(item.Reason, excludedFormat) {
			count++
		}
		if b, e := os.ReadFile(filepath.Join(o.Errors, filepath.Base(item.File))); e != nil || string(b) != "original" {
			t.Fatal(item.File, e)
		}
	}
	if count != 6 { // les quatre formats récents et les anciens XLS et PPT
		t.Fatal(r)
	}
}
