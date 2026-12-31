package pdfout

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"

	"alchidocs/internal/imgload"
	"alchidocs/internal/ocr"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// TextError décrit un refus d’ajout sans exposer le contenu lu dans le bilan.
type TextError string

func (e TextError) Error() string { return string(e) }

// Seule la page créée par ImportImages passe ici. On reprend sa matrice de
// placement, marges comprises. Le flux de l'image reste celui de pdfcpu.
func withText(ctx context.Context, page []byte, p imgload.Page, r ocr.Result) ([]byte, error) {
	doc, err := api.ReadContext(ctx, bytes.NewReader(page), configuration())
	if err != nil {
		return nil, err
	}
	if err = doc.EnsurePageCount(); err != nil {
		return nil, err
	}
	d, _, _, err := doc.PageDict(ctx, 1, false)
	if err != nil {
		return nil, err
	}
	content, err := doc.PageContent(d, 1)
	if err != nil {
		return nil, err
	}
	var w, b, c, h, left, bottom float64
	if _, err = fmt.Sscanf(string(content), "q %f %f %f %f %f %f cm /Im0 Do Q", &w, &b, &c, &h, &left, &bottom); err != nil || w <= 0 || h <= 0 || b != 0 || c != 0 {
		return nil, errors.New("placement de l’image inconnu")
	}
	resources, err := doc.DereferenceDict(d["Resources"])
	if err != nil {
		return nil, err
	}
	resources["Font"] = types.Dict{"OCR": types.Dict{"Type": types.Name("Font"), "Subtype": types.Name("Type1"), "BaseFont": types.Name("Helvetica"), "Encoding": types.Name("WinAnsiEncoding")}}
	var buf bytes.Buffer
	buf.WriteString("q BT /OCR 1 Tf 3 Tr\n")
	if p.Width <= 0 || p.Height <= 0 || !(math.Abs(r.Angle) <= 360) {
		return nil, errors.New("dimensions ou angle invalides")
	}
	sin, cos := math.Sincos(r.Angle * math.Pi / 180)
	sx, sy := w/float64(p.Width), h/float64(p.Height)
	side := 2 * float64(max(p.Width, p.Height))
	for _, word := range r.Words {
		if len(word.Text) > 4096 {
			return nil, TextError("mot de plus de 4 096 octets")
		}
		if !(word.W > 0 && word.H > 0 && max(math.Abs(word.X), math.Abs(word.Y), word.W, word.H) <= side) {
			return nil, TextError("rectangle de texte invalide")
		}
		var encoded []byte
		width := 0
		for _, ch := range word.Text {
			code, _ := ocr.WinAnsi(ch)
			advance, err := font.CharWidth(ctx, "Helvetica", rune(code))
			if err != nil {
				return nil, err
			}
			width += advance
			encoded = append(encoded, code)
		}
		if width <= 0 {
			return nil, errors.New("largeur de texte inconnue")
		}
		// L'origine d'une ligne de base se trouve près du bas du rectangle.
		dx, dy := -word.W/2, .35*word.H
		x := left + (word.X+word.W/2+cos*dx-sin*dy)*sx
		y := bottom + h - (word.Y+word.H/2+sin*dx+cos*dy)*sy
		horizontal := 1000 * word.W / float64(width)
		vertical := word.H / .85
		// Vérifier les valeurs réellement écrites, après arrondi à cinq décimales.
		matrix := [6]float64{horizontal * cos * sx, -horizontal * sin * sy, vertical * sin * sx, vertical * cos * sy, x, y}
		for i, v := range matrix {
			if !(math.Abs(v) <= 1e9) {
				return nil, TextError("placement du texte hors limites")
			}
			matrix[i] = math.RoundToEven(v*1e5) / 1e5
		}
		a, b, c, d := matrix[0], matrix[1], matrix[2], matrix[3]
		if a*d-b*c <= 0 {
			return nil, TextError("matrice de texte dégénérée")
		}
		fmt.Fprintf(&buf, "%.5f %.5f %.5f %.5f %.5f %.5f Tm <%X> Tj\n", a, b, c, d, matrix[4], matrix[5], encoded)
	}
	buf.WriteString("ET Q\n")
	stream, err := doc.NewStreamDictForBuf(buf.Bytes())
	if err != nil {
		return nil, err
	}
	if err = stream.Encode(); err != nil {
		return nil, err
	}
	ref, err := doc.IndRefForNewObject(*stream)
	if err != nil {
		return nil, err
	}
	d["Contents"] = types.Array{*ref, d["Contents"]}
	var out bytes.Buffer
	if err = api.WriteContext(ctx, doc, &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
