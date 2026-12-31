package imgload

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"

	enhanced "github.com/hhrutter/tiff"
	"golang.org/x/image/tiff"
)

const (
	maxTIFFPages  = 500
	maxTIFFPixels = 2_000_000_000 // toutes pages réunies

	// Pour enhanced : morceaux d'un TIFF, toutes pages réunies, et balayages d'un morceau en
	// JPEG. Un numériseur ne dépasse pas quelques centaines de morceaux par page, d'un seul
	// balayage.
	maxTIFFBlocks = 100_000
	maxTIFFScans  = 4
)

var errTIFF = errors.New("TIFF abîmé")

// isTIFF reconnaît l'en-tête TIFF (42) ou BigTIFF (43).
func isTIFF(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	switch string(data[:4]) {
	case "II*\x00", "MM\x00*", "II+\x00", "MM\x00+":
		return true
	}
	return false
}

// loadTIFF rend toutes les pages. x/image/tiff ne décode que la première : on
// réécrit dans l'en-tête l'adresse de chaque table avant de décoder.
// data est modifié.
func loadTIFF(data []byte, q Quality) ([]Page, error) {
	var order binary.ByteOrder = binary.LittleEndian
	if data[0] == 'M' {
		order = binary.BigEndian
	}
	offsets, err := tiffPageOffsets(data, order)
	if err != nil {
		return nil, err
	}

	// Toutes les tailles sont contrôlées avant de décoder une seule page.
	configs, total := make([]image.Config, len(offsets)), 0 // taille des pages, points rendus carrés
	for i, off := range offsets {
		t := tiffTable{data, order, off}
		if t.separate() || t.misread() {
			return nil, tiffError(i, ErrUnsupported)
		}
		if t.shared() {
			return nil, tiffError(i, errTIFF)
		}
		order.PutUint32(data[4:8], off)
		cfg, err := tiff.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			cfg, err = enhanced.DecodeConfig(bytes.NewReader(data))
		}
		if err != nil {
			return nil, tiffError(i, err)
		}
		if err := checkSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		if memoryNeed(cfg, false) > MemoryBudget {
			return nil, ErrOverBudget
		}
		configs[i] = t.squared(cfg)
		if total += cfg.Width * cfg.Height; total > maxTIFFPixels {
			return nil, ErrTIFFPixels
		}
	}

	pages, weight := make([]Page, 0, len(offsets)), int64(0)
	for i, off := range offsets {
		if err := checkMemory(configs[i], false); err != nil {
			return nil, err
		}
		order.PutUint32(data[4:8], off)
		t := tiffTable{data, order, off}
		img, err := tiff.Decode(bytes.NewReader(data))
		if err != nil {
			img, err = decodeEnhanced(t, configs[i], len(offsets))
		}
		if err != nil {
			return nil, tiffError(i, err)
		}
		// Les deux décodeurs prennent à l'envers un fax G3 ou G4 qui dit « noir à 0 ».
		if fax := t.value(259, 1); (fax == 3 || fax == 4) && t.value(262, 0) == 1 {
			if grey, ok := img.(*image.Gray); ok {
				for i := range grey.Pix {
					grey.Pix[i] = 255 - grey.Pix[i]
				}
			}
		}
		p, err := toPage(img, image.Pt(configs[i].Width, configs[i].Height), "tiff", data, q)
		if err != nil {
			return nil, err
		}
		if weight += int64(len(p.Data)); weight > DocumentCap {
			return nil, ErrDocumentCap
		}
		pages = append(pages, p)
	}
	return pages, nil
}

func tiffError(page int, err error) error {
	var a tiff.UnsupportedError
	var b enhanced.UnsupportedError
	if errors.As(err, &a) || errors.As(err, &b) {
		err = fmt.Errorf("%w : %w", ErrUnsupported, err)
	}
	return fmt.Errorf("page %d du TIFF illisible : %w", page+1, err)
}

// decodeEnhanced décode une page que x/image/tiff refuse : JPEG, CMJN, fax et LZW de
// Windows. L'en-tête désigne déjà cette page, une parmi pages.
func decodeEnhanced(t tiffTable, cfg image.Config, pages int) (image.Image, error) {
	if err := checkMemory(cfg, true); err != nil { // un JPEG peut être progressif
		return nil, err
	}
	if err := t.checkEnhanced(pages); err != nil {
		return nil, err
	}
	return enhanced.Decode(bytes.NewReader(t.data))
}

// tiffTable est la table d'une page.
type tiffTable struct {
	data  []byte
	order binary.ByteOrder
	off   uint32 // tiffPageOffsets l'a contrôlée
}

// values rend les valeurs entières d'une entrée, nil si elle manque. Si elle en annonce trop,
// ou sort du fichier, seules les premières sont rendues : les décodeurs s'en contentent.
func (t tiffTable) values(tag uint16) []uint32 {
	entries := t.data[t.off+2:]
	for range t.order.Uint16(t.data[t.off:]) {
		e := entries[:12]
		entries = entries[12:]
		if t.order.Uint16(e) != tag {
			continue
		}
		size := map[uint16]uint64{1: 1, 3: 2, 4: 4, 5: 4}[t.order.Uint16(e[2:])]
		n, raw := size*uint64(t.order.Uint32(e[4:])), e[8:]
		if t.order.Uint16(e[2:]) == 5 { // une fraction : deux nombres
			n *= 2
		}
		if n > 4 {
			raw = t.data[min(uint64(t.order.Uint32(e[8:])), uint64(len(t.data))):]
		}
		if n = min(n, uint64(len(raw)), size*(maxTIFFBlocks+1)); size > 0 {
			n -= n % size
		}
		var list []uint32
		for raw = raw[:n]; len(raw) > 0; raw = raw[size:] {
			switch size {
			case 1:
				list = append(list, uint32(raw[0]))
			case 2:
				list = append(list, uint32(t.order.Uint16(raw)))
			case 4:
				list = append(list, t.order.Uint32(raw))
			}
		}
		return list
	}
	return nil
}

// value rend la première valeur d'une entrée, missing si elle manque.
func (t tiffTable) value(tag uint16, missing uint32) uint32 {
	if list := t.values(tag); len(list) > 0 {
		return list[0]
	}
	return missing
}

// squared agrandit une image dont les points ne sont pas carrés, comme ceux d'un fax (204
// par pouce en largeur, 98 en hauteur). Une résolution absurde, ou une image qui
// deviendrait trop grande, est laissée telle quelle.
func (t tiffTable) squared(cfg image.Config) image.Config {
	x, y := t.values(282), t.values(283) // numérateur, dénominateur
	if len(x) != 2 || len(y) != 2 || x[1] == 0 || y[1] == 0 {
		return cfg
	}
	ratio := float64(x[0]) / float64(x[1]) / float64(y[0]) * float64(y[1])
	if !(ratio >= 0.2 && ratio <= 5) { // ou NaN
		return cfg
	}
	square := cfg
	if ratio > 1 {
		square.Height = int(math.Round(float64(cfg.Height) * ratio))
	} else {
		square.Width = int(math.Round(float64(cfg.Width) / ratio))
	}
	if checkSize(square.Width, square.Height) != nil || memoryNeed(square, true) > MemoryBudget ||
		scaleNeed(cfg.Height, square.Width, square.Height) > maxScale {
		return cfg
	}
	return square
}

func (t tiffTable) samples() int { return max(int(t.value(277, 1)), len(t.values(258))) }

// separate dit si les couleurs sont rangées l'une après l'autre : aucun des deux décodeurs
// ne le voit, et l'image serait brouillée.
func (t tiffTable) separate() bool { return t.samples() > 1 && t.value(284, 1) != 1 }

// misread dit si les deux décodeurs brouilleraient l'image. Sans compression, ou en
// PackBits, ils prennent les points pour des différences si l'entrée 317 le dit, ce que les
// autres programmes ignorent, et ils ignorent l'ordre des bits (266).
func (t tiffTable) misread() bool {
	compression := t.value(259, 1)
	return (compression <= 1 || compression == 32773) && (t.value(317, 1) == 2 || t.value(266, 1) == 2)
}

// shared dit si les morceaux de la page, réunis, pèsent bien plus que le fichier : ils
// désignent les mêmes données, que le décodeur relirait des milliers de fois.
func (t tiffTable) shared() bool {
	total := uint64(0)
	for _, n := range append(t.values(279), t.values(325)...) {
		total += uint64(n)
	}
	return total > 10*uint64(len(t.data))
}

// checkEnhanced refuse une page dont enhanced rendrait mal les couleurs sans rien dire, ou
// qui l'occuperait trop longtemps.
func (t tiffTable) checkEnhanced(pages int) error {
	compression, photometric := t.value(259, 1), t.value(262, 0)
	samples := t.samples()
	extra := t.value(338, 0)
	switch {
	case photometric == 2 && (samples == 3 || samples == 4 && (extra == 1 || extra == 2)): // RVB, transparent ou non
	case photometric == 5 && samples == 4 && t.value(332, 1) == 1: // CMJN, pas d'autres encres
	case photometric == 6 && samples == 3: // enhanced contrôle le reste
	case (photometric == 0 || photometric == 1) && samples == 1: // gris
	case photometric == 3 && samples == 1: // palette
	default:
		return ErrUnsupported
	}
	if compression == 2 && photometric == 1 { // Windows et les autres y voient l'inverse l'un de l'autre
		return ErrUnsupported
	}

	offsets, counts := t.values(273), t.values(279)
	if t.value(322, 0) != 0 { // en tuiles, dont une grande partie peut dépasser de l'image
		offsets, counts = t.values(324), t.values(325)
		if uint64(len(offsets)*pages)*uint64(t.value(322, 0)) > maxTIFFPixels/uint64(max(1, t.value(323, 0))) {
			return ErrUnsupported
		}
	}
	if len(offsets) == 0 || len(offsets) != len(counts) || len(offsets)*pages > maxTIFFBlocks {
		return ErrUnsupported
	}
	if compression != 6 && compression != 7 {
		return nil
	}
	want := map[uint32]color.Model{1: color.GrayModel, 2: color.RGBAModel}[photometric]
	if want == nil && photometric != 6 {
		return ErrUnsupported
	}
	for i := range offsets {
		end := uint64(offsets[i]) + uint64(counts[i])
		if end > uint64(len(t.data)) {
			return errTIFF
		}
		block := t.data[offsets[i]:end]
		if scansOver(block, maxTIFFScans) {
			return ErrUnsupported
		}
		// Go lit comme YCbCr un JPEG qui ne dit pas être en RVB, quoi qu'en dise le TIFF.
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(block)); want != nil && (err != nil || cfg.ColorModel != want) {
			return ErrUnsupported
		}
	}
	return nil
}

// tiffPageOffsets suit la chaîne des tables (une par page).
func tiffPageOffsets(data []byte, order binary.ByteOrder) ([]uint32, error) {
	if len(data) < 8 {
		return nil, errTIFF
	}
	if order.Uint16(data[2:]) != 42 { // 43 : isTIFF ne laisse passer que les deux
		return nil, ErrBigTIFF
	}
	var offsets []uint32
	seen := map[uint32]bool{}
	for off := order.Uint32(data[4:]); off != 0; {
		if seen[off] || uint64(off)+2 > uint64(len(data)) {
			return nil, errTIFF
		}
		if len(offsets) == maxTIFFPages {
			return nil, ErrPages
		}
		// Après le nombre d'entrées (2 octets) et les entrées (12 chacune) : la table suivante.
		next := uint64(off) + 2 + 12*uint64(order.Uint16(data[off:]))
		if next+4 > uint64(len(data)) {
			return nil, errTIFF
		}
		seen[off] = true
		offsets = append(offsets, off)
		off = order.Uint32(data[next:])
	}
	if len(offsets) == 0 {
		return nil, errTIFF
	}
	return offsets, nil
}
