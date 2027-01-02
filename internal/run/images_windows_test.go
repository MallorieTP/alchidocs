package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"alchidocs/internal/rendu"
)

func TestImagesPartielles(t *testing.T) {
	for _, action := range []string{"arrêt", "modification", "incertitude", "écriture"} {
		t.Run(action, func(t *testing.T) {
			in, o := dirs(t)
			src := filepath.Join(in, "atelier.pdf")
			write(t, src, []byte("16"))
			info, err := os.Stat(src)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			old, move := renderImages, rename
			t.Cleanup(func() { renderImages, rename = old, move })
			renderImages = func(ctx context.Context, _ []byte, opts rendu.Options, visit func(int, []byte) error) (r rendu.Result, err error) {
				opts.OnCount(3)
				if err = visit(1, []byte("première")); err != nil {
					t.Fatal(err)
				}
				switch action {
				case "arrêt":
					cancel()
					return r, ctx.Err()
				case "modification":
					write(t, src, []byte("17"))
					if err = os.Chtimes(src, info.ModTime(), info.ModTime()); err != nil || changed(src, info) {
						t.Fatal(err)
					}
				case "incertitude":
					rename = func(a, b string) error { return &moveResidual{src: a, dst: b} }
				case "écriture":
					rename = func(a, b string) error { return os.ErrPermission }
				}
				err = visit(2, []byte("deuxième"))
				if action == "écriture" {
					if err != nil {
						t.Fatal(err)
					}
					rename = move
					return r, visit(3, []byte("troisième"))
				}
				if err == nil {
					t.Fatal("suite non arrêtée")
				}
				return r, err
			}
			res, err := ExportPDF(ctx, PDFOptions{Image: "png", In: o.In, Out: o.Out})
			if errors.Is(err, ErrInterrupted) != (action == "arrêt") || len(res.Files) != 1 || res.ExitCode() != 1 {
				t.Fatal(res, err)
			}
			f := res.Files[0]
			if len(f.Images) == 0 || string(read(t, f.Images[0])) != "première" || len(f.Issues) == 0 {
				t.Fatal(f)
			}
			missing := map[int]string{}
			for _, issue := range f.Issues {
				if issue.Page != 0 {
					if missing[issue.Page] != "" || issue.Reason == "" {
						t.Fatal(f.Issues)
					}
					missing[issue.Page] = issue.Reason
				}
			}
			if missing[1] != "" || missing[2] == "" || (missing[3] == "") != (action == "écriture") {
				t.Fatal(missing)
			}
			if action != "arrêt" && f.Issues[0].Page != 2 || PDFReview(f.Issues[0]) != (action == "incertitude") {
				t.Fatal(f)
			}
			if action == "écriture" {
				if len(f.Images) != 2 || filepath.Base(f.Images[1]) != "atelier-page-003.png" {
					t.Fatal(f)
				}
			} else if len(f.Images) != 1 {
				t.Fatal(f)
			}
		})
	}
}

func TestDelaiImagesSelection(t *testing.T) {
	old := renderImages
	t.Cleanup(func() { renderImages = old })
	limited, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	renderImages = func(ctx context.Context, _ []byte, opts rendu.Options, visit func(int, []byte) error) (rendu.Result, error) {
		opts.OnCount(10)
		opts.OnError(2, rendu.ErrPixels)
		return rendu.Result{Failed: []int{2}}, ctx.Err()
	}
	var f PDFFile
	f.convertImages(t.Context(), limited, Entry{}, "", nil, PDFOptions{Pages: []int{2, 5, 9}, Image: "png"})
	if len(f.Issues) != 4 || f.Issues[0].Page != 2 || f.Issues[0].Reason != rendu.ErrPixels.Error() ||
		f.Issues[1].Page != 0 || f.Issues[2].Page != 5 || f.Issues[3].Page != 9 ||
		f.Issues[2].Reason != slowPDF || f.Issues[3].Reason != slowPDF {
		t.Fatal(f.Issues)
	}
}

func TestImagesSelectionPartiellementInvalide(t *testing.T) {
	old := renderImages
	t.Cleanup(func() { renderImages = old })
	renderImages = func(context.Context, []byte, rendu.Options, func(int, []byte) error) (rendu.Result, error) {
		return rendu.Result{Pages: 3}, rendu.ErrMissing
	}
	var f PDFFile
	f.convertImages(t.Context(), t.Context(), Entry{}, "", nil, PDFOptions{Pages: []int{1, 4}, Image: "png"})
	motifs := map[int]string{}
	for _, issue := range f.Issues {
		motifs[issue.Page] = issue.Reason
	}
	if len(f.Images) != 0 || len(f.Issues) != 3 || motifs[1] != "sélection invalide, aucune image créée" || motifs[4] != rendu.ErrMissing.Error() || motifs[0] == "" {
		t.Fatal(f.Issues)
	}
}
