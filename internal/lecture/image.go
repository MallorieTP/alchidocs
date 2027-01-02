package lecture

import (
	"bytes"
	"image"
	stdcolor "image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Sans gestion colorimétrique, le nombre de composantes détermine l'espace usuel.
// Une palette, elle, est indexée avant toute conversion vers le RVB.
func (d *document) components(o types.Object) int {
	if a := d.array(o); len(a) > 0 {
		o = a[0]
		if d.get(o) == types.Name("ICCBased") && len(a) == 2 {
			if profile, ok := d.get(a[1]).(types.StreamDict); ok {
				switch n := d.num(profile.Dict["N"]); n {
				case 1, 3, 4:
					return int(n)
				}
			}
		}
	}
	switch d.get(o) {
	case types.Name("G"), types.Name("DeviceGray"), types.Name("CalGray"):
		return 1
	case types.Name("RGB"), types.Name("DeviceRGB"), types.Name("CalRGB"):
		return 3
	case types.Name("CMYK"), types.Name("DeviceCMYK"):
		return 4
	}
	return 0
}

func (d *document) palette(cs types.Array) []stdcolor.NRGBA {
	n := d.components(cs[1])
	hi := d.num(cs[2])
	if n == 0 || hi < 0 || hi > 255 || math.Trunc(hi) != hi {
		panic(ErrUnreadable)
	}
	var data []byte
	var err error
	switch v := d.get(cs[3]).(type) {
	case types.StreamDict:
		data = d.stream(v)
	case types.HexLiteral:
		if len(v) <= 2048 {
			data, err = v.Bytes()
		}
	case types.StringLiteral:
		if len(v) <= 4096 {
			data, err = types.Unescape(string(v))
		}
	}
	if err != nil || len(data) != n*(int(hi)+1) {
		panic(ErrUnreadable)
	}
	table := make([]stdcolor.NRGBA, len(data)/n)
	for i := range table {
		table[i] = rgb(data[i*n:][:n])
	}
	return table
}

func rgb(v []byte) stdcolor.NRGBA {
	if len(v) == 1 {
		return stdcolor.NRGBA{v[0], v[0], v[0], 255}
	}
	if len(v) == 4 {
		r, g, b := stdcolor.CMYKToRGB(v[0], v[1], v[2], v[3])
		return stdcolor.NRGBA{r, g, b, 255}
	}
	return stdcolor.NRGBA{v[0], v[1], v[2], 255}
}

type raster struct {
	w, h, n, bits, stride int
	stencil               bool
	palette               []stdcolor.NRGBA
	decode, key           []float64
	data                  []byte
	jpg                   image.Image
	directJPEG            bool
}

func (d *document) imageSize(m types.Dict, measure bool) (w, h, n, bits int, stencil bool) {
	// En lecture brute, une dimension ou une profondeur inconnue
	// impose la recherche d'une fin isolée. Aucun pixel n'est alors décodé.
	if measure {
		defer func() {
			if v := recover(); v != nil {
				if v != ErrUnreadable && v != ErrTooBig {
					panic(v)
				}
				n = 0
			}
		}()
	}
	width, height := d.num(m["Width"]), d.num(m["Height"])
	if math.Trunc(width) != width || math.Trunc(height) != height {
		panic(ErrUnreadable)
	}
	w, h = int(width), int(height)
	if w <= 0 || h <= 0 || w > 1e9 || h > 1e9 {
		panic(ErrTooBig)
	}
	if d.get(m["ImageMask"]) == types.Boolean(true) {
		if m["BitsPerComponent"] != nil && d.num(m["BitsPerComponent"]) != 1 {
			panic(ErrUnreadable)
		}
		return w, h, 1, 1, true
	}
	n = d.components(m["ColorSpace"])
	// Mesurer un ton direct ne suffit pas pour reproduire sa couleur.
	if cs := d.array(m["ColorSpace"]); len(cs) > 0 {
		switch d.get(cs[0]) {
		case types.Name("Indexed"), types.Name("I"):
			if len(cs) == 4 {
				n = 1
			}
		case types.Name("Separation"):
			if measure {
				n = 1
			}
		case types.Name("DeviceN"):
			if measure && len(cs) > 1 {
				n = len(d.array(cs[1]))
			}
		}
	}
	if n == 0 {
		panic(ErrUnreadable)
	}
	switch v := d.num(m["BitsPerComponent"]); v {
	case 1, 2, 4, 8, 16:
		bits = int(v)
	default:
		panic(ErrUnreadable)
	}
	return
}

func (d *document) raster(img types.StreamDict, keepJPEG bool) raster {
	m := img.Dict
	w, h, n, bits, stencil := d.imageSize(m, false)
	filters := img.FilterPipeline
	jpg := len(filters) > 0 && filters[len(filters)-1].Name == "DCTDecode"
	large := w > 32000 || h > 32000 || w > 16_000_000/h
	if large && (!keepJPEG || !jpg || n != 1 && n != 3 || m["Decode"] != nil || w > 65535 || h > 65535 || w > maxImagePixels/h) {
		panic(ErrTooBig)
	}
	// Cinquante pages à 300 ppp tiennent dans ce budget cumulé.
	d.pixels += w * h
	if d.pixels > maxImagePixels {
		d.imagesFull = true
		panic(ErrTooBig)
	}
	r := raster{w: w, h: h, n: n, bits: bits, stencil: stencil, stride: (w*n*bits + 7) / 8}
	if cs := d.array(m["ColorSpace"]); len(cs) == 4 && !stencil {
		r.palette = d.palette(cs)
	}
	if m["Decode"] != nil {
		r.decode = d.nums(m["Decode"], 2*n)
	}
	if _, ok := d.get(m["Mask"]).(types.Array); ok && (m["SMask"] == nil || d.get(m["SMask"]) == types.Name("None")) {
		r.key = d.nums(m["Mask"], 2*n)
		for i, v := range r.key {
			if v != math.Trunc(v) || v < 0 || v >= float64(int(1<<bits)) || i%2 == 1 && v < r.key[i-1] {
				panic(ErrUnreadable)
			}
		}
	}

	// pdfcpu décompresse les enveloppes. Le dernier filtre JPEG reste à Go.
	if len(filters) > 8 {
		panic(ErrTooBig)
	}
	if jpg {
		img.FilterPipeline = filters[:len(filters)-1]
	}
	for _, f := range img.FilterPipeline {
		switch f.Name {
		case "FlateDecode", "ASCII85Decode", "ASCIIHexDecode", "RunLengthDecode", "LZWDecode":
		default:
			panic(ErrUnreadable)
		}
	}
	img.Content = nil
	r.data = d.stream(img)
	if !jpg {
		if len(r.data) != r.stride*h {
			panic(ErrUnreadable)
		}
		return r
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(r.data))
	if err != nil || cfg.Width != w || cfg.Height != h || bits != 8 || r.palette != nil {
		panic(ErrUnreadable)
	}
	if keepJPEG && r.decode == nil && r.key == nil && (n == 1 && cfg.ColorModel == stdcolor.GrayModel || n == 3 && (cfg.ColorModel == stdcolor.YCbCrModel || cfg.ColorModel == stdcolor.RGBAModel)) {
		// Vérifier aussi la fin du flux avant de reprendre les octets tels quels.
		jpegMarkers(r.data)
		r.directJPEG = true
		return r
	}
	if large {
		panic(ErrTooBig)
	}
	var src io.Reader = bytes.NewReader(r.data)
	if n == 4 {
		_, adobe := jpegMarkers(r.data)
		if !adobe {
			// Le lecteur Go exige APP14 pour quatre composantes. Lui indiquer
			// le CMJN direct sans recopier l'image, puis annuler son inversion.
			const header = "\xff\xd8\xff\xee\x00\x0eAdobe\x00\x64\x00\x00\x00\x00\x00"
			src = io.MultiReader(strings.NewReader(header), bytes.NewReader(r.data[2:]))
		} else if r.decode == nil {
			r.decode = []float64{1, 0, 1, 0, 1, 0, 1, 0}
		}
	}
	r.jpg, err = jpeg.Decode(src)
	if err != nil {
		panic(ErrUnreadable)
	}
	channels := 3
	switch r.jpg.(type) {
	case *image.Gray:
		channels = 1
	case *image.CMYK:
		channels = 4
	}
	if channels != n {
		panic(ErrUnreadable)
	}
	return r
}

// Une ligne PDF reprend à l'octet suivant, même si le dernier échantillon est incomplet.
func (r *raster) samples(x, y int) [4]int {
	var values [4]int
	if r.jpg != nil {
		switch im := r.jpg.(type) {
		case *image.Gray:
			values[0] = int(im.GrayAt(x, y).Y)
		case *image.CMYK:
			c := im.CMYKAt(x, y)
			values = [4]int{int(c.C), int(c.M), int(c.Y), int(c.K)}
			// Go a déjà inversé le CMJN Adobe. Decode porte sur les valeurs du flux.
			for i := range values {
				values[i] = 255 - values[i]
			}
		default:
			c := stdcolor.NRGBAModel.Convert(r.jpg.At(x, y)).(stdcolor.NRGBA)
			values = [4]int{int(c.R), int(c.G), int(c.B)}
		}
		return values
	}
	for i := range r.n {
		bit := (x*r.n + i) * r.bits
		pos := y*r.stride + bit/8
		if r.bits == 16 {
			values[i] = int(r.data[pos])<<8 | int(r.data[pos+1])
		} else {
			values[i] = int(r.data[pos]) >> (8 - r.bits - bit%8) & ((1 << r.bits) - 1)
		}
	}
	return values
}

func (r *raster) pixel(x, y int, ink int) stdcolor.NRGBA {
	raw := r.samples(x, y)
	match := r.key != nil
	var v [4]byte
	for i := range r.n {
		sample := float64(raw[i])
		match = match && sample >= r.key[2*i] && sample <= r.key[2*i+1]
		if r.decode != nil || r.palette == nil {
			sample /= float64(int(1<<r.bits) - 1)
			if r.decode != nil {
				lo, hi := r.decode[2*i], r.decode[2*i+1]
				sample = lo + sample*(hi-lo)
			}
		}
		if r.palette != nil {
			if match {
				return stdcolor.NRGBA{}
			}
			return r.palette[int(math.Round(max(0, min(float64(len(r.palette)-1), sample))))]
		}
		v[i] = byte(math.Round(255 * min(1, max(0, sample))))
	}
	if match {
		return stdcolor.NRGBA{}
	}
	if r.stencil {
		return stdcolor.NRGBA{byte(ink >> 16), byte(ink >> 8), byte(ink), 255 - v[0]}
	}
	return rgb(v[:r.n])
}

func (d *document) imageData(img types.StreamDict, s state) ([]byte, string) {
	m := s.cm
	direct := m[0] > 0 && m[3] > 0 && img.Dict["Mask"] == nil && img.Dict["SMask"] == nil && s.alpha[0] == 1
	r := d.raster(img, direct)
	if r.directJPEG {
		return r.data, "jpg"
	}
	if r.stencil && s.fill == unknown {
		panic(ErrUnreadable)
	}
	ink := s.fill.rgb()
	soft := d.get(img.Dict["SMask"])
	if soft == types.Name("None") {
		soft = nil
	}
	mask := soft
	if mask == nil && r.key == nil {
		mask = d.get(img.Dict["Mask"])
	}
	var alpha raster
	if mask != nil {
		stream, ok := mask.(types.StreamDict)
		if !ok || stream.Dict["Matte"] != nil || stream.Dict["Mask"] != nil || stream.Dict["SMask"] != nil {
			panic(ErrUnreadable)
		}
		alpha = d.raster(stream, false)
		if alpha.n != 1 || alpha.palette != nil || alpha.stencil != (soft == nil) {
			panic(ErrUnreadable)
		}
	}
	// Les lignes de pixels descendent, l'axe vertical du PDF monte.
	swap := m[0] == 0
	w, h := r.w, r.h
	if swap {
		w, h = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range r.h {
		d.check()
		for x := range r.w {
			c := r.pixel(x, y, ink)
			if mask != nil {
				m := alpha.pixel((2*x+1)*alpha.w/(2*r.w), (2*y+1)*alpha.h/(2*r.h), 0)
				if soft != nil {
					c.A = m.R
				} else {
					c.A = m.A
				}
			}
			c.A = byte(math.Round(float64(c.A) * min(1, s.alpha[0])))
			u, v := x, y
			if swap {
				u, v = y, x
			}
			if m[0] < 0 || m[2] > 0 {
				u = w - 1 - u
			}
			if m[3] < 0 || m[1] > 0 {
				v = h - 1 - v
			}
			out.SetNRGBA(u, v, c)
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, out) != nil {
		panic(ErrUnreadable)
	}
	return buf.Bytes(), "png"
}

// Sauter les segments de taille connue pour ne pas confondre
// la fin d'une miniature JPEG avec celle de l'image en ligne.
func jpegMarkers(data []byte) (length int, adobe bool) {
	for i := 0; i < len(data); {
		k := bytes.IndexByte(data[i:], 255)
		if k < 0 {
			break
		}
		i += k + 1
		for i < len(data) && data[i] == 255 {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++
		if marker == 0xd9 {
			return i, adobe
		}
		if marker == 0 || marker >= 0xd0 && marker <= 0xd8 {
			continue
		}
		if i+2 > len(data) {
			break
		}
		n := int(data[i])<<8 | int(data[i+1])
		if n < 2 || n > len(data)-i {
			break
		}
		if marker == 0xee && n >= 14 && string(data[i+2:i+7]) == "Adobe" {
			adobe = true
		}
		i += n
	}
	panic(ErrUnreadable)
}
