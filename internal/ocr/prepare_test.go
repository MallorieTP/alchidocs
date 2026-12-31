package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"runtime"
	"testing"
	"time"

	"alchidocs/internal/imgload"
)

func TestPreparationAnnulee(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := new(Batch).Read(ctx, imgload.Page{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("préparation lancée malgré l'arrêt : %v", err)
	}
}

// Le premier pixel est lu pendant le délai. La bande suivante ne doit jamais commencer.
type slowImage struct {
	image.Image
	started bool
	rows    int
}

func (s *slowImage) At(x, y int) color.Color {
	if !s.started {
		s.started = true
		time.Sleep(200 * time.Millisecond)
	}
	s.rows = y + 1
	return color.White
}
func TestPreparationLente(t *testing.T) {
	src := &slowImage{Image: image.NewGray(image.Rect(0, 0, 10, 256))}
	magic := fmt.Sprintf("ESSAILENT%p", src)
	image.RegisterFormat("essai lent", magic, func(io.Reader) (image.Image, error) { return src, nil }, nil)
	_, err := new(Batch).read(t.Context(), imgload.Page{Data: []byte(magic), Width: 10, Height: 256}, 100*time.Millisecond)
	if !src.started || src.rows != 64 || err == nil || err.Error() != "délai de préparation dépassé" {
		t.Fatalf("Lignes traitées %d, erreur %v", src.rows, err)
	}
}

func TestContrasteEtNettete(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 20, 20))
	for i := range g.Pix {
		g.Pix[i] = 180
	}
	g.Pix[1] = 140
	out := enhance(g)
	if out.Pix[0] != 255 || out.Pix[1] != 0 {
		t.Fatal("contraste inchangé")
	}
	for i := range g.Pix {
		g.Pix[i] = byte(10 * (i % 20))
	}
	g.Pix[210] = 120
	out = enhance(g)
	if out.Pix[210] != 160 || out.Pix[0] != 0 || out.Pix[219] != 190 {
		t.Fatal("netteté ou bord incorrect")
	}
	for i := range g.Pix {
		g.Pix[i] = 255
	}
	g.Pix[1] = 245
	if enhance(g).Pix[1] != 245 {
		t.Fatal("bruit amplifié sur page presque blanche")
	}
	g.Pix[1] = 0
	if enhance(g) != g {
		t.Fatal("scan net retraité")
	}
}

func TestOrientation(t *testing.T) {
	for i := range 4 {
		src := image.NewGray(image.Rect(0, 0, 12000, 60))
		calls := 0
		r := prepare(src, 6000, func(p *image.Gray) Result {
			if max(p.Rect.Dx(), p.Rect.Dy()) != 6000 {
				t.Fatal(p.Rect)
			}
			calls++
			if calls != i+1 {
				return Result{Words: []Word{{Text: "!"}}}
			}
			return Result{Words: []Word{{"NOTE", float64(p.Rect.Dx())/2 + 5, float64(p.Rect.Dy())/2 - 5, 10, 10}}}
		})
		w := r.Words[0]
		if r.Angle != float64(i*90) || calls != 4 || w.W != 20 || w.H != 20 || math.Round(w.X+10) != []float64{6020, 6000, 5980, 6000}[i] || math.Round(w.Y+10) != []float64{30, 50, 30, 10}[i] {
			t.Fatal(i, r)
		}
	}
}
func TestChiffresIsoles(t *testing.T) {
	for _, angle := range []float64{0, 3} {
		n := 0
		r := prepare(image.NewGray(image.Rect(0, 0, 100, 100)), 100, func(*image.Gray) Result {
			n++
			switch n {
			case 1:
				return Result{Angle: angle}
			case 2:
				return Result{Words: []Word{{Text: "1", W: 10, H: 10}, {Text: "2", W: 10, H: 10}, {Text: "3", W: 10, H: 10}}}
			default:
				return Result{Words: []Word{{Text: "4", W: 10, H: 10}, {Text: "!!!!!", W: 10, H: 10}}}
			}
		})
		want := angle
		if want == 0 {
			want = 90
		}
		if len(r.Words) != 3 || r.Angle != want {
			t.Errorf("Chiffres perdus à %v degrés : %+v", angle, r)
		}
	}
}

func TestRedressement(t *testing.T) {
	n := 0
	r := prepare(image.NewGray(image.Rect(0, 0, 100, 100)), 100, func(*image.Gray) Result {
		n++
		if n == 1 {
			return Result{Angle: 3}
		}
		if n == 2 {
			return Result{Words: []Word{{"NOTE", 45, 45, 10, 10}}}
		}
		return Result{}
	})
	if n != 5 || r.Angle != 3 || r.Words[0].X != 45 {
		t.Fatal(n, r)
	}
}
func TestProtocole(t *testing.T) {
	for _, in := range [][]byte{{1}, {1, 0, 0, 0, 0, 0, 0, 0}, {1, 0, 0, 0, 1, 0, 0, 0}, {255, 255, 255, 255, 255, 255, 255, 255}} {
		if serveRequest(bytes.NewReader(in), io.Discard, imgload.MemoryCap) == nil {
			t.Fatal(in)
		}
	}
	if runtime.GOOS != "windows" && !errors.Is(Check(context.Background()), Unavailable) {
		t.Fatal("lecture acceptée hors Windows")
	}
	var r reply
	if _, err := io.Copy(&r, bytes.NewReader(make([]byte, maxReply+1))); err == nil {
		t.Fatal("réponse excessive")
	}
}

func TestOrientationConservable(t *testing.T) {
	n := 0
	r := prepare(image.NewGray(image.Rect(0, 0, 100, 100)), 100, func(*image.Gray) Result {
		n++
		text := "東京"
		if n == 2 {
			text = "7"
		}
		return Result{Words: []Word{{Text: text, W: 10, H: 10}}}
	})
	if r.Angle != 90 || r.Words[0].Text != "7" {
		t.Fatal(r)
	}
}

func TestOrientationSymboles(t *testing.T) {
	for _, symbol := range []string{"€", "%"} {
		views := []string{"東京", symbol, "  ", "東"}
		r := prepare(image.NewGray(image.Rect(0, 0, 100, 100)), 100, func(*image.Gray) Result {
			text := views[0]
			views = views[1:]
			return Result{Words: []Word{{Text: text, W: 10, H: 10}}}
		})
		if r.Angle != 90 || r.Words[0].Text != symbol {
			t.Errorf("%s perdu : %v", symbol, r)
		}
	}
}
