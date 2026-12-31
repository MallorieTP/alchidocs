package pdfout

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"

	"alchidocs/internal/imgload"
	"alchidocs/internal/ocr"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func TestOCRTransparence(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 96, 64))
	for y := range 64 {
		for x := range 96 {
			im.SetNRGBA(x, y, color.NRGBA{R: byte(x), G: byte(y), B: 255, A: byte(2 * x)})
		}
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, im); err != nil {
		t.Fatal(err)
	}
	pages, err := imgload.Load(pngData.Bytes(), imgload.Original)
	if err != nil {
		t.Fatal(err)
	}
	a, b := Source{Pages: pages}, source(t, "photo.jpg")
	plain, _ := build(t, a, b)
	a.Text = []ocr.Result{{Words: []ocr.Word{{Text: "NOTE", W: 20, H: 10}}}}
	b.Text = a.Text
	text, _ := build(t, a, b)
	streams := func(pdf []byte) [][]byte {
		ctx := context.Background()
		doc, err := api.ReadContext(ctx, bytes.NewReader(pdf), configuration())
		if err != nil {
			t.Fatal(err)
		}
		if err = doc.EnsurePageCount(); err != nil || doc.PageCount != 2 {
			t.Fatal(err, doc.PageCount)
		}
		var raw [][]byte
		for n := 1; n <= 2; n++ {
			_, _, attrs, err := doc.PageDict(ctx, n, false)
			if err != nil {
				t.Fatal(err)
			}
			images, err := doc.DereferenceDict(attrs.Resources["XObject"])
			if err != nil {
				t.Fatal(err)
			}
			stream, _, err := doc.DereferenceStreamDict(images["Im0"])
			if err != nil || stream == nil {
				t.Fatal("image absente", err)
			}
			raw = append(raw, stream.Raw)
			if n == 1 {
				mask, _, err := doc.DereferenceStreamDict(stream.Dict["SMask"])
				if err != nil || mask == nil {
					t.Fatal("masque absent", err)
				}
				raw = append(raw, mask.Raw)
			}
		}
		return raw
	}
	before, after := streams(plain), streams(text)
	for i, raw := range before {
		if len(raw) == 0 || !bytes.Equal(raw, after[i]) {
			t.Fatal("flux modifié", i)
		}
	}
}

func TestOCRImage(t *testing.T) {
	for _, name := range []string{"scan.png", "photo.jpg"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := source(t, name)
			raw := func(pdf []byte, text bool) []byte {
				doc, err := api.ReadContext(ctx, bytes.NewReader(pdf), configuration())
				if err != nil {
					t.Fatal(err)
				}
				if err = doc.EnsurePageCount(); err != nil {
					t.Fatal(err)
				}
				page, _, attrs, err := doc.PageDict(ctx, 1, false)
				if err != nil {
					t.Fatal(err)
				}
				content, err := doc.PageContent(page, 1)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(content, []byte("3 Tr")) != text || bytes.Contains(content, []byte("<80203F> Tj")) != text {
					t.Fatal("texte invisible ou encodage incorrect")
				}
				images, err := doc.DereferenceDict(attrs.Resources["XObject"])
				if err != nil {
					t.Fatal(err)
				}
				stream, _, err := doc.DereferenceStreamDict(images["Im0"])
				if err != nil || stream == nil || len(stream.Raw) == 0 {
					t.Fatal("flux absent", err)
				}
				return stream.Raw
			}
			plain, _ := build(t, s)
			s.Text = []ocr.Result{{Words: []ocr.Word{{Text: "€ 雪", X: 11, Y: 22, W: 100, H: 20}}}}
			searchable, _ := build(t, s)
			if !bytes.Equal(raw(plain, false), raw(searchable, true)) {
				t.Fatal("flux image modifié")
			}
		})
	}
}

func TestMatriceOCR(t *testing.T) {
	a := source(t, "photo.jpg")
	plain, _ := build(t, a)
	for name, w := range map[string]ocr.Word{
		"long":    {Text: strings.Repeat("X", 4097), W: 50, H: 10},
		"arrondi": {Text: "NOTE", W: 1e-10, H: 10},
		"infini":  {Text: "LOT", W: 1, H: 10, X: math.Inf(1)},
		"extrême": {Text: "LOT", W: 1, H: math.MaxFloat64},
	} {
		if _, err := withText(t.Context(), plain, a.Pages[0], ocr.Result{Words: []ocr.Word{w}}); err == nil {
			t.Errorf("%s accepté", name)
		}
	}
}
