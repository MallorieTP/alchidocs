package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/ocr"
)

func TestDoubleClicOCRLinux(t *testing.T) {
	dir := exeFolder(t, "a.jpg")
	put(t, filepath.Join(dir, "alchidocs.ini"), []byte("ocr = oui\n"))
	d := &fakeDisplay{answer: convert(true, func(f *Form) {
		if f.OCR {
			t.Fatal("Reconnaissance encore activée sous Linux")
		}
	})}
	code := doubleClick(nil, dir, profile(dir), nil, d, "linux")
	if strings.Contains(personal(dir), "ocr = non") {
		t.Fatal(personal(dir))
	}
	if code != 1 || d.kind != Warning || d.form.OCR || !strings.Contains(d.message, "ocr = non") || !exists(filepath.Join(dir, "PDF", "a.pdf")) {
		t.Fatal(code, d.message, d.form.OCR)
	}
}

func TestDiagnostic(t *testing.T) {
	old := MemoryCapped
	defer func() { MemoryCapped = old }()
	MemoryCapped = false
	for _, args := range [][]string{{"--diagnostic"}, {"--json", "--diagnostic"}} {
		code, out, errOut := call(t, t.TempDir(), args...)
		if code == 0 || errOut != "" || !strings.Contains(out, Version) {
			t.Errorf("Diagnostic manquant %d %q %q", code, out, errOut)
			continue
		}
		if len(args) == 2 {
			var d map[string]any
			if json.Unmarshal([]byte(out), &d) != nil || d["memory_capped"] != false || d["system"] == nil || d["ocr_available"] == nil || d["reason"] == nil {
				t.Fatal(out)
			}
		} else if !strings.Contains(out, "Plafond") || !strings.Contains(out, "OCR") {
			t.Fatal(out)
		}
	}
	if code, _, _ := call(t, t.TempDir(), "--diagnostic", "--watch"); code != 2 {
		t.Fatal(code)
	}
	var out bytes.Buffer
	if code := Main([]string{ocr.Command}, "", "", &out, &out, nil); code == 0 || !strings.Contains(out.String(), "plafond") {
		t.Errorf("Refus sans explication %d %s", code, out.String())
	}
}
