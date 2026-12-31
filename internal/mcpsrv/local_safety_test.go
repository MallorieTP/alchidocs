package mcpsrv

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalSafetyServerNoRootFails(t *testing.T) {
	if err := Run(context.Background(), "test", nil); err == nil || !strings.Contains(err.Error(), "--root") {
		t.Fatalf("refus obligatoire : %v", err)
	}
}

func TestLocalSafetyMCPReceivedPDFRemains(t *testing.T) {
	root := t.TempDir()
	in := filepath.Join(root, "in")
	out := filepath.Join(root, "out")
	errs := filepath.Join(root, "errors")
	put(t, "petit.jpg", filepath.Join(in, "photo.jpg"))
	pdf := filepath.Join(in, "recu.pdf")
	data := []byte("%PDF-1.7\ncontenu synthétique\n%%EOF")
	if err := os.WriteFile(pdf, data, 0600); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, root)
	res, _ := converted(t, cs, "convert_folder", map[string]any{"in": in, "out": out, "errors": errs})
	if len(res.Made) != 1 || len(res.Skipped) != 1 || !exists(pdf) || exists(filepath.Join(out, "recu.pdf")) || exists(filepath.Join(errs, "recu.pdf")) {
		t.Fatalf("résultat %+v", res)
	}
	if got, e := os.ReadFile(pdf); e != nil || string(got) != string(data) {
		t.Fatal("PDF original modifié")
	}
}

func TestLocalSafetyWholeVolumeRootRefused(t *testing.T) {
	root := t.TempDir()
	for filepath.Dir(root) != root {
		root = filepath.Dir(root)
	}
	if err := CheckRoot(root); err == nil {
		t.Fatal("racine disque entière acceptée")
	}
}
