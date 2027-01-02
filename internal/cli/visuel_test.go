package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"alchidocs/internal/run"
	"alchidocs/internal/tableau"
	"alchidocs/internal/word"
)

// Les quatre sorties historiques doivent être publiées sans réécriture.
func TestExportsOctetPourOctet(t *testing.T) {
	root, in, out := dirs(t)
	src := filepath.Join(in, "stock.pdf")
	pdf := samplePDF(stockGrid)
	put(t, src, pdf)
	doc, err := word.Convert(t.Context(), pdf, word.Options{})
	if err != nil {
		t.Fatal(err)
	}
	odt, err := word.ConvertODT(t.Context(), pdf, word.Options{})
	if err != nil {
		t.Fatal(err)
	}
	grid, err := tableau.Extract(t.Context(), pdf, tableau.Options{})
	if err != nil {
		t.Fatal(err)
	}
	xlsx, err := tableau.XLSX(grid.Tables)
	if err != nil {
		t.Fatal(err)
	}
	ods, err := tableau.ODS(grid.Tables)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flag, ext string
		want      []byte
	}{
		{"--word", "docx", doc.DOCX}, {"--odt", "odt", odt.ODT}, {"--excel", "xlsx", xlsx}, {"--ods", "ods", ods},
	} {
		code, s, e := call(t, root, tc.flag, "--in", src, "--out", out)
		got, err := os.ReadFile(filepath.Join(out, "stock."+tc.ext))
		if code != 0 || err != nil || !bytes.Equal(got, tc.want) {
			t.Fatal(tc.flag, code, s, e, err)
		}
	}
}

func TestPowerPointDeBoutEnBout(t *testing.T) {
	root, in, out := dirs(t)
	src := filepath.Join(in, "entretien.pdf")
	original := samplePDF(reading, schedule, scanPage)
	put(t, src, original)
	old := filepath.Join(out, "entretien.pptx")
	put(t, old, []byte("ancien"))
	code, s, e := call(t, root, "--pptx", "--in", src, "--out", out, "--pages=1,2")
	if code != 0 || e != "" || !strings.Contains(s, "entretien (2).pptx (2 diapositives, 2 lignes)") {
		t.Fatal(code, s, e)
	}
	code, s, e = call(t, root, "--pptx", "--in", src, "--out", out, "--pages=3", "--json")
	var result run.PDFResult
	if code != 1 || e != "" || json.Unmarshal([]byte(s), &result) != nil || len(result.Files) != 1 || strings.Contains(s, "tables") {
		t.Fatal(code, s, e)
	}
	f := result.Files[0]
	if f.Slides != 1 || f.Lines != 0 || f.PPTX != filepath.Join(out, "entretien (3).pptx") || len(f.Issues) != 1 || f.Issues[0].Page != 3 || !strings.Contains(f.Issues[0].Reason, "texte non lu") {
		t.Fatal(s)
	}
	z, err := zip.OpenReader(f.PPTX)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	slide, err := z.Open("ppt/slides/slide1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer slide.Close()
	if b, err := io.ReadAll(slide); err != nil || !bytes.Contains(b, []byte("<p:pic>")) {
		t.Fatal("image absente", err)
	}
	for path, want := range map[string][]byte{src: original, old: []byte("ancien")} {
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, want) {
			t.Fatal(path, err)
		}
	}
}

func TestChoixPowerPointEtImages(t *testing.T) {
	root, in, out := dirs(t)
	src := filepath.Join(in, "bibliotheque.pdf")
	put(t, src, samplePDF(reading))
	before := personal(root)
	old := exportPDF
	t.Cleanup(func() { exportPDF = old })
	for _, format := range []string{"pptx", "png", "jpeg"} {
		if runtime.GOOS != "windows" && format != "pptx" {
			continue
		}
		called := false
		exportPDF = func(_ context.Context, o run.PDFOptions) (run.PDFResult, error) {
			called = true
			if o.Word || o.ODF || o.PPTX != (format == "pptx") || !o.PPTX && o.Image != format || o.DPI != 0 {
				t.Fatal(o)
			}
			return run.PDFResult{}, nil
		}
		s := answered(t, root, convert(false, func(f *Form) {
			if !f.Word || f.PPTX || f.Image != "" {
				t.Fatal(f)
			}
			f.Word, f.Out = false, out+" exports"
			if format == "pptx" {
				f.PPTX = true
			} else {
				f.Image = format
			}
		}), src)
		if !s.allowed || !called || personal(root) != before {
			t.Fatal(format, s.message)
		}
	}
}

func TestOptionsVisuelles(t *testing.T) {
	root, in, out := dirs(t)
	src := filepath.Join(in, "atelier.pdf")
	put(t, src, samplePDF(schedule))
	for _, args := range [][]string{{"--dpi=150"}, {"--pptx", "--dpi=150"}, {"--png", "--jpeg"}, {"--pptx", "--word"}, {"--png", "--watch"}, {"--pptx", "--ocr"}, {"--jpeg", "--dpi=72", "--dpi=150"}, {"--png", "--dpi=71"}, {"--png", "--dpi=601"}, {"--jpeg", "--dpi=0"}, {"--jpeg", "--dpi=90.5"}} {
		if code, s, e := call(t, root, append(args, "--in", src, "--out", out)...); code != 2 || s != "" || e == "" || exists(out) {
			t.Fatal(args, code, s, e)
		}
	}
	if runtime.GOOS != "windows" {
		for _, flag := range []string{"--png", "--jpeg"} {
			if code, s, e := call(t, root, flag, "--in", src, "--out", out); code != 2 || s != "" || !strings.Contains(e, "Windows") || exists(out) {
				t.Fatal(code, s, e)
			}
		}
	}
}

func TestFondBlancSeul(t *testing.T) {
	const white = "1 g 0 0 300 300 re f "
	for _, format := range []string{"--pptx", "--word", "--odt"} {
		t.Run(format, func(t *testing.T) {
			root, in, out := dirs(t)
			src := filepath.Join(in, "effectifs.pdf")
			put(t, src, samplePDF(white, "0.9 g 0 0 300 300 re f", white+"0 g "+reading, "1 g 0 0 100 100 re f"))
			for _, pages := range []string{"1", "1-4"} {
				code, s, e := call(t, root, format, "--in", src, "--out", out, "--pages", pages, "--json")
				var res run.PDFResult
				if code != 1 || e != "" || json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 1 {
					t.Fatal(code, e)
				}
				f := res.Files[0]
				if (f.DOCX+f.ODT+f.PPTX != "") != (pages == "1-4") || len(f.Issues) == 0 || f.Issues[0].Page != 1 || !strings.Contains(f.Issues[0].Reason, "vide") || pages == "1-4" && len(f.Issues) != 1 {
					t.Fatal(f.Issues)
				}
			}
		})
	}
}

func TestAideScans(t *testing.T) {
	if !strings.Contains(wordHelp, "texte non lu") || strings.Contains(wordHelp, "avec texte repris") {
		t.Fatal("l’aide exclut les scans conservés en image")
	}
}
