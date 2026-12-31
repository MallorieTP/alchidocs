package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalSafetyImagesOnlyDefault(t *testing.T) {
	root, in, out := dirs(t, "legitime.jpg")
	pdf := filepath.Join(in, "recu.pdf")
	payload := []byte("%PDF-1.7\ncontenu synthétique non approuvé\n%%EOF")
	put(t, pdf, payload)
	errorsDir := filepath.Join(root, "errors")
	code, stdout, stderr := call(t, root, "--in", in, "--out", out, "--errors", errorsDir, "--json")
	if code != 1 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	res := decode(t, stdout)
	if len(res.Made) != 1 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, "mode images uniquement") {
		t.Fatalf("résultat %+v", res)
	}
	after, err := os.ReadFile(pdf)
	if err != nil || string(after) != string(payload) {
		t.Fatalf("original PDF a changé : %v", err)
	}
	if exists(filepath.Join(out, "recu.pdf")) || exists(filepath.Join(errorsDir, "recu.pdf")) || !exists(filepath.Join(out, "legitime.pdf")) {
		t.Fatal("sortie inattendue")
	}
}

func TestDoubleClicLaisseLePDFRecuEnPlace(t *testing.T) {
	dir := exeFolder(t, "photo.jpg")
	path := filepath.Join(dir, "recu.pdf")
	const contenu = "%PDF-1.7\n%%EOF"
	put(t, path, []byte(contenu))
	s := double(t, dir, false)
	if s.code != 1 || !strings.Contains(s.message, "mode images uniquement") {
		t.Fatalf("code %d, bilan %q", s.code, s.message)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != contenu {
		t.Fatalf("PDF reçu modifié ou déplacé : %v", err)
	}
	wantFolder(t, dir, "Erreurs", "PDF", "Traités", "recu.pdf")
	wantFolder(t, filepath.Join(dir, "Erreurs"))
	wantFolder(t, filepath.Join(dir, "PDF"), "photo.pdf")
	wantFolder(t, filepath.Join(dir, "Traités"), "photo.jpg")
}

func TestLocalSafetyPDFExplicitCLI(t *testing.T) {
	root, in, out := dirs(t, "photo.jpg")
	if code, _, err := call(t, root, "--in", in, "--out", out); code != 0 {
		t.Fatal(err)
	}
	second := filepath.Join(root, "sortie2")
	if code, s, err := call(t, root, "--allow-pdf", "--in", filepath.Join(out, "photo.pdf"), "--out", second); code != 0 || !exists(filepath.Join(second, "photo.pdf")) {
		t.Fatalf("%d %s %s", code, s, err)
	}
}

func TestLocalSafetyLotLimiteSansEcriture(t *testing.T) {
	root, in, out := dirs(t)
	for i := 0; i < 1001; i++ {
		put(t, filepath.Join(in, fmt.Sprintf("f%04d.txt", i)), []byte("x"))
	}
	code, _, _ := call(t, root, "--in", in, "--out", out)
	if code != 2 || exists(out) {
		t.Fatalf("lot trop grand non refusé: %d", code)
	}
}

func TestLocalSafetyPDFDisguiseNotConverted(t *testing.T) {
	root, in, out := dirs(t)
	received := filepath.Join(in, "faux.jpg")
	put(t, received, []byte("%PDF-1.7\ncontenu synthétique\n%%EOF"))
	code, stdout, stderr := call(t, root, "--in", in, "--out", out, "--json")
	if code != 1 || stderr != "" {
		t.Fatalf("%d %s %s", code, stdout, stderr)
	}
	res := decode(t, stdout)
	if len(res.Made) != 0 || len(res.Skipped) != 1 || exists(filepath.Join(out, "faux.pdf")) || !exists(received) {
		t.Fatalf("résultat %+v", res)
	}
}

func TestLocalSafetyWatchDefaults(t *testing.T) {
	args, err := parse([]string{"--watch", "--in", "in", "--out", "out", "--done", "done", "--errors", "errors"})
	if err != nil {
		t.Fatal(err)
	}
	if err := checkWatch(args); err != nil {
		t.Fatal(err)
	}
	unsafe, err := parse([]string{"--watch", "--in", "in", "--out", "out", "--allow-pdf"})
	if err != nil || checkWatch(unsafe) == nil {
		t.Fatal("PDF en surveillance acceptés")
	}
	opts, err := settings(args)
	if err != nil || !opts.ImagesOnly || !opts.LimitInputs {
		t.Fatalf("options sûres non appliquées : %+v %v", opts, err)
	}
}
