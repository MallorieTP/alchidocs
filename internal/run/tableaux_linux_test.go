package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTableauxLienParent(t *testing.T) {
	in, o := dirs(t)
	other := t.TempDir()
	mkdir(t, filepath.Join(other, "archives"))
	if err := os.Symlink(filepath.Join(other, "archives"), filepath.Join(in, "lien")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(in, "stock.pdf"), []byte("16"))
	write(t, filepath.Join(other, "stock.pdf"), []byte("18"))
	raw := in + "/lien/.."
	for _, opts := range []PDFOptions{
		{In: []string{raw}, Out: o.Out},
		{In: []string{raw + "/stock.pdf"}, Out: o.Out},
		{In: o.In, Out: raw + "/classeurs"},
	} {
		if _, err := ExportPDF(t.Context(), opts); err == nil {
			t.Error("autre chemin accepté", opts)
		}
	}
}

func TestTableauxNomUTF8DansDossier(t *testing.T) {
	in, o := dirs(t)
	write(t, filepath.Join(in, "relev\xe9.pdf"), []byte("16"))
	if _, err := ExportPDF(t.Context(), PDFOptions{In: o.In, Out: o.Out}); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatal(err)
	}
}
