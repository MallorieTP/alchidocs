package cli

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"alchidocs/internal/run"
)

func TestImagesDeBoutEnBout(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_OCR") != "1" {
		t.Skip("essais Windows désactivés")
	}
	root, in, out := dirs(t)
	exe := filepath.Join(root, "alchidocs.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "noasm purego", "-o", exe, "../../cmd/alchidocs")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %.500s", err, b)
	}
	src := filepath.Join(in, "stock.pdf")
	pdf := samplePDFBoxes(map[int]string{2: "0 0 9999 9999"}, reading, schedule, stockGrid)
	put(t, src, pdf)
	runImage := func(want int, args ...string) run.PDFFile {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"--in", src, "--out", out, "--json"}, args...)...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		b, err := cmd.Output()
		var r run.PDFResult
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || json.Unmarshal(b, &r) != nil || len(r.Files) != 1 {
			t.Fatalf("%v %s %s", err, b, stderr.String())
		}
		return r.Files[0]
	}
	check := func(path, format string, w int) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		im, f, err := image.Decode(bytes.NewReader(b))
		if err != nil || format != f || im.Bounds().Size() != image.Pt(w, w) {
			t.Fatal(f, err)
		}
	}
	old := filepath.Join(out, "stock", "ancien")
	put(t, old, []byte("ancien"))
	f := runImage(1, "--png", "--pages", "1,4")
	if len(f.Images) != 0 || len(f.Issues) != 3 || f.Issues[2].Page != 1 || f.Issues[2].Reason == "" {
		t.Fatal(f.Issues)
	}
	f = runImage(1, "--png")
	if len(f.Images) != 2 || len(f.Issues) != 1 || f.Issues[0].Page != 2 || f.Pages != 3 {
		t.Fatal(f)
	}
	for i, name := range []string{"stock-page-001.png", "stock-page-003.png"} {
		if f.Images[i] != filepath.Join(out, "stock (2)", name) {
			t.Fatal(f)
		}
		check(f.Images[i], "png", 625)
	}
	occupied := filepath.Join(out, "stock-page-003.jpeg")
	put(t, occupied, []byte("ancien"))
	f = runImage(0, "--jpeg", "--dpi", "72", "--pages=3")
	if len(f.Images) != 1 || f.Images[0] != filepath.Join(out, "stock (2)-page-003.jpeg") {
		t.Fatal(f)
	}
	check(f.Images[0], "jpeg", 300)
	for path, want := range map[string][]byte{src: pdf, old: []byte("ancien"), occupied: []byte("ancien")} {
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, want) {
			t.Fatal(path, err)
		}
	}
}
