package ui

import (
	"strings"
	"testing"

	"alchidocs/internal/conversion"
)

func TestNativeModesUseCommonCatalogue(t *testing.T) {
	c := conversion.Snapshot()
	modes := nativeModes(c)
	if len(modes) != 7 || !nativeLegacyAllowed(modes, 0) || !strings.Contains(modes[0].note, "rangés dans Traités") || !strings.Contains(modes[0].note, "PDF reçus restent en place") {
		t.Fatal(modes)
	}
	for i, m := range modes[1:] {
		if nativeLegacyAllowed(modes, i+1) || m.legacy || !strings.Contains(m.label, "indisponible") || !strings.Contains(m.note, "Aucun fichier lu ou déplacé") {
			t.Fatal(m)
		}
	}
	if !strings.Contains(modes[1].note, "9 capacité(s)") {
		t.Fatal(modes[1])
	}
	if !strings.Contains(modes[2].note, "non modifiable") {
		t.Fatal(modes[2])
	}
	if !strings.Contains(modes[4].note, "OCR approximatif") {
		t.Fatal(modes[4])
	}
	if !strings.Contains(modes[6].note, "table vérifiée") {
		t.Fatal(modes[6])
	}
}
func TestNativeNewOperationalFlagNeverExecutes(t *testing.T) {
	c := conversion.Snapshot()
	c.NewRoutesEnabled = true
	for i := range c.Routes {
		route := &c.Routes[i]
		route.Operational = true
	}
	m := nativeModes(c)
	for i := 1; i < len(m); i++ {
		if nativeLegacyAllowed(m, i) || m[i].legacy {
			t.Fatalf("new mode %d incorrectly enabled", i)
		}
	}
	if nativeLegacyAllowed(m, -1) || nativeLegacyAllowed(m, 999) {
		t.Fatal("invalid selection accepted")
	}
}
func TestNativeCatalogueFailsClosedForLegacy(t *testing.T) {
	c := conversion.Snapshot()
	c.Schema = "unknown"
	if nativeLegacyAllowed(nativeModes(c), 0) {
		t.Fatal("unknown schema accepted")
	}
	c = conversion.Snapshot()
	for i := range c.Routes {
		c.Routes[i].Operational = false
	}
	if nativeLegacyAllowed(nativeModes(c), 0) {
		t.Fatal("no operational image route accepted")
	}
	c = conversion.Snapshot()
	for _, r := range c.Routes {
		if r.State == conversion.Legacy {
			c.Routes = append(c.Routes, r)
			break
		}
	}
	if nativeLegacyAllowed(nativeModes(c), 0) {
		t.Fatal("ambiguous image route accepted")
	}
}
