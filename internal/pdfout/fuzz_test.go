package pdfout

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"alchidocs/internal/imgload"
)

// Recherche par PDF abîmés, comme dans imgload/fuzz_test.go : un PDF reçu seul, puis réuni
// à une image.

func FuzzPDFSeul(f *testing.F) { fuzzBuild(f) }
func FuzzPDFReuni(f *testing.F) {
	fuzzBuild(f, Source{Pages: []imgload.Page{{Data: []byte(greyJPEG(f, 200)), Format: "jpeg", Width: 8, Height: 8}}})
}

// fuzzBuild abîme un PDF de numérisation et un PDF fait par pdfcpu, et les réunit à others.
// Échec : un arrêt brutal, ou plus de 10 secondes pour un fichier. Une panique ne compte
// pas : internal/run la rattrape, et le document va dans « Erreurs ». Réuni sans les
// contrôles d'avant, le PDF passe aussi au contrôle de fidélité, qui, lui, ne panique jamais.
func fuzzBuild(f *testing.F, others ...Source) {
	scan := pdfOf(scanBodies(f)...)
	made, _ := build(f, Source{PDF: scan}, Source{PDF: scan})
	f.Add(scan)
	f.Add(made)
	f.Add(pdfOf(richPDF(f)...))
	f.Fuzz(func(t *testing.T, data []byte) {
		guard := time.AfterFunc(10*time.Second, func() { panic("plus de 10 secondes pour un fichier") })
		defer guard.Stop()
		func() {
			defer func() { recover() }()
			Build(context.Background(), append([]Source{{PDF: data}}, others...), io.Discard)
		}()
		if len(others) == 0 {
			return
		}
		page, err := imagePDF(context.Background(), others[0].Pages[0], configuration())
		if err != nil {
			t.Fatal(err)
		}
		var merged bytes.Buffer
		func() {
			defer func() { recover() }()
			merge(context.Background(), []io.ReadSeeker{newReader(context.Background(), page), newReader(context.Background(), data)}, &merged, false, configuration())
		}()
		faithful(context.Background(), []part{{page, 0}, {data, 1}}, merged.Bytes(), 2)
	})
}
