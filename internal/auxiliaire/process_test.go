package auxiliaire

import (
	"slices"
	"testing"
)

func TestAuxiliaireSansDescendance(t *testing.T) {
	cmd, err := Command(t.Context(), "essai")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cmd.Environ(), "ALCHIDOCS_AUXILIAIRE=1") {
		t.Error("marque absente")
	}
	t.Setenv("ALCHIDOCS_AUXILIAIRE", "")
	if cmd, err := Command(t.Context(), "essai"); cmd != nil || err == nil {
		t.Error("relance autorisée")
	}
}
