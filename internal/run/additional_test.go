package run

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestAdditionalDisabled(t *testing.T) {
	if ignored("alchidocs-bureau.exe.sha256", "alchidocs-bureau.exe") || convertible("plan.docx") {
		t.Fatal("format accepté dans le programme de base")
	}
	AdditionalFormat = func(name string) bool { return filepath.Ext(name) == ".docx" }
	t.Cleanup(func() { AdditionalFormat = nil; AdditionalPDF = nil })
	if convertible("plan.docx") {
		t.Fatal("branchement incomplet")
	}
	AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		return nil, "", "refus expérimental", nil
	}
	if ignored("alchidocs-bureau.exe.sha256", "alchidocs-bureau.exe") || ignored("autre.sha256", "alchidocs-bureau.exe") {
		t.Fatal("empreinte du programme")
	}
	in, o := dirs(t)
	if err := os.WriteFile(filepath.Join(in, "plan.docx"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Execute(t.Context(), o)
	if err != nil || len(r.Made) != 0 || len(r.Skipped) != 1 || r.Skipped[0].Reason != "refus expérimental" {
		t.Fatal(err, r)
	}
	data, err := os.ReadFile(filepath.Join(o.Errors, "plan.docx"))
	if err != nil || string(data) != "original" {
		t.Fatal(err)
	}
}

func TestImagesSeulement(t *testing.T) {
	in, o := dirs(t)
	o.ImagesOnly = true
	p := filepath.Join(in, "plan.docx")
	if e := os.WriteFile(p, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	AdditionalFormat = func(n string) bool { return filepath.Ext(n) == ".docx" }
	AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		t.Fatal("lecture bureautique")
		return nil, "", "", nil
	}
	t.Cleanup(func() { AdditionalPDF = nil; AdditionalFormat = nil })
	if n, _, e := Preview(o); n != 0 || e != nil {
		t.Error(n, e)
	}
	if _, e := Execute(t.Context(), o); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(p); e != nil || string(b) != "original" {
		t.Fatal(e)
	}
}
func TestEmpreinteAutreDossier(t *testing.T) {
	in, o := dirs(t)
	exe, _ := os.Executable()
	AdditionalFormat = func(string) bool { return false }
	t.Cleanup(func() { AdditionalFormat = nil })
	name := filepath.Base(exe) + ".sha256"
	if e := os.WriteFile(filepath.Join(in, name), []byte("autre"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, n, e := Preview(o); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
func TestDocumentsAutonomes(t *testing.T) {
	for _, grouped := range []bool{true, false} {
		in, o := dirs(t)
		o.Group = grouped
		AdditionalFormat = func(n string) bool { return filepath.Ext(n) != ".jpg" }
		pdf := photoPDF(t)
		AdditionalPDF = func(_ context.Context, n string) ([]byte, string, string, error) {
			if filepath.Ext(n) == ".xlsx" {
				return nil, "", "classeur", nil
			}
			return pdf, "À vérifier " + filepath.Ext(n), "", nil
		}
		t.Cleanup(func() { AdditionalPDF = nil; AdditionalFormat = nil })
		for _, name := range []string{"Contrat.docx", "Contrat v1.docx", "Contrat v2.docx", "Contrat.docm", "Contrat.xlsx", "Contrat.jpg", "Contrat (2).jpg"} {
			write(t, filepath.Join(in, name), read(t, filepath.Join("..", "..", "testdata", "petit.jpg")))
		}
		r, e := Execute(t.Context(), o)
		want := 6
		if grouped {
			want = 5
		}
		if e != nil || len(r.Made) != want || len(r.Skipped) != 1 || r.Skipped[0].Reason != "classeur" || r.OfficeChecks() != 4 || r.ExitCode() != 1 {
			t.Fatal(grouped, r, e)
		}
		for _, m := range r.Made {
			for _, p := range m.Sources {
				if additional(p) && (len(m.Sources) != 1 || m.Pages != 1 || m.Office[0] != "À vérifier "+filepath.Ext(p)) {
					t.Fatal(m)
				}
			}
		}
		for _, name := range []string{"Contrat.pdf", "Contrat v1.pdf", "Contrat v2.pdf"} {
			read(t, filepath.Join(o.Out, name))
		}
	}
}

func TestAnnulationSansFin(t *testing.T) {
	in, o := dirs(t)
	p := filepath.Join(in, "plan.docx")
	write(t, p, []byte("original"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	AdditionalFormat = func(n string) bool { return filepath.Ext(n) == ".docx" }
	AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		cancel()
		return nil, "", "interrompu", nil
	}
	t.Cleanup(func() { AdditionalPDF = nil; AdditionalFormat = nil })
	r, e := Execute(ctx, o)
	if e != ErrInterrupted || len(r.Skipped) != 0 || string(read(t, p)) != "original" {
		t.Fatal(e, r)
	}
}

func TestAncienneNotice(t *testing.T) {
	AdditionalFormat = func(string) bool { return false }
	t.Cleanup(func() { AdditionalFormat = nil })
	exe, _ := os.Executable()
	if bureauCompanion(filepath.Dir(exe), "MODIFICATIONS.md", exe) {
		t.Fatal("ancienne exception")
	}
}
