package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"alchidocs/internal/run"
	"alchidocs/internal/tableau"
)

func simulateExcel(t *testing.T, check func(run.PDFOptions)) {
	t.Helper()
	old := exportPDF
	t.Cleanup(func() { exportPDF = old })
	exportPDF = func(_ context.Context, o run.PDFOptions) (run.PDFResult, error) {
		check(o)
		if o.Progress != nil {
			o.Progress(0, 1)
			o.Progress(1, 1)
		}
		return run.PDFResult{Files: []run.PDFFile{{PDF: o.In[0], XLSX: filepath.Join(o.Out, "stock.xlsx"), Tables: 2, Rows: 5, Pages: 3, Issues: []tableau.Issue{{Page: 3, Reason: "quadrillage incomplet"}}}}}, nil
	}
}

func TestExcelCommande(t *testing.T) {
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "stock.pdf")
	put(t, pdf, []byte("stock"))
	simulateExcel(t, func(o run.PDFOptions) {
		if !slices.Equal(o.In, []string{pdf}) || o.Out != out || !slices.Equal(o.Pages, []int{2, 3, 4, 7}) {
			t.Error(o)
		}
	})
	for _, format := range []string{"texte", "json"} {
		args := []string{"--pages=7,2-4,3", "--excel", "--in", pdf, "--out", out}
		if format == "json" {
			args = append(args, "--json")
		}
		code, s, e := call(t, root, args...)
		if code != 1 || e != "" {
			t.Fatal(code, s, e)
		}
		if format == "json" {
			var res run.PDFResult
			if json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 1 || res.Files[0].PDF != pdf || res.Files[0].Issues[0].Page != 3 {
				t.Error(s)
			}
		} else if !strings.Contains(s, "2 tableaux, 5 lignes") || !strings.Contains(s, "page 3") || !strings.Contains(s, "quadrillage incomplet") {
			t.Error(s)
		}
	}
	if code, s, e := call(t, root, "--help"); code != 0 || e != "" || !strings.Contains(s, "--excel") || !strings.Contains(s, "--pages 2-4,7") {
		t.Error(s, e)
	}
}

func TestExcelRefus(t *testing.T) {
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "stock.pdf")
	put(t, pdf, []byte("stock"))
	for _, flag := range []string{"--done", "--errors", "--report", "--ocr", "--watch", "--stop", "--group", "--quality", "--allow-pdf", "--every", "--settle", "--log", "--bureau", "--images-only", "--version", "--help"} {
		code, s, e := call(t, root, flag, "--excel", "--in", pdf, "--out", out)
		if code != 2 || s != "" || !strings.Contains(e, flag) || !strings.Contains(e, "--excel") {
			t.Errorf("%s : %d %q %q", flag, code, s, e)
		}
	}
	for _, value := range []string{"", "0", "2-1", "1-", "-3", "1,", "2,,3", "1.5", "x", "2-3-4", "1-2147483647", "99999999999999999999"} {
		if code, _, e := call(t, root, "--excel", "--pages="+value, "--in", pdf, "--out", out); code != 2 || !strings.Contains(e, "--pages") {
			t.Error(value, code, e)
		}
	}
	for _, args := range [][]string{
		{"--pages", "1", "--in", pdf, "--out", out},
		{"--excel", "--pages", "1", "--in", in, "--out", out},
		{"--excel", "--pages", "1", "--in", pdf, "--in", pdf, "--out", out},
		{"--excel", "--pages", "1", "--pages", "2", "--in", pdf, "--out", out},
		{"--excel", "--in", pdf}, {"--excel", "--out", out},
	} {
		if code, s, e := call(t, root, args...); code != 2 || e == "" || s != "" {
			t.Fatal(args, code, s, e)
		}
	}
	if exists(out) {
		t.Fatal("sortie créée")
	}
}

func TestExcelComplet(t *testing.T) {
	root, in, out := dirs(t)
	old := exportPDF
	t.Cleanup(func() { exportPDF = old })
	exportPDF = func(_ context.Context, o run.PDFOptions) (run.PDFResult, error) {
		if !slices.Equal(o.In, []string{in}) || len(o.Pages) != 0 || o.Out != out {
			t.Fatal(o)
		}
		return run.PDFResult{Files: []run.PDFFile{{PDF: "bibliothèque.pdf", XLSX: "bibliothèque.xlsx", Tables: 1, Rows: 1, Pages: 1}}}, nil
	}
	if code, s, e := call(t, root, "--excel", "--in", in, "--out", out); code != 0 || e != "" || !strings.Contains(s, "1 tableau, 1 ligne") {
		t.Fatal(code, s, e)
	}
}

func TestExcelHorsBureau(t *testing.T) {
	run.AdditionalFormat = func(string) bool { return false }
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) { return nil, "", "", nil }
	t.Cleanup(func() { run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "entretien.pdf")
	put(t, pdf, []byte("planning"))
	if code, _, _ := call(t, root, "--excel", "--in", pdf, "--out", out); code != 2 || pdfDrop([]string{pdf}) {
		t.Fatal("Excel dans le programme Bureautique")
	}
	if code, _, _ := call(t, root, "--word", "--in", pdf, "--out", out); code != 2 {
		t.Fatal("Word dans le programme Bureautique")
	}
	if _, s, _ := call(t, root, "--help"); strings.Contains(s, "--excel") || strings.Contains(s, "--word") {
		t.Fatal(s)
	}
}

func TestExcelDepot(t *testing.T) {
	root, in, out := dirs(t)
	a, b := filepath.Join(in, "stock.PDF"), filepath.Join(in, "entretien.pdf")
	put(t, a, stockPDF())
	put(t, b, []byte("entretien"))
	calls := 0
	simulateExcel(t, func(o run.PDFOptions) {
		calls++
		if !slices.Equal(o.In, []string{a, b}) || o.Out != out || len(o.Pages) != 0 {
			t.Error(o)
		}
	})
	s := double(t, root, true, a, b)
	s.check(t, 1, 1, Warning, s.message)
	if !s.form.Excel || !s.allowed || !strings.Contains(s.line, "2 PDF") || !strings.Contains(s.message, "page 3") || !strings.Contains(s.message, "2 tableaux, 5 lignes") {
		t.Fatal(s.form, s.line, s.message)
	}
	if next := answered(t, root, closeForm); next.form.Excel {
		t.Fatal("mode retenu")
	}
	if answered(t, root, closeForm, in).form.Excel {
		t.Fatal("dossier pris pour un fichier")
	}
	var stdout bytes.Buffer
	if code := doubleClick([]string{a, b}, root, profile(root), &stdout, nil, "linux"); code != 1 || calls != 2 || !strings.Contains(stdout.String(), "page 3") {
		t.Fatal(code, calls, stdout.String())
	}
	if exists(filepath.Join(root, "Traités")) || exists(filepath.Join(root, "Erreurs")) {
		t.Fatal("rangement non demandé")
	}
}

func TestExcelDepotMixte(t *testing.T) {
	root, in, out := dirs(t, "atelier.jpg")
	pdf := filepath.Join(in, "entretien.pdf")
	put(t, pdf, []byte("planning"))
	simulateExcel(t, func(run.PDFOptions) { t.Fatal("Excel sur un dépôt mixte") })
	s := double(t, root, false, filepath.Join(in, "atelier.jpg"), pdf)
	if s.form.Excel || s.code != 1 || !exists(filepath.Join(out, "atelier.pdf")) {
		t.Fatal(s.form, s.code, s.message)
	}
	if b, err := os.ReadFile(pdf); err != nil || string(b) != "planning" {
		t.Fatal(err)
	}
}

func TestExcelChoixManuel(t *testing.T) {
	root, in, out := dirs(t, "atelier.jpg")
	put(t, filepath.Join(in, "entretien.pdf"), []byte("planning"))
	simulateExcel(t, func(o run.PDFOptions) {
		if !slices.Equal(o.In, []string{in}) || o.Out != out {
			t.Error(o)
		}
	})
	s := answered(t, root, func(f Form, check func(Form) (string, bool)) (Form, bool, error) {
		f.In, f.Out, f.Excel = in, out, true
		f.Done, f.Errors, f.Report = out, out, out
		if line, ok := check(f); !ok || !strings.Contains(line, "1 PDF") {
			t.Fatal(line)
		}
		return f, true, nil
	})
	if s.code != 1 || !exists(filepath.Join(in, "atelier.jpg")) || !exists(filepath.Join(in, "entretien.pdf")) {
		t.Fatal(s.message)
	}
}

func TestExcelSansEnregistrer(t *testing.T) {
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "stock.pdf")
	put(t, pdf, []byte("stock"))
	put(t, filepath.Join(profile(root), "alchidocs.ini"), []byte("ocr = oui\n"))
	before := personal(root)
	initial := answered(t, root, closeForm).form
	simulateExcel(t, func(o run.PDFOptions) {
		if o.Out != out+" classeurs" {
			t.Error(o)
		}
	})
	for _, paths := range [][]string{nil, {pdf}} {
		s := answered(t, root, func(f Form, check func(Form) (string, bool)) (Form, bool, error) {
			if !f.Dropped {
				f.In = in
			}
			f.Excel, f.Word, f.Out, f.OCR = true, false, out+" classeurs", !f.OCR
			return f, true, nil
		}, paths...)
		if s.code != 1 || personal(root) != before || answered(t, root, closeForm).form != initial {
			t.Fatal("réglages modifiés en mode Excel", s.code, personal(root))
		}
	}
}

func TestExcelArretCommande(t *testing.T) {
	root, in, out := dirs(t)
	old := exportPDF
	t.Cleanup(func() { exportPDF = old })
	var received context.Context
	exportPDF = func(ctx context.Context, o run.PDFOptions) (run.PDFResult, error) {
		received = ctx
		return run.PDFResult{}, run.ErrInterrupted
	}
	code, s, e := call(t, root, "--excel", "--in", in, "--out", out)
	if code == 0 || s != "" || e == "" || received == nil || received.Err() != context.Canceled {
		t.Fatal("arrêt sans contexte annulable libéré", code, received)
	}
}

func TestExcelBilanIncertain(t *testing.T) {
	reason := "sortie à vérifier : classeurs/stock.tmp et classeurs/stock.xlsx"
	s := pdfSummary(run.PDFResult{Files: []run.PDFFile{
		{PDF: "stock.pdf", Issues: []tableau.Issue{{Reason: reason}, {Page: 2, Reason: "sans texte"}}},
	}}, "classeurs", false)
	if strings.Contains(s, "Aucun classeur créé") || !strings.Contains(s, reason) {
		t.Fatal(s)
	}
}

func TestExcelHomonymes(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "atelier", "stock.pdf"), filepath.Join(root, "réserve", "stock.pdf")
	s := pdfSummary(run.PDFResult{Files: []run.PDFFile{
		{PDF: a, XLSX: "stock.xlsx", Rows: 2, Tables: 1},
		{PDF: b, Issues: []tableau.Issue{{Page: 1, Reason: "sans texte"}}},
	}}, "classeurs", false)
	if !strings.Contains(s, a+" →") || !strings.Contains(s, b+" (page 1)") {
		t.Fatal(s)
	}
}

func TestExcelDossiersRelatifs(t *testing.T) {
	root, in, out := dirs(t)
	put(t, filepath.Join(in, "relevés.pdf"), []byte("illisible"))
	for _, path := range []string{".", ".."} {
		t.Chdir(in)
		if path == ".." {
			sub := filepath.Join(in, "archives")
			if err := os.Mkdir(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(sub)
		}
		if code, s, e := call(t, root, "--excel", "--in", path, "--out", out); code != 1 || !strings.Contains(s, "relevés.pdf") || e != "" {
			t.Error(path, code, s, e)
		}
	}
}

func TestExcelBilanNonEcrit(t *testing.T) {
	root, in, out := dirs(t)
	var stderr bytes.Buffer
	code := Main([]string{"--excel", "--in", in, "--out", out}, root, "", brokenWriter{}, &stderr, nil)
	if code != 2 || !strings.Contains(stderr.String(), "broken pipe") {
		t.Error(code, stderr.String())
	}
}

func TestRepeatedRowsReport(t *testing.T) {
	res := run.PDFResult{Files: []run.PDFFile{{PDF: "stock.pdf", XLSX: "stock.xlsx", Pages: 3, Tables: 1, Rows: 4, RepeatedRowsRemoved: []int{2, 3}}}}
	text := pdfSummary(res, "sortie", false)
	data, err := json.Marshal(res)
	if err != nil || res.ExitCode() != 0 || !strings.Contains(text, "Rangée répétée retirée, pages 2, 3.") || !bytes.Contains(data, []byte(`"repeated_rows_removed":[2,3]`)) {
		t.Fatal(text, string(data), err)
	}
}

func TestSummaryCitesPagesWithoutTable(t *testing.T) {
	text := pdfSummary(run.PDFResult{Files: []run.PDFFile{{PDF: "stock.pdf", XLSX: "stock.xlsx", Pages: 3, Tables: 1, Rows: 4, Empty: []int{1, 3}}}}, "sortie", false)
	if !strings.Contains(text, "Sans tableau reconnu : page 1, 3.") {
		t.Fatal(text)
	}
}

func TestPDFBilanInterrompu(t *testing.T) {
	root, in, out := dirs(t)
	old := exportPDF
	t.Cleanup(func() { exportPDF = old })
	for _, mode := range []string{"--word", "--excel"} {
		word := mode == "--word"
		name := "stock.xlsx"
		if word {
			name = "stock.docx"
		}
		review := "sortie à vérifier : planning.tmp et planning" + filepath.Ext(name)
		exportPDF = func(context.Context, run.PDFOptions) (run.PDFResult, error) {
			f := run.PDFFile{PDF: "stock.pdf", Pages: 2, Issues: []tableau.Issue{{Page: 2, Reason: "page scannée"}}}
			if word {
				f.DOCX, f.Lines = name, 1
			} else {
				f.XLSX, f.Rows, f.Tables = name, 1, 1
			}
			g := run.PDFFile{PDF: "entretien.pdf", Issues: []tableau.Issue{{Reason: review}}}
			return run.PDFResult{Files: []run.PDFFile{f, g}}, run.ErrInterrupted
		}
		args := []string{mode, "--in", in, "--out", out}
		code, s, e := call(t, root, args...)
		if code != 2 || !strings.Contains(s, name) || !strings.Contains(s, "page 2") || !strings.Contains(s, "scannée") ||
			!strings.Contains(s, review) || strings.TrimSpace(e) != run.ErrInterrupted.Error() {
			t.Error(mode, code, s, e)
		}
		code, s, e = call(t, root, append(args, "--json")...)
		var res run.PDFResult
		if code != 2 || json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 2 || res.Files[0].DOCX+res.Files[0].XLSX != name ||
			len(res.Files[0].Issues) != 1 || res.Files[0].Issues[0].Page != 2 || len(res.Files[1].Issues) != 1 ||
			res.Files[1].Issues[0].Reason != review || strings.TrimSpace(e) != run.ErrInterrupted.Error() {
			t.Error(mode, code, s, e)
		}
		d := &fakeDisplay{}
		code = convertDrop(run.PDFOptions{Word: word, Out: out}, nil, d)
		if code != 2 || d.kind != Error || !strings.Contains(d.message, name) || !strings.Contains(d.message, "scannée") ||
			!strings.Contains(d.message, review) || !strings.HasSuffix(d.message, run.ErrInterrupted.Error()) {
			t.Error(mode, d.message)
		}
	}
}

func TestPDFDepotInaccessible(t *testing.T) {
	root, in, out := dirs(t)
	a, b := filepath.Join(in, "stock.pdf"), filepath.Join(in, "entretien.pdf")
	put(t, a, stockPDF())
	s := double(t, root, true, a, b)
	if !s.form.Excel || !s.allowed || s.code != 1 || !exists(filepath.Join(out, "stock.xlsx")) || !strings.Contains(s.message, "entretien.pdf") || !strings.Contains(s.message, "inaccessible") {
		t.Error(s.form, s.line, s.code, s.message)
	}
	s = double(t, root, true, b)
	if !s.form.Word || s.code != 1 || !strings.Contains(s.message, "entretien.pdf") {
		t.Error(s.form, s.line, s.code, s.message)
	}
	if err := os.Mkdir(b, 0700); err != nil || pdfDrop([]string{a, b}) {
		t.Fatal("dossier pris pour un PDF", err)
	}
}

func TestPDFAide(t *testing.T) {
	_, help, _ := call(t, t.TempDir(), "--help")
	for _, part := range []string{"Objectif : même page, même ligne, même texte", "signets", "symboles de Windows"} {
		if !strings.Contains(help, part) {
			t.Error(part)
		}
	}
}
