package conversion

import (
	"bytes"
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"alchidocs/internal/run"
)

func TestCatalogueFailClosed(t *testing.T) {
	c := Snapshot()
	if !c.NewRoutesEnabled || c.MaxBatchEntries != 1000 {
		t.Fatal(c)
	}
	seen := map[string]bool{}
	images := 0
	for _, r := range c.Routes {
		k := r.Input + ":" + r.Output + ":" + r.Mode
		if seen[k] {
			t.Fatal(k)
		}
		seen[k] = true
		if k == "pdf:pptx:editable" || runtime.GOOS == "windows" && (k == "pdf:png:visual" || k == "pdf:jpeg:visual") || k == "pdf:xlsx:editable" || k == "pdf:docx:editable" || k == "pdf:odt:editable" || k == "pdf:ods:editable" {
			if !r.Operational || r.State != Available || r.EntryPoint == "" {
				t.Fatal(r)
			}
		} else if r.Operational {
			images++
			if r.State != Legacy || r.Output != "pdf" || r.Input == "pdf" {
				t.Fatal(r)
			}
		} else if r.State == Legacy {
			t.Fatal(r)
		}
		p, ok := PlanForDeclaredFormats(r.Input, r.Output, r.Mode)
		if !ok || p.CanExecute || p.Converted || len(p.Outputs) > 0 || p.InputInspection != "none_declared_formats_only" {
			t.Fatal(p)
		}
	}
	if images != 7 {
		t.Fatal(images)
	}
	if _, ok := PlanForDeclaredFormats("pdf", "pdf", "pdf"); ok {
		t.Fatal("PDF passthrough must not appear as safe route")
	}
}
func TestCataloguePowerPointEtImages(t *testing.T) {
	for _, tc := range []struct {
		out, mode string
		ready     bool
	}{
		{"pptx", "editable", true}, {"png", "visual", runtime.GOOS == "windows"}, {"jpeg", "visual", runtime.GOOS == "windows"},
	} {
		p, ok := PlanForDeclaredFormats("pdf", tc.out, tc.mode)
		if !ok || p.CanExecute || p.Converted || p.Route.Operational != tc.ready || strings.Contains(p.Route.EntryPoint, "--"+tc.out) != tc.ready {
			t.Fatal(p)
		}
		if !tc.ready && (p.Route.State != Blocked || !strings.Contains(p.Route.Limits, "Windows")) {
			t.Fatal(p)
		}
	}
}

func TestWordCatalogue(t *testing.T) {
	p, ok := PlanForDeclaredFormats("pdf", "docx", "editable")
	if !ok || !p.Route.Operational || p.Route.State != Available || !strings.Contains(p.Route.EntryPoint, "--word") || p.CanExecute || p.Converted {
		t.Fatal(p)
	}
	for _, part := range []string{"Objectif : même page, même ligne, même texte", "Times New Roman", "Scans conservés en images", "128 Mio", "200 pages"} {
		if !strings.Contains(p.Route.Limits, part) {
			t.Fatal(p.Route.Limits)
		}
	}
	old, oldPDF := run.AdditionalFormat, run.AdditionalPDF
	t.Cleanup(func() { run.AdditionalFormat, run.AdditionalPDF = old, oldPDF })
	run.AdditionalFormat = func(string) bool { return false }
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) { return nil, "", "", nil }
	p, ok = PlanForDeclaredFormats("pdf", "docx", "editable")
	if !ok || p.Route.Operational || p.Route.State != Blocked || strings.Contains(p.Route.EntryPoint, "--word") {
		t.Fatal(p)
	}
}

func TestCatalogueOpenDocument(t *testing.T) {
	for format, mesures := range map[string][]string{
		"odt": {"19 PDF", "57 pages", "1 908 lignes sur 1 909", "Type3", "Microsoft Word pour Windows"},
		"ods": {"24 PDF", "Microsoft Excel", "cases"},
	} {
		p, ok := PlanForDeclaredFormats("pdf", format, "editable")
		if !ok || !p.Route.Operational || !strings.Contains(p.Route.EntryPoint, "--"+format) {
			t.Fatal(p)
		}
		for _, s := range append(mesures, "02/01/2027", "LibreOffice", "ces exemples") {
			if !strings.Contains(p.Route.Evidence, s) {
				t.Errorf("%s : mesure absente %q", format, s)
			}
		}
	}
}

func TestConsultationNeverConverts(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := HandleCLI([]string{"--capabilities"}, &stdout, &stderr)
	var c Catalogue
	if !handled || code != 0 || json.Unmarshal(stdout.Bytes(), &c) != nil || !c.NewRoutesEnabled {
		t.Fatal(code, stderr.String())
	}
	for _, a := range [][]string{{"--plan", "docx", "pdf", "pdf"}, {"--plan", "pdf", "txt", "text"}, {"--plan", "pdf", "csv", "editable"}} {
		stdout.Reset()
		stderr.Reset()
		handled, code = HandleCLI(a, &stdout, &stderr)
		var p RoutePlan
		if !handled || code != 1 || json.Unmarshal(stdout.Bytes(), &p) != nil || p.CanExecute || p.Converted || p.Route.Operational {
			t.Fatal(a, code, stdout.String(), stderr.String())
		}
	}
	stdout.Reset()
	stderr.Reset()
	handled, code = HandleCLI([]string{"--plan", "jpg", "pdf", "pdf"}, &stdout, &stderr)
	var p RoutePlan
	if !handled || code != 0 || json.Unmarshal(stdout.Bytes(), &p) != nil || p.CanExecute || p.Converted || p.Route.Input != "jpeg" {
		t.Fatal(code, stdout.String())
	}
	for _, a := range [][]string{{"--capabilities", "--watch"}, {"--plan", "pdf", "pdf", "pdf"}, {"--plan", "pdf", "txt", "text", "--in", "x"}} {
		stdout.Reset()
		stderr.Reset()
		if h, c := HandleCLI(a, &stdout, &stderr); !h || c != 2 || stdout.Len() != 0 {
			t.Fatal(a, c, stdout.String())
		}
	}
	if h, _ := HandleCLI([]string{"--in", "x"}, &stdout, &stderr); h {
		t.Fatal("legacy conversion intercepted")
	}
}

func TestCatalogueScans(t *testing.T) {
	for _, r := range Snapshot().Routes {
		if r.Input != "pdf" || !r.Operational {
			continue
		}
		switch r.Output {
		case "docx", "odt", "pptx":
			for _, motif := range []string{"image", "texte non lu", "Windows", "200 ppp", "pixels"} {
				if !strings.Contains(r.Limits, motif) {
					t.Errorf("%s : limite absente %q", r.Output, motif)
				}
			}
		}
	}
}
