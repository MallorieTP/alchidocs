package ocr

import (
	"image"
	"math"
	"unicode"

	"golang.org/x/text/encoding/charmap"
)

// Uniquement pour la comparaison du banc, fixé à la compilation de son témoin.
var baseline string

type quality struct{ words, characters, graphics int }

func (q quality) betterThan(other quality) bool {
	if q.words != other.words {
		return q.words > other.words
	}
	if q.characters != other.characters {
		return q.characters > other.characters
	}
	return q.graphics > other.graphics
}

// WinAnsi donne le caractère écrit dans le PDF et indique si la conversion est fidèle.
func WinAnsi(ch rune) (byte, bool) {
	code, ok := charmap.Windows1252.EncodeRune(ch)
	if !ok || code < 32 || code == 127 {
		return '?', false
	}
	return code, true
}

func score(r Result) quality {
	var q quality
	for _, w := range r.Words {
		letters := 0
		for _, c := range w.Text {
			if _, ok := WinAnsi(c); !ok {
				continue
			}
			if unicode.IsLetter(c) || unicode.IsDigit(c) {
				letters++
			}
			if unicode.IsGraphic(c) && !unicode.IsSpace(c) {
				q.graphics++
			}
		}
		q.characters += letters
		if letters >= 2 {
			q.words++
		}
	}
	return q
}

// Les centres sont ramenés dans l'image initiale. Les côtés restent
// mesurés le long et en travers de la ligne, dont Angle donne le sens horaire.
func restore(r Result, w, h int, view *image.Gray, turn, scale float64) Result {
	r.Angle += turn
	s, c := math.Sincos(r.Angle * math.Pi / 180)
	for i, b := range r.Words {
		x := (b.X + b.W/2 - float64(view.Rect.Dx())/2) / scale
		y := (b.Y + b.H/2 - float64(view.Rect.Dy())/2) / scale
		b.W /= scale
		b.H /= scale
		b.X = float64(w)/2 + c*x - s*y - b.W/2
		b.Y = float64(h)/2 + s*x + c*y - b.H/2
		r.Words[i] = b
	}
	return r
}

// Lecture inverse autour du centre. Le fond blanc évite une bordure noire.
func rotate(src *image.Gray, turn, scale float64) *image.Gray {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if turn == 0 && scale == 1 {
		return src
	}
	a, b := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	if turn == 90 || turn == 270 {
		a, b = b, a
	}
	dst := image.NewGray(image.Rect(0, 0, a, b))
	small := turn != 0 && math.Abs(turn) <= 10
	s, c := math.Sincos(turn * math.Pi / 180)
	for j := 0; j < b; j++ {
		y := (float64(j) + .5 - float64(b)/2) / scale
		for i := 0; i < a; i++ {
			x := (float64(i) + .5 - float64(a)/2) / scale
			u, v := c*x-s*y+float64(w)/2, s*x+c*y+float64(h)/2
			p := byte(255)
			if u >= 0 && v >= 0 && u < float64(w) && v < float64(h) {
				p = src.Pix[int(v)*src.Stride+int(u)]
				// Sur un faible angle, interpoler les quatre voisins pour éviter
				// de créer des marches dans les lettres fines.
				if small && u >= .5 && v >= .5 && u < float64(w)-.5 && v < float64(h)-.5 {
					x, y := u-.5, v-.5
					i := int(y)*src.Stride + int(x)
					dx, dy := x-float64(int(x)), y-float64(int(y))
					top := (1-dx)*float64(src.Pix[i]) + dx*float64(src.Pix[i+1])
					i += src.Stride
					bottom := (1-dx)*float64(src.Pix[i]) + dx*float64(src.Pix[i+1])
					p = byte((1-dy)*top + dy*bottom + .5)
				}
			}
			dst.Pix[j*a+i] = p
		}
	}
	return dst
}

// Renforcer uniquement les niveaux de gris transmis au moteur.
func enhance(src *image.Gray) *image.Gray {
	low, high, edge := 255, 0, 0
	for i, v := range src.Pix {
		low = min(low, int(v))
		high = max(high, int(v))
		if i%src.Stride != 0 && edge < 80 {
			edge = max(edge, int(v)-int(src.Pix[i-1]), int(src.Pix[i-1])-int(v))
		}
		if edge >= 80 && high-low >= 128 {
			return src
		}
	}
	if span := high - low; span >= 16 && span < 128 {
		for i, v := range src.Pix {
			src.Pix[i] = byte((int(v) - low) * 255 / span)
		}
	} else if edge > 0 && edge < 80 && span >= 128 && len(src.Pix) <= 16_000_000 {
		// Les contours sont diffus. Renforcer les écarts à la moyenne
		// des quatre voisins éloignés, avec au plus 16 Mo supplémentaires.
		dst := image.NewGray(src.Rect)
		copy(dst.Pix, src.Pix)
		const d = 5
		k := src.Stride * d
		for y := d; y < src.Rect.Dy()-d; y++ {
			for x := d; x < src.Rect.Dx()-d; x++ {
				i := y*src.Stride + x
				avg := (int(src.Pix[i-d]) + int(src.Pix[i+d]) + int(src.Pix[i-k]) + int(src.Pix[i+k])) / 4
				dst.Pix[i] = byte(max(0, min(255, 3*int(src.Pix[i])-2*avg)))
			}
		}
		return dst
	}
	return src
}

func prepare(src *image.Gray, limit int, read func(*image.Gray) Result) Result {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	scale := min(1, float64(limit)/float64(max(w, h)))
	if baseline == "" {
		src = enhance(src)
	}
	var best Result
	bestScore := quality{words: -1}
	for _, turn := range []float64{0, 90, 180, 270} {
		view := rotate(src, turn, scale)
		r := read(view)
		initial := score(r)
		poor := initial.words < 6 || 2*initial.words < len(r.Words)
		// Windows décrit les boîtes avant rotation autour du centre.
		angle := r.Angle
		if math.Abs(angle) >= .5 && math.Abs(angle) <= 10 {
			upright := rotate(view, angle, 1)
			corrected := read(upright)
			if improved := score(corrected); improved.betterThan(initial) {
				initial = improved
				r = corrected
				r.Angle += angle
			}
		}
		if initial.betterThan(bestScore) {
			bestScore = initial
			best = restore(r, w, h, view, turn, scale)
		}
		if turn == 0 && !poor {
			break
		}
	}
	return best
}
