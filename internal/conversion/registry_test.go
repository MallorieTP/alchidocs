package conversion

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCatalogueFailClosed(t *testing.T) {
	c := Snapshot()
	if c.NewRoutesEnabled || c.MaxBatchEntries != 1000 {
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
		if r.Operational {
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
func TestConsultationNeverConverts(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := HandleCLI([]string{"--capabilities"}, &stdout, &stderr)
	var c Catalogue
	if !handled || code != 0 || json.Unmarshal(stdout.Bytes(), &c) != nil || c.NewRoutesEnabled {
		t.Fatal(code, stderr.String())
	}
	for _, a := range [][]string{{"--plan", "docx", "pdf", "pdf"}, {"--plan", "pdf", "docx", "editable"}, {"--plan", "pdf", "png", "visual"}, {"--plan", "pdf", "xlsx", "editable"}} {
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
