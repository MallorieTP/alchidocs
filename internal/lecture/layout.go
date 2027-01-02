package lecture

import (
	"math"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Width distingue un trait d'un aplat. Les coordonnées restent celles du PDF.
type Shape struct {
	X, Y, End, EndY, Width float64
	Color, Order           int
	Data                   []byte
	Format                 string
	Path                   []PathPoint
	Band                   bool // bande découpée en biseau
	Stroke                 int
	FillAlpha, StrokeAlpha float64
}

func (c color) rgb() int {
	n := 0
	for _, v := range c {
		n = n*256 + int(math.Round(255*min(1, max(0, v))))
	}
	return n
}

func (a *Drawing) warn(reason string) {
	if !a.layout {
		return
	}
	for _, v := range a.Warnings {
		if v == reason {
			return
		}
	}
	a.Warnings = append(a.Warnings, reason)
}

func (d *document) style(f *face, m types.Dict) {
	desc := d.dict(m["FontDescriptor"])
	for _, o := range []types.Object{m["BaseFont"], desc["FontName"]} {
		name, _ := d.get(o).(types.Name)
		s := strings.ToLower(string(name))
		f.bold = f.bold || strings.Contains(s, "bold") || strings.Contains(s, "black")
		f.italic = f.italic || strings.Contains(s, "italic") || strings.Contains(s, "oblique")
	}
	if o := desc["Flags"]; o != nil {
		flags := int(d.num(o))
		f.bold = f.bold || flags&(1<<18) != 0
		f.italic = f.italic || flags&64 != 0
	}
	if o := desc["ItalicAngle"]; o != nil && d.num(o) != 0 {
		f.italic = true
	}
	if o := desc["FontWeight"]; o != nil && d.num(o) >= 600 {
		f.bold = true
	}
}

func (a *Drawing) picture(img *types.StreamDict, s state, b box) {
	// Certains producteurs arrondissent la découpe au dixième de point.
	full := s.cm.rect([]float64{0, 0, 1, 1})
	if img == nil || s.cm[0] <= 0 || s.cm[3] <= 0 || s.cm[1] != 0 || s.cm[2] != 0 || !a.encloses(s, full) || s.uncertain() || max(b.l-full.l, b.b-full.b, full.r-b.r, full.t-b.t) > .15 {
		a.warn("image non reprise")
		return
	}
	if a.imagesFull || a.imageBytes >= 2<<30 {
		a.warn("budget des images épuisé, image non reprise")
		return
	}
	// Le plafond des flux de texte reste indépendant des pixels temporaires.
	decoded := a.decoded
	a.decoded = 0
	defer func() {
		a.imageBytes += int64(a.decoded)
		a.decoded = decoded
		if v := recover(); v != nil {
			if v == ErrTooBig {
				a.check() // ne pas masquer une limite globale
				if a.imagesFull || a.imageBytes >= 2<<30 {
					a.warn("budget des images épuisé, image non reprise")
				} else {
					a.warn("budget individuel dépassé, image non reprise")
				}
				return
			}
			if v != ErrUnreadable {
				panic(v)
			}
			a.warn("image non reprise")
		}
	}()
	sh := Shape{X: b.l, Y: b.t, End: b.r, EndY: b.b, Order: a.order + 1}
	sh.Data, sh.Format = a.imageData(*img, s)
	a.media += len(sh.Data)
	if a.media > 128<<20 || a.imageBytes+int64(a.decoded) > 2<<30 {
		a.imagesFull = true
		panic(ErrTooBig)
	}
	a.Shapes = append(a.Shapes, sh)
}

// Une police refusée par le tableur ne doit pas faire disparaître les autres lignes.
// Seule une police simple donne encore une frontière certaine entre les codes.
func (a *Drawing) pageFont(o types.Object) (f *face) {
	if !a.layout {
		return a.loadFont(o)
	}
	defer func() {
		if v := recover(); v != nil {
			why, ok := v.(refusal)
			if !ok {
				panic(v)
			}
			m := a.dict(o)
			if a.get(m["Subtype"]) == types.Name("Type0") {
				panic(v)
			}
			a.warn(string(why))
			f = &face{dw: 600, widths: map[int]float64{}}
			if widths := a.array(m["Widths"]); len(widths) > 0 && len(widths) <= 256 && m["FirstChar"] != nil {
				first := int(a.num(m["FirstChar"]))
				for i, n := range widths {
					f.widths[first+i] = a.num(n)
				}
			}
		}
	}()
	f = a.loadFont(o)
	if f.type3 {
		panic(refusal("police Type3 non prise en charge"))
	}
	return f
}

// La luminance tient compte de la sensibilité de l'œil au vert.
func contrast(a, b color) float64 {
	luminance := func(c color) float64 {
		for i, v := range c {
			if v <= .04045 {
				c[i] = v / 12.92
			} else {
				c[i] = math.Pow((v+.055)/1.055, 2.4)
			}
		}
		return .2126*c[0] + .7152*c[1] + .0722*c[2] + .05
	}
	x, y := luminance(a), luminance(b)
	return max(x, y) / min(x, y)
}
