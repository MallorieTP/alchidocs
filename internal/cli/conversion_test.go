package cli

import (
	"alchidocs/internal/conversion"
	"encoding/json"
	"os"
	"testing"
)

func TestConsultationEntreeCLI(t *testing.T) {
	root := t.TempDir()
	code, stdout, stderr := call(t, root, "--capabilities")
	var c conversion.Catalogue
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &c) != nil || !c.NewRoutesEnabled {
		t.Fatal(code, stderr, stdout)
	}
	code, stdout, stderr = call(t, root, "--plan", "pdf", "docx", "editable")
	var p conversion.RoutePlan
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &p) != nil || !p.Route.Operational || p.Route.Engine != "word" || p.CanExecute || p.Converted || len(p.Outputs) > 0 {
		t.Fatal(code, stderr, stdout)
	}
	code, stdout, stderr = call(t, root, "--plan", "pdf", "xlsx", "editable")
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &p) != nil || !p.Route.Operational || p.CanExecute || p.Converted {
		t.Fatal(code, stderr, stdout)
	}
	code, stdout, stderr = call(t, root, "--plan", "jpeg", "pdf", "pdf")
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &p) != nil || p.CanExecute || p.Converted {
		t.Fatal(code, stderr, stdout)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if personal(root) != "" {
		t.Fatal("réglages personnels créés")
	}
}
