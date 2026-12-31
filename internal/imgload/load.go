// Package imgload lit un fichier image et rend des pages prêtes pour le PDF.
package imgload

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"strings"

	"github.com/gen2brain/h265/heic"
	"golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Quality règle la réduction des images.
type Quality int

const (
	Light    Quality = iota // grand côté ramené à 2400 pixels, petit côté à 1350 au moins
	Original                // aucune réduction
)

const (
	maxSide     = 2400
	minSide     = 1350 // une capture d'écran très longue reste lisible
	jpegQuality = 85
)

// MaxPixels est la taille de la plus grande image acceptée : au-delà, décoder
// épuiserait la mémoire.
const MaxPixels = 200_000_000

// maxLength est le plus long côté accepté. Au-delà, réduire l'image prendrait bien plus
// de mémoire que memoryNeed n'en compte : 64 octets par pixel de ce côté.
const maxLength = 65_535

// Le fichier est lu mais dépasse une limite, ou son format n'est pas pris en
// charge.
var (
	ErrTooBig      = errors.New("image trop grande")
	ErrScans       = fmt.Errorf("JPEG de plus de %d balayages", maxScans)
	ErrPages       = fmt.Errorf("TIFF de plus de %d pages", maxTIFFPages)
	ErrTIFFPixels  = errors.New("TIFF trop grand (plus de 2 milliards de pixels au total)")
	ErrUnsupported = errors.New("format non pris en charge")
	ErrBigTIFF     = errors.New("format non pris en charge (BigTIFF)")
)

// Page est une image encodée, prête à être placée dans un PDF.
type Page struct {
	Data          []byte // image encodée
	Format        string // "jpeg" ou "png"
	Width, Height int    // en pixels, orientation appliquée
}

// Supported dit si l'extension (avec le point) est celle d'une image prise en charge.
func Supported(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".jfif", ".png", ".heic", ".heif", ".tif", ".tiff", ".bmp", ".gif", ".webp":
		return true
	}
	return false
}

// Load décode le contenu d'un fichier et rend une Page par page. Le format se
// reconnaît au contenu, pas à l'extension. ErrMemory ne dit rien du fichier. data peut
// être modifié, et une page peut le reprendre.
func Load(data []byte, q Quality) (pages []Page, err error) {
	// Un décodeur qui panique sur un fichier abîmé ne doit pas arrêter le lot.
	defer func() {
		if r := recover(); r != nil {
			pages, err = nil, fmt.Errorf("image illisible : %v", r)
		}
	}()

	if isTIFF(data) {
		return loadTIFF(data, q)
	}

	// Les dimensions se lisent dans l'en-tête, avant de décoder : un manque de
	// mémoire est fatal, recover ne le rattrape pas.
	isHEIC := len(data) >= 8 && string(data[4:8]) == "ftyp" // HEIC, HEIF
	var cfg image.Config
	var format string
	if isHEIC {
		hideMovie(data)
		cfg, err = heic.DecodeConfig(bytes.NewReader(data))
	} else {
		cfg, format, err = image.DecodeConfig(bytes.NewReader(data))
	}
	var img image.Image
	if err == nil {
		if err := checkSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		if format == "jpeg" && tooManyScans(data) {
			return nil, ErrScans
		}
		if err := checkMemory(cfg, format == "jpeg" && progressive(data) || isHEIC && deepHEIC(data)); err != nil {
			return nil, err
		}
		if isHEIC {
			img, err = decodeHEIC(data, cfg)
		} else {
			img, format, err = image.Decode(bytes.NewReader(data))
		}
	}
	if err == nil && format == "webp" {
		fullRange(img)
	}
	if errors.Is(err, image.ErrFormat) {
		return nil, errors.New("format non reconnu")
	}
	if err != nil && (errors.Is(err, bmp.ErrUnsupported) || animatedWebP(data)) {
		return nil, ErrUnsupported
	}
	if err != nil {
		return nil, fmt.Errorf("image illisible : %w", err)
	}

	p, err := toPage(img, img.Bounds().Size(), format, data, q)
	if err != nil {
		return nil, err
	}
	return []Page{p}, nil
}

// animatedWebP lit le bit « animation » d'un en-tête WebP étendu.
func animatedWebP(data []byte) bool {
	return len(data) > 20 && string(data[:4]) == "RIFF" && string(data[8:16]) == "WEBPVP8X" && data[20]&2 != 0
}

// fullRange étire de 0 à 255 les couleurs d'un WebP avec perte, rangées de 16 à 235 (240
// pour la teinte), ce que Go ne sait pas. Sans perte, l'image n'est pas de ce type.
func fullRange(img image.Image) {
	var p *image.YCbCr
	switch img := img.(type) {
	case *image.YCbCr:
		p = img
	case *image.NYCbCrA:
		p = &img.YCbCr
	default:
		return
	}
	var light, tint [256]uint8
	for v := range 256 {
		light[v] = uint8(min(max((v-16)*255+109, 0)/219, 255))
		tint[v] = uint8(min(max((v-128)*255+128*224+112, 0)/224, 255))
	}
	for i, v := range p.Y {
		p.Y[i] = light[v]
	}
	for i := range p.Cb {
		p.Cb[i], p.Cr[i] = tint[p.Cb[i]], tint[p.Cr[i]]
	}
}

// decodeHEIC décode l'image annoncée par cfg, dont les dimensions sont celles
// d'avant la rotation.
func decodeHEIC(data []byte, cfg image.Config) (image.Image, error) {
	img, err := heic.Decode(bytes.NewReader(data), heic.Options{
		AutoRotate: true, // sinon les photos prises debout sortent couchées
		// La taille réelle ne peut pas dépasser l'annoncée, seule contrôlée jusqu'ici. 64 :
		// l'arrondi au bloc de codage.
		FrameSizeLimit: min(MaxPixels, (cfg.Width+64)*(cfg.Height+64)),
		Threads:        1, // le recover de Load ne voit pas les autres goroutines
	})
	if err != nil {
		return nil, err
	}
	if err := checkDecoded(img.Bounds().Size(), image.Pt(cfg.Width, cfg.Height)); err != nil {
		return nil, err
	}
	return img, nil
}

// checkDecoded compare les dimensions décodées à celles annoncées, dans un sens
// ou dans l'autre. Une photo rognée est plus petite ; plus grande, elle aurait
// échappé au contrôle de taille.
func checkDecoded(s, announced image.Point) error {
	w, h := announced.X, announced.Y
	upright, turned := s.X <= w && s.Y <= h, s.X <= h && s.Y <= w
	if s.X <= 0 || s.Y <= 0 || !upright && !turned {
		return fmt.Errorf("%d × %d pixels décodés, %d × %d annoncés", s.X, s.Y, w, h)
	}
	return nil
}

// checkSize refuse les images vides, de plus de MaxPixels pixels, ou dont un côté dépasse
// maxLength.
func checkSize(w, h int) error {
	if w <= 0 || h <= 0 {
		return errors.New("image illisible : dimensions nulles")
	}
	if max(w, h) > maxLength || w > MaxPixels/h { // w*h > MaxPixels, sans débordement
		return fmt.Errorf("%w (%d × %d pixels)", ErrTooBig, w, h)
	}
	return nil
}

// lightSize rend la taille d'une image réduite : grand côté à maxSide, sans que le petit
// passe sous minSide. Il descend plus bas si la réduction prenait trop de mémoire.
func lightSize(w, h int) (sw, sh int) {
	long, short := max(w, h), min(w, h)
	if long <= maxSide {
		return w, h
	}
	if sw, sh = scaled(w, h, maxSide, long); min(sw, sh) >= min(short, minSide) {
		return sw, sh
	}
	if short <= minSide {
		return w, h
	}
	for side := minSide; ; side = side * 3 / 4 {
		if sw, sh = scaled(w, h, side, short); scaleNeed(h, sw, sh) <= maxScale {
			return sw, sh
		}
	}
}

// scaled rend la taille d'une image dont un côté passe de now à side.
func scaled(w, h, side, now int) (sw, sh int) {
	return max(1, (w*side+now/2)/now), max(1, (h*side+now/2)/now)
}

// maxScale est la mémoire que peut prendre un changement de taille.
const maxScale = 3 << 29 // 1,5 Go

// scaleNeed rend la mémoire que prend un changement de taille : l'image rendue, et 32
// octets par point d'une image intermédiaire, aussi large qu'elle et haute comme l'image
// de départ.
func scaleNeed(h, sw, sh int) uint64 { return 32*uint64(sw)*uint64(h) + 4*uint64(sw)*uint64(sh) }

// toPage reprend l'image d'origine quand c'est possible, sinon la réencode en JPEG. Un JPEG
// repris perd ce qu'il cachait ; d'un PNG, pdfcpu ne prend que les points.
// size est la taille à donner à l'image, avant de la réduire.
func toPage(img image.Image, size image.Point, format string, data []byte, q Quality) (Page, error) {
	b := img.Bounds()
	w, h := size.X, size.Y

	orientation := 1
	if format == "jpeg" {
		orientation = exifOrientation(data)
	}

	sw, sh := w, h
	if q == Light {
		sw, sh = lightSize(w, h)
	}
	resized := sw != b.Dx() || sh != b.Dy()

	if !resized && orientation == 1 {
		clean, ok := data, format == "png"
		if format == "jpeg" {
			clean, ok = withoutHiddenData(data)
			ok = ok && announces(clean, img) && img.ColorModel() != color.RGBAModel // pdfcpu ne place pas un JPEG en RVB
		}
		if ok {
			return Page{Data: clean, Format: format, Width: w, Height: h}, nil
		}
	}

	if resized {
		err := checkFree(scaleNeed(b.Dy(), sw, sh))
		for err != nil && q == Light && max(sw, sh) > maxSide { // une image allongée : la réduire davantage
			sw, sh = scaled(w, h, max(maxSide, max(sw, sh)*3/4), max(w, h))
			err = checkFree(scaleNeed(b.Dy(), sw, sh))
		}
		if err != nil {
			return Page{}, err
		}
	}
	canvas := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	if resized {
		draw.CatmullRom.Scale(canvas, canvas.Bounds(), img, b, draw.Over, nil)
	} else {
		draw.Draw(canvas, canvas.Bounds(), img, b.Min, draw.Over)
	}
	canvas = orient(canvas, orientation)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return Page{}, fmt.Errorf("encodage JPEG : %w", err)
	}
	return Page{Data: buf.Bytes(), Format: "jpeg", Width: canvas.Bounds().Dx(), Height: canvas.Bounds().Dy()}, nil
}

// orient applique une orientation EXIF à une image dont l'origine est (0, 0).
func orient(src *image.RGBA, o int) *image.RGBA {
	if o == 1 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch o {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return dst
}
