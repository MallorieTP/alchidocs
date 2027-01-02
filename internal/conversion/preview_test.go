package conversion

import (
	"alchidocs/internal/ui/plan"
	"testing"
)

func TestNewPreviewUsesOneCatalogueWithoutPermission(t *testing.T) {
	p := PreviewCapabilities()
	if len(p) != len(Snapshot().Routes)+4 {
		t.Fatal(len(p))
	}
	for _, c := range p {
		if c.State != plan.Unavailable || c.Engine == "" || c.Reason == "" {
			t.Fatal(c)
		}
	}
	for _, tc := range []struct {
		id        string
		direction plan.Direction
		mode      plan.Mode
		output    string
	}{{"photo", plan.ToPDF, plan.PDF, "pdf"}, {"doc", plan.ToPDF, plan.PDF, "pdf"}, {"scan", plan.FromPDF, plan.Visual, "png"}, {"scan", plan.FromPDF, plan.Visual, "jpeg"}, {"scan", plan.FromPDF, plan.Editable, "pptx"}, {"scan", plan.FromPDF, plan.Editable, "docx"}, {"scan", plan.FromPDF, plan.Editable, "xlsx"}} {
		r := plan.Prepare(plan.Choice{Direction: tc.direction, Mode: tc.mode, Output: tc.output, ID: "destination-demo", SourceIDs: []string{tc.id}}, plan.DemoSources(), plan.DemoTargets(), p)
		if !r.CanReview || r.CanExecute || r.CapabilityReady || len(r.Items) != 1 || r.Items[0].State != plan.Unavailable || r.Items[0].Evidence == "" {
			t.Fatal(tc, r)
		}
	}
}
