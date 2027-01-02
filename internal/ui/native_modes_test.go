package ui

import (
	"runtime"
	"strings"
	"testing"

	"alchidocs/internal/conversion"
)

func TestNativeModesUseCommonCatalogue(t *testing.T) {
	c := conversion.Snapshot()
	modes := nativeModes(c)
	if len(modes) != 11 || !nativeLegacyAllowed(modes, 0) || !strings.Contains(modes[0].note, "rangés dans Traités") || !strings.Contains(modes[0].note, "PDF reçus restent en place") {
		t.Fatal(modes)
	}
	for i, m := range modes[1:] {
		if i+1 == pptxModeIndex {
			if !m.pptx || m.label != "PDF → PowerPoint (modifiable)" {
				t.Fatal(m)
			}
			continue
		}
		if (i+1 == pngModeIndex || i+1 == jpegModeIndex) && runtime.GOOS == "windows" {
			if m.image == "" || m.label != "PDF → images ("+strings.ToUpper(m.image)+")" || !strings.Contains(m.note, "150 ppp") {
				t.Fatal(m)
			}
			continue
		}
		if i+1 == odtModeIndex || i+1 == odsModeIndex {
			if !m.odf || m.legacy || m.word != (i+1 == odtModeIndex) || m.excel != (i+1 == odsModeIndex) || !strings.Contains(m.label, "(LibreOffice)") {
				t.Fatal(m)
			}
			continue
		}
		if i+1 == wordModeIndex {
			if !m.word || m.excel || m.legacy || m.label != "PDF → Word (modifiable)" || !strings.Contains(m.note, "Objectif : même page, même ligne, même texte") || !strings.Contains(m.note, "Scans") {
				t.Fatal(m)
			}
			continue
		}
		if i+1 == excelModeIndex {
			if !m.excel || m.legacy || m.label != "PDF → Excel (tableaux)" || !strings.Contains(m.note, "quadrillage") {
				t.Fatal(m)
			}
			continue
		}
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
	if modes[7].excel || !strings.Contains(modes[7].label, "CSV") {
		t.Fatal(modes[7])
	}
}

func TestCatalogueVisuelAmbigu(t *testing.T) {
	for index, format := range map[int]string{pptxModeIndex: "pptx", pngModeIndex: "png", jpegModeIndex: "jpeg"} {
		c := conversion.Snapshot()
		for _, r := range c.Routes {
			if r.Input == "pdf" && r.Output == format {
				c.Routes = append(c.Routes, r)
				break
			}
		}
		if nativeModes(c)[index].exportPDF() {
			t.Fatal(format)
		}
	}
}

func TestExcelCatalogueAmbigu(t *testing.T) {
	c := conversion.Snapshot()
	c.Schema = ""
	if nativeModes(c)[excelModeIndex].excel {
		t.Fatal("schéma inconnu")
	}
	c = conversion.Snapshot()
	for i, r := range c.Routes {
		if r.Output == "xlsx" {
			c.Routes[i].Operational = false
			if nativeModes(c)[excelModeIndex].excel {
				t.Fatal("route indisponible")
			}
			c.Routes = append(c.Routes, r)
			if nativeModes(c)[excelModeIndex].excel {
				t.Fatal("route en double")
			}
			return
		}
	}
	t.Fatal("route absente")
}
func TestWordCatalogueAmbigu(t *testing.T) {
	c := conversion.Snapshot()
	for i, r := range c.Routes {
		if r.Output != "docx" {
			continue
		}
		c.Routes[i].Operational = false
		if nativeModes(c)[wordModeIndex].word {
			t.Fatal("route indisponible")
		}
		c.Routes = append(c.Routes, r)
		if nativeModes(c)[wordModeIndex].word {
			t.Fatal("route en double")
		}
		return
	}
	t.Fatal("route absente")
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
