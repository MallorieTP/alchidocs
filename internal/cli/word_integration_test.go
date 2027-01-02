package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"alchidocs/internal/run"
)

const (
	reading  = "BT /F 10 Tf 15 70 Td (Temperature 18) Tj ET"
	schedule = "BT /F 10 Tf 15 70 Td (Entretien 7) Tj ET"
	scanPage = "q 300 0 0 300 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /RGB ID \xff\x00\x00 EI Q"
)

func TestWordDeBoutEnBout(t *testing.T) {
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "entretien.pdf")
	original := samplePDF("q Q", reading, schedule, scanPage)
	put(t, pdf, original)
	old := filepath.Join(out, "entretien.docx")
	put(t, old, []byte("ancien"))
	code, s, e := call(t, root, "--pages=2-3,4", "--word", "--in", pdf, "--out", out, "--json")
	var res run.PDFResult
	if code != 1 || e != "" || json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 1 || strings.Contains(s, "tables") {
		t.Fatal(code, s, e)
	}
	f := res.Files[0]
	if f.PDF != pdf || f.DOCX != filepath.Join(out, "entretien (2).docx") || f.Pages != 3 || f.Lines != 2 || len(f.Issues) != 1 || !strings.Contains(f.Issues[0].Reason, "scannée") {
		t.Fatal(s)
	}
	for _, issue := range f.Issues {
		if issue.Page != 4 {
			t.Fatal(issue)
		}
	}
	z, err := zip.OpenReader(f.DOCX)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	doc, err := z.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	var pages []string
	var line strings.Builder
	d := xml.NewDecoder(doc)
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if start, ok := token.(xml.StartElement); ok {
			switch start.Name.Local {
			case "t":
				var v string
				if err := d.DecodeElement(&v, &start); err != nil {
					t.Fatal(err)
				}
				line.WriteString(v)
			case "sectPr":
				pages = append(pages, line.String())
				line.Reset()
			}
		}
	}
	if !slices.Equal(pages, []string{"Temperature 18", "Entretien 7", ""}) {
		t.Fatal(pages)
	}
	for path, want := range map[string][]byte{old: []byte("ancien"), pdf: original} {
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatal(path, err)
		}
	}
}

func TestWordLot(t *testing.T) {
	root, in, out := dirs(t)
	put(t, filepath.Join(in, "scan.pdf"), samplePDF(scanPage))
	put(t, filepath.Join(in, "entretien.pdf"), samplePDF(schedule, "q Q"))
	put(t, filepath.Join(in, "notes.txt"), []byte("notes"))
	code, s, e := call(t, root, "--word", "--in", in, "--out", out)
	if code != 1 || e != "" {
		t.Fatal(code, s, e)
	}
	for _, part := range []string{"2 pages, 1 ligne", "page 2", "sans texte repris", "scannée"} {
		if !strings.Contains(s, part) {
			t.Error(part, s)
		}
	}
	wantFolder(t, out, "entretien.docx", "scan.docx")
	wantFolder(t, in, "entretien.pdf", "notes.txt", "scan.pdf")
}

func TestWordScanSeul(t *testing.T) {
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "temperature.pdf")
	put(t, pdf, samplePDF(reading, scanPage))
	code, s, e := call(t, root, "--word", "--in", pdf, "--out", out, "--pages", "2", "--json")
	var res run.PDFResult
	if code != 1 || e != "" || json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 1 || !strings.Contains(s, `"lines": 0`) || !strings.Contains(s, `"docx"`) {
		t.Fatal(code, s, e)
	}
	f := res.Files[0]
	if f.Pages != 1 || len(f.Issues) == 0 || f.Issues[0].Page != 2 || !strings.Contains(f.Issues[0].Reason, "scannée") {
		t.Fatal(s)
	}
	wantFolder(t, out, "temperature.docx")
}

func TestPageNonReprise(t *testing.T) {
	// Le cisaillement ne peut pas être remplacé par un quart de tour.
	scan := strings.Replace(scanPage, "300 0 0 300", "100 0 20 100", 1)
	for _, format := range []string{"--pptx", "--word", "--odt"} {
		t.Run(format, func(t *testing.T) {
			root, in, out := dirs(t)
			pdf := filepath.Join(in, "entretien.pdf")
			put(t, pdf, samplePDF(schedule, reading, scan))
			for _, pages := range []string{"1,3", "3"} {
				code, s, e := call(t, root, format, "--in", pdf, "--out", out, "--pages", pages, "--json")
				var res run.PDFResult
				if code != 1 || e != "" || json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 1 {
					t.Fatal(code, e)
				}
				f := res.Files[0]
				if (f.DOCX+f.ODT+f.PPTX != "") != (pages == "1,3") {
					t.Fatal(pages, f.Issues)
				}
				found := false
				for _, issue := range f.Issues {
					if issue.Page == 3 && strings.Contains(issue.Reason, "vide") {
						found = true
					}
				}
				if !found {
					t.Fatal("page vide non signalée", f.Issues)
				}
			}
		})
	}
}

func TestWordRefus(t *testing.T) {
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "effectifs.pdf")
	put(t, pdf, samplePDF(reading))
	for _, args := range [][]string{{"--excel"}, {"--watch"}, {"--ocr"}, {"--allow-pdf"}, {"--group=yes"}, {"--pages=0"}, {"--pages=1", "--pages=1"}} {
		code, s, e := call(t, root, append([]string{"--word", "--in", pdf, "--out", out}, args...)...)
		if code != 2 || s != "" || e == "" || args[0] == "--excel" && (!strings.Contains(e, "--excel") || !strings.Contains(e, "--word")) {
			t.Fatal(args, code, s, e)
		}
	}
	if code, _, _ := call(t, root, "--word", "--in", in, "--out", out, "--pages", "1"); code != 2 {
		t.Fatal(code)
	}
	if code, s, e := call(t, root, "--word", "--in", pdf, "--out", out, "--pages", "2"); code != 1 || !strings.Contains(s, "inexistante") || e != "" {
		t.Fatal(code, s, e)
	}
	wantFolder(t, out)
	if code, s, _ := call(t, root, "--help"); code != 0 || !strings.Contains(s, "--word") {
		t.Fatal(s)
	}
}

func TestChoixPDF(t *testing.T) {
	root, in, _ := dirs(t)
	first, second := filepath.Join(in, "releves.pdf"), filepath.Join(in, "stock.pdf")
	put(t, second, stockPDF())
	for _, i := range []int{1, 10, 11, 0, -1} {
		pages := slices.Repeat([]string{reading}, 11)
		if i > 0 {
			pages[i-1] = stockGrid
		}
		data := samplePDF(pages...)
		if i < 0 {
			data = []byte("illisible")
		}
		put(t, first, data)
		f := answered(t, root, closeForm, first, second).form
		want := i > 0 && i <= 10
		if f.Excel != want || f.Word == want {
			t.Fatal(i, f)
		}
	}
}

func TestWordDepotEtChoixManuel(t *testing.T) {
	root, in, out := dirs(t)
	a, b := filepath.Join(in, "stock.pdf"), filepath.Join(root, "atelier", "stock.pdf")
	put(t, a, samplePDF(reading))
	put(t, b, samplePDF(schedule))
	before := personal(root)
	var stdout bytes.Buffer
	if code := doubleClick([]string{a, b}, root, profile(root), &stdout, nil, "linux"); code != 0 || !strings.Contains(stdout.String(), a+" →") || !strings.Contains(stdout.String(), b+" →") {
		t.Fatal(code, stdout.String())
	}
	wantFolder(t, out, "stock (2).docx", "stock.docx")
	put(t, a, stockPDF())
	s := answered(t, root, convert(false, func(f *Form) {
		if !f.Excel || f.Word {
			t.Fatal(f)
		}
		f.Excel, f.Word, f.Out, f.OCR = false, true, out+" modifiables", true
	}), a)
	if !s.allowed || !exists(filepath.Join(out+" modifiables", "stock.docx")) || !strings.Contains(s.message, "stock.docx") {
		t.Fatal(s.code, s.message)
	}
	if personal(root) != before || answered(t, root, closeForm).form.Word {
		t.Fatal("réglages Word retenus")
	}
}

func TestWordArretApresPublication(t *testing.T) {
	root, in, out := dirs(t)
	put(t, filepath.Join(in, "entretien.pdf"), samplePDF(schedule, scanPage))
	put(t, filepath.Join(in, "stock.pdf"), stockPDF())
	old := exportPDF
	t.Cleanup(func() { exportPDF = old })
	exportPDF = func(ctx context.Context, o run.PDFOptions) (run.PDFResult, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		o.Progress = func(done, total int) {
			if done == 1 {
				cancel()
			}
		}
		return run.ExportPDF(ctx, o)
	}
	code, s, e := call(t, root, "--word", "--in", in, "--out", out, "--json")
	var res run.PDFResult
	if code != 2 || strings.TrimSpace(e) != run.ErrInterrupted.Error() || json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 1 {
		t.Fatal(code, s, e)
	}
	f := res.Files[0]
	if f.DOCX != filepath.Join(out, "entretien.docx") || f.Lines != 1 || len(f.Issues) != 1 || f.Issues[0].Page != 2 || !strings.Contains(f.Issues[0].Reason, "scannée") {
		t.Fatal(s)
	}
	wantFolder(t, out, "entretien.docx")
}
