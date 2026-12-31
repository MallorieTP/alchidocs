package ocr

import (
	"context"
	"errors"
	"image"
	"runtime"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const sample = "PLAN 4512"

// La mire reste en mémoire. L’auxiliaire reçoit uniquement des pixels.
func Diagnose(ctx context.Context) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("le moteur OCR nécessite Windows")
	}
	mask := image.NewGray(image.Rect(0, 0, 80, 24))
	d := font.Drawer{Dst: mask, Src: image.White, Face: basicfont.Face7x13, Dot: fixed.P(12, 16)}
	d.DrawString(sample)
	src := image.NewGray(image.Rect(0, 0, 400, 120))
	for y := range src.Rect.Dy() {
		for x := range src.Rect.Dx() {
			src.Pix[y*src.Stride+x] = 255 - mask.GrayAt(x/5, y/5).Y
		}
	}
	r, err := exchange(ctx, src)
	if errors.Is(err, Unavailable) {
		return "", errors.New("la langue française de l’OCR est indisponible")
	}
	if err != nil {
		return "", err
	}
	var words []string
	for _, w := range r.Words {
		words = append(words, w.Text)
	}
	got := strings.Join(words, " ")
	if strings.Join(strings.Fields(got), "") != strings.ReplaceAll(sample, " ", "") {
		return got, errors.New("le texte lu ne correspond pas à « " + sample + " »")
	}
	return got, nil
}
