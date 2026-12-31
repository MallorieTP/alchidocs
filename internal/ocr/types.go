// Package ocr isole la lecture du texte de la conversion des images.
package ocr

import "errors"

var Unavailable = errors.New("Reconnaissance de texte en français indisponible sur ce poste")

type Word struct {
	Text       string
	X, Y, W, H float64
}
type Result struct {
	Words []Word
	Angle float64
}
