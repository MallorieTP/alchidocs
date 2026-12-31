package cli

import (
	"alchidocs/internal/conversion"
	"alchidocs/internal/run"
	"alchidocs/internal/watch"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBilanCourtBureau(t *testing.T) {
	r := run.Result{Made: make([]run.Made, 30), Skipped: []run.Skipped{{File: "ancien.xls", Reason: "ancien format : enregistrez-le"}}}
	r.Made[29] = run.Made{PDF: "plan.pdf", Sources: []string{"plan.docx"}, Office: []string{"À vérifier à l’œil"}}
	s := summary(r, "PDF", "Erreurs")
	if !strings.Contains(s, "1 document") || !strings.Contains(s, "vérifier") || !strings.Contains(s, ".xls") {
		t.Fatal(s)
	}
}
func TestModesBureau(t *testing.T) {
	run.AdditionalFormat = func(string) bool { return true }
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) { return nil, "", "", nil }
	t.Cleanup(func() { run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	var b bytes.Buffer
	if Main([]string{"--help"}, "", "", &b, &b, nil) != 0 || !strings.Contains(b.String(), "--images-only") {
		t.Error("aide")
	}
	if !strings.Contains(b.String(), "regrouper uniquement les images") || strings.Contains(b.String(), "regrouper les fichiers") {
		t.Error("aide de --group contradictoire")
	}
	for _, ext := range []string{"docx", "docm"} {
		p, ok := conversion.PlanForDeclaredFormats(ext, "pdf", "pdf")
		if !ok || !p.Route.Operational || p.Route.Engine != "topdf" {
			t.Error(ext, p.Route.Engine)
		}
	}
	for _, ext := range []string{"xlsx", "xlsm", "pptx", "pptm", "doc", "xls", "ppt"} {
		p, ok := conversion.PlanForDeclaredFormats(ext, "pdf", "pdf")
		if ok && p.Route.Operational {
			t.Error(ext)
		}
	}
	for _, flag := range []string{"--images-only", "--bureau"} {
		o, e := parse([]string{flag, "--in", "a", "--out", "b", "--watch"})
		opts, err := settings(o)
		if e != nil || err != nil || opts.ImagesOnly != (flag == "--images-only") {
			t.Error(e, err)
		}
	}
}

func TestSurveillanceBureauCode(t *testing.T) {
	old := runWatch
	t.Cleanup(func() { runWatch = old; run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	run.AdditionalFormat = func(string) bool { return true }
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) { return nil, "", "", nil }
	root, in, out := dirs(t)
	for _, want := range []int{0, 1} {
		runWatch = func(_ context.Context, c watch.Config) error {
			if c.Options.BureauWarning == nil {
				t.Fatal("suivi absent")
			}
			if want == 1 {
				*c.Options.BureauWarning = true
			}
			return nil
		}
		if code, _, err := call(t, root, "--watch", "--in", in, "--out", out, "--done", filepath.Join(root, "Faits"), "--errors", filepath.Join(root, "Rejets")); code != want {
			t.Fatal(code, err)
		}
	}
}

func TestApercuBureau(t *testing.T) {
	root, in, out := dirs(t)
	o := run.Options{In: []string{in}, Out: out, Errors: filepath.Join(root, "Rejets"), RefusePDF: true}
	run.AdditionalFormat = func(n string) bool { return filepath.Ext(n) == ".xlsx" }
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		t.Fatal("conversion pendant l’aperçu")
		return nil, "", "", nil
	}
	t.Cleanup(func() { run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	for _, n := range []string{"port.xlsx", "digue.pdf"} {
		if err := os.WriteFile(filepath.Join(in, n), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if line, ok := preview(o); !ok || !strings.Contains(line, "1 refusé") || !strings.Contains(line, "1 sur place") || !strings.Contains(line, "Rejets") {
		t.Fatal(line, ok)
	}
	o.ImagesOnly = true
	if line, ok := preview(o); ok || !strings.Contains(line, "2 sur place") {
		t.Fatal(line, ok)
	}
}

func TestPasse7PrioriteTexte(t *testing.T) {
	r := run.Result{Made: make([]run.Made, 30), Warnings: make([]string, 30), Skipped: make([]run.Skipped, 30), ReportWritten: "suivi.csv"}
	for j := range r.Made {
		r.Made[j] = run.Made{PDF: "plan.pdf", Sources: []string{"plan.docx"}, Office: []string{run.ReviewPrefix + " · " + run.WordNotice + " Images."}}
	}
	r.Made[29] = run.Made{PDF: "mer.pdf", Sources: []string{"mer.docx"}, Office: []string{run.ReviewPrefix + " · " + run.WordNotice + " 4 mots sur 400 non retrouvés."}}
	r.Skipped[29] = run.Skipped{File: "cap.docx", Reason: "texte en trop dans le PDF : 8 mots"}
	s := summary(r, "PDF", "Erreurs")
	for _, want := range []string{"mer.docx", "4 mots sur 400", "cap.docx", "8 mots", "suivi.csv", run.WordNotice} {
		if !strings.Contains(s, want) || strings.Count(s, "\n") >= maxLines {
			t.Fatal(s)
		}
	}
}

func TestBureauEnregistrementImpossible(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("profil Windows")
	}
	run.AdditionalFormat = func(string) bool { return false }
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		t.Fatal("conversion Word inattendue")
		return nil, "", "", nil
	}
	t.Cleanup(func() { run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	exeDir := exeFolder(t, "a.jpg")
	put(t, profile(exeDir), []byte("fichier"))
	s := answered(t, exeDir, convert(true, func(f *Form) { f.Out = filepath.Join(exeDir, "Sortie") }))
	s.check(t, 1, 1, Warning, "Attention : les dossiers choisis n'ont pas pu être enregistrés.\n"+"1 PDF créé dans « Sortie » :\n  a.pdf   (1 page)")
}
