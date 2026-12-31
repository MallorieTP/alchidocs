package plan

import (
	"strings"
	"testing"
)

func validCap(in string) Capability {
	return Capability{Input: in, Output: "pdf", Mode: PDF, State: Validated, Engine: "test", Version: "1.2.3", Evidence: "local-recipe", Reason: "Qualification de test"}
}
func TestPrepareMatchesExactCapabilityButNeverExecutes(t *testing.T) {
	c := Choice{Direction: ToPDF, Mode: PDF, Output: "pdf", ID: "destination-demo", SourceIDs: []string{"photo"}}
	r := Prepare(c, DemoSources(), DemoTargets(), []Capability{validCap("png")})
	if !r.CanReview || !r.CapabilityReady || r.CanExecute || len(r.IntentDigest) != 64 || r.Items[0].State != Validated {
		t.Fatalf("unexpected review %+v", r)
	}
	c.SourceIDs[0] = "doc"
	if r.Choice.SourceIDs[0] != "photo" {
		t.Fatal("intent not cloned")
	}
	second := Prepare(c, DemoSources(), DemoTargets(), []Capability{validCap("png")})
	if second.CapabilityReady || second.CanExecute || second.IntentDigest == r.IntentDigest {
		t.Fatal("non-exact capability approved or digest not changed")
	}
}
func TestCatalogueUnavailableAllPrototypeModes(t *testing.T) {
	for _, x := range []struct {
		d       Direction
		m       Mode
		out, id string
	}{{ToPDF, PDF, "pdf", "photo"}, {ToPDF, PDF, "pdf", "doc"}, {FromPDF, Visual, "png", "scan"}, {FromPDF, Visual, "jpeg", "scan"}, {FromPDF, Visual, "pptx", "scan"}, {FromPDF, Text, "txt", "scan"}, {FromPDF, Editable, "docx", "scan"}, {FromPDF, Editable, "xlsx", "scan"}, {FromPDF, Editable, "csv", "scan"}} {
		r := Prepare(Choice{x.d, x.m, x.out, "destination-demo", []string{x.id}}, DemoSources(), DemoTargets(), DemoCatalogue())
		if !r.CanReview || r.CapabilityReady || r.CanExecute || len(r.Items) != 1 || r.Items[0].State != Unavailable || r.Items[0].Reason == "" {
			t.Fatalf("unexpected %v: %+v", x, r)
		}
	}
}
func TestIncompatibleSourceAndModes(t *testing.T) {
	for _, x := range []Choice{{ToPDF, PDF, "pdf", "destination-demo", []string{"scan"}}, {FromPDF, Visual, "png", "destination-demo", []string{"photo"}}, {FromPDF, Text, "docx", "destination-demo", []string{"scan"}}, {FromPDF, Editable, "pptx", "destination-demo", []string{"scan"}}, {ToPDF, PDF, "pdf", "destination-demo", []string{"old"}}} {
		r := Prepare(x, DemoSources(), DemoTargets(), DemoCatalogue())
		if r.CapabilityReady || r.CanExecute {
			t.Fatalf("incompatible %v approved", x)
		}
	}
	r := Prepare(Choice{FromPDF, Visual, "png", "destination-demo", []string{"scan", "photo"}}, DemoSources(), DemoTargets(), []Capability{{Input: "pdf", Output: "png", Mode: Visual, State: Validated, Engine: "engine", Version: "1", Evidence: "proof"}})
	if r.CapabilityReady || r.CanExecute || r.Items[0].State != Validated || r.Items[1].State != Unavailable {
		t.Fatal("mixed input not blocked")
	}
}
func TestMissingProofDuplicateAndBadIDsFailClosed(t *testing.T) {
	c := Choice{ToPDF, PDF, "pdf", "destination-demo", []string{"photo"}}
	cap := validCap("png")
	cap.Evidence = ""
	for _, caps := range [][]Capability{{cap}, {validCap("png"), validCap("png")}, {{Input: "png", Output: "pdf", Mode: PDF, State: Readiness("ready"), Engine: "test", Version: "1", Evidence: "x"}}} {
		if r := Prepare(c, DemoSources(), DemoTargets(), caps); r.CapabilityReady || r.CanExecute {
			t.Fatal("bad evidence approved")
		}
	}
	for _, x := range []Choice{{ToPDF, PDF, "pdf", "unknown", []string{"photo"}}, {ToPDF, PDF, "pdf", "photo", []string{"photo"}}, {ToPDF, PDF, "pdf", "destination-demo", []string{"photo", "photo"}}, {ToPDF, PDF, "pdf", "destination-demo", []string{"C:/arbitrary"}}, {ToPDF, PDF, "pdf", "destination-demo", nil}} {
		r := Prepare(x, DemoSources(), DemoTargets(), DemoCatalogue())
		if r.CanReview || r.CapabilityReady || r.CanExecute || len(r.Problems) == 0 {
			t.Fatalf("invalid IDs approved %+v", r)
		}
	}
}
func TestTableWarningsAndOriginals(t *testing.T) {
	r := Prepare(Choice{FromPDF, Editable, "xlsx", "destination-demo", []string{"scan"}}, DemoSources(), DemoTargets(), DemoCatalogue())
	if !strings.Contains(r.Fidelity, "aucune formule") || !strings.Contains(r.Safety, "Aucun original") || !strings.Contains(r.Summary(), "aucune conversion") {
		t.Fatal(r)
	}
}
