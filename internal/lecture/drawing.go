package lecture

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

type point struct{ x, y float64 }
type box struct{ l, b, r, t float64 }

func bounds(a, b point) box { return box{min(a.x, b.x), min(a.y, b.y), max(a.x, b.x), max(a.y, b.y)} }
func (b box) cut(c box) box { return box{max(b.l, c.l), max(b.b, c.b), min(b.r, c.r), min(b.t, c.t)} }
func (b box) empty() bool   { return b.l >= b.r || b.b >= b.t }
func (b box) area() float64 { return max(0, b.r-b.l) * max(0, b.t-b.b) }

type matrix [6]float64

var unit = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) at(x, y float64) point {
	p := point{m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]}
	if !(math.Abs(p.x) < 1e10 && math.Abs(p.y) < 1e10) {
		panic(ErrTooBig)
	}
	return p
}

func (m matrix) mul(a matrix) matrix {
	p := m.at(a[4], a[5])
	return matrix{m[0]*a[0] + m[2]*a[1], m[1]*a[0] + m[3]*a[1], m[0]*a[2] + m[2]*a[3], m[1]*a[2] + m[3]*a[3], p.x, p.y}
}

func (m matrix) move(x, y float64) matrix { return m.mul(matrix{1, 0, 0, 1, x, y}) }
func (m matrix) rect(a []float64) box {
	p, q, r, s := m.at(a[0], a[1]), m.at(a[2], a[3]), m.at(a[0], a[3]), m.at(a[2], a[1])
	return box{min(p.x, q.x, r.x, s.x), min(p.y, q.y, r.y, s.y), max(p.x, q.x, r.x, s.x), max(p.y, q.y, r.y, s.y)}
}

type color [3]float64

// unknown : une encre qu'on ne sait pas comparer à une autre.
var unknown = color{-1}

type state struct {
	cm                                        matrix
	clip                                      box
	fill, stroke                              color
	width, size, scale, leading, rise, tc, tw float64
	mode                                      int
	font                                      *face
	hide                                      bool
	// La découpe n'est pas un rectangle : clip n'en est que l'enveloppe.
	rough                        bool
	boundary                     *boundary
	bevel                        []edge
	mask, blend, textMask, group bool
	// Espace de couleur courant, et opacité, du remplissage puis du trait.
	space [2]string
	alpha [2]float64
}

type edge struct {
	a, b  point
	width float64
	order int
}

type fillBox struct {
	box
	ink   color
	order int
	rough bool // seule l’enveloppe est connue
	alpha float64
}

type letter struct {
	bold, italic bool
	twoInks      bool
	underline    bool
	contour      color
	a, b, up     point
	h, em, rise  float64
	spacing      float64
	run          int
	text         string
	bad          bool
	spaced       bool
	spaces       int
	spaceAfter   bool
	follows      bool
	font         *face
	fontName     string
	url          string
	bullet       bool
	ink          color
	order        int
}

type Drawing struct {
	Width, Height float64
	Reason        string
	Warnings      []string
	Shapes        []Shape
	links         []link
	clipped       []Shape
	*document
	page           box
	edges          []edge
	fills          []fillBox
	letters        []letter
	runLengths     []int
	hasImage, Scan bool
	NeedsRender    bool
	zones          []zone
	gridAxes       matrix
	Curves         []Segment // enveloppes des courbes tracées, dans le repère des grilles
	order          int
}

type refusal string

const Unsupported = "dessin de page non pris en charge"

func (d *document) readPage(p page) (out *Drawing) {
	defer func() {
		if v := recover(); v != nil {
			if why, ok := v.(refusal); ok {
				out.letters = nil
				out.Shapes = nil
				out.Reason = string(why)
			} else {
				panic(v)
			}
		}
	}()
	m := unit
	switch (p.rotation%360 + 360) % 360 {
	case 0:
	case 90:
		m = matrix{0, -1, 1, 0}
	case 180:
		m = matrix{-1, 0, 0, -1}
	case 270:
		m = matrix{0, 1, -1, 0}
	default:
		panic(ErrUnreadable)
	}
	m = m.mul(matrix{p.userUnit, 0, 0, p.userUnit})
	clip := m.rect(d.nums(p.media, 4))
	if p.crop != nil {
		clip = clip.cut(m.rect(d.nums(p.crop, 4)))
	}
	if clip.empty() {
		panic(ErrUnreadable)
	}

	m[4] -= clip.l
	m[5] -= clip.b
	clip = box{0, 0, clip.r - clip.l, clip.t - clip.b}
	a := &Drawing{document: d, page: clip, Width: clip.r, Height: clip.t}
	out = a
	var buf []byte
	if list, ok := d.get(p.contents).(types.Array); ok {
		for _, o := range list {
			buf = append(buf, d.stream(d.get(o).(types.StreamDict))...)
			buf = append(buf, '\n')
		}
	} else if p.contents != nil {
		buf = d.stream(d.get(p.contents).(types.StreamDict))
	}
	initial := state{cm: m, clip: clip, scale: 1, width: 1, space: [2]string{"1", "1"}, alpha: [2]float64{1, 1}}
	before := d.chars
	a.run(buf, p.res, initial, 0)
	if list := d.get(p.annots); list != nil {
		for _, o := range list.(types.Array) {
			d.work++
			d.check()
			a.annotation(o, p.res, initial)
		}
	}
	// Même un texte invisible interdit de remplacer la page par son rendu.
	a.NeedsRender = a.NeedsRender && d.chars == before
	a.Scan = a.Scan && !a.layout
	a.contrastingEdges()
	a.letters = a.visible()
	if a.layout {
		a.bullets()
		a.matchLinks()
		a.underlines()
	}
	if a.layout && a.hasImage && len(a.letters) == 0 {
		a.warn(Scan)
	}
	// Les zones doivent rester dans le même repère à chaque projection.
	a.gridAxes = a.axes()
	for i, c := range a.Curves {
		b := a.gridAxes.rect([]float64{c.X, c.Y, c.End, c.EndY})
		a.Curves[i] = Segment{X: b.l, Y: b.b, End: b.r, EndY: b.t}
	}
	for i, z := range a.zones {
		a.zones[i].possibleBackground = z.possibleBackground && a.gridAxes.axisAligned()
		a.zones[i].box = a.gridAxes.rect([]float64{z.l, z.b, z.r, z.t})
	}
	return a
}

// Tj et les fragments de TJ prolongent la même suite jusqu'au repositionnement.
type textRun struct {
	id     int
	spaced bool
	spaces int
	end    point
}

func (b *box) include(r box) {
	if r.empty() {
		return
	}
	if b.empty() {
		*b = r
		return
	}
	*b = box{min(b.l, r.l), min(b.b, r.b), max(b.r, r.r), max(b.t, r.t)}
}

func (a *Drawing) show(s *state, tm *matrix, run *textRun, str string, mask *box) {
	if *tm == (matrix{}) && len(str) > 0 {
		panic(refusal(Uncertain))
	}
	fill := s.alpha[0] > 0 && (s.mode%4 == 0 || s.mode%4 == 2)
	stroke := s.alpha[1] > 0 && (s.mode%4 == 1 || s.mode%4 == 2)
	for len(str) > 0 {
		a.chars++
		a.check()
		if f := s.font; f != nil && f.type3 {
			code := int(str[0])
			str = str[1:]
			// FontBBox couvre tous les glyphes, même ceux sans correspondance Unicode.
			w, ok := f.widths[code]
			b := s.clip
			if f.bbox != nil && ok {
				m := s.cm.mul(*tm).mul(matrix{s.size * s.scale, 0, 0, s.size, 0, s.rise}).mul(f.fontMatrix)
				if r := m.rect(f.bbox); !r.empty() {
					b = r.cut(s.clip)
				}
			}
			if !s.hide && s.mode >= 4 {
				mask.include(b)
			}
			if !s.hide && (fill || stroke) {
				a.mark(b, "police Type3 non prise en charge")
			}
			extra := s.tc
			if code == 32 {
				extra += s.tw
			}
			*tm = tm.move((w*f.fontMatrix[0]*s.size+extra)*s.scale, w*f.fontMatrix[1]*s.size)
			continue
		}
		n, v, w := s.font.glyph(a.document, str)
		approx := a.layout && w <= 0
		if approx {
			w = .6
		}
		extra := s.tc
		if n == 1 && str[0] == 32 {
			extra += s.tw
		}
		str = str[n:]
		m := s.cm.mul(*tm)
		start := m.at(0, s.rise)
		end := m.at(w*s.size*s.scale, s.rise)
		up := m.at(0, s.rise+s.size)
		*tm = tm.move((w*s.size+extra)*s.scale, 0)
		if s.hide || s.clip.empty() || s.size == 0 || s.scale == 0 {
			continue
		}
		if s.mode >= 4 {
			// Les glyphes peuvent déborder de leur avance et descendre sous la ligne.
			margin := math.Abs(s.size * s.scale)
			b := s.clip
			if w > 0 && v != "" {
				b = m.rect([]float64{-margin, s.rise - s.size, w*s.size*s.scale + margin, s.rise + 2*s.size}).cut(s.clip)
			}
			mask.include(b)
		}
		if !fill && !stroke {
			continue
		}
		if w <= 0 {
			// Après une largeur inconnue le reste de cette chaîne n'est plus localisable.
			if len(str) > 0 || v != "" {
				panic(refusal(Uncertain))
			}
			// Le dernier signe inconnu suffit à invalider la case qui le contient.
			end = m.at(.01*s.size*s.scale, s.rise)
			*tm = matrix{}
		}
		if v != "" && strings.TrimSpace(v) == "" {
			if run.id != 0 && len(a.letters) > 0 {
				a.letters[len(a.letters)-1].spaceAfter = true
			}
			run.spaced = true
			run.spaces++
			continue
		}
		h := math.Hypot(up.x-start.x, up.y-start.y)
		c := letter{a: start, b: end, up: up, h: h, rise: s.rise * h / s.size, text: v, spaced: run.spaced, spaces: run.spaces}
		if s.font != nil {
			c.bold, c.italic = s.font.bold, s.font.italic
			c.font = s.font
			c.fontName = s.font.base
			if len(c.fontName) > 7 && c.fontName[6] == '+' {
				c.fontName = c.fontName[7:]
			}
		}
		extent := c.extent()
		if extent.cut(s.clip).empty() {
			continue
		}
		if !a.layout && (s.uncertain() || fill && s.alpha[0] != 1 || stroke && s.alpha[1] != 1) {
			a.mark(extent.cut(s.clip), Uncertain)
			continue
		}
		c.ink = s.fill
		if !fill {
			c.ink = s.stroke
		}
		if fill && stroke && s.fill != s.stroke {
			// Deux encres connues et différentes ne peuvent se confondre toutes deux avec le fond.
			c.contour = s.stroke
			c.twoInks = s.fill != unknown && s.stroke != unknown
			if !c.twoInks {
				c.ink = unknown
			}
		}
		a.order++
		a.strings += len(v)
		if a.layout && (s.uncertain() || fill && s.alpha[0] != 1 || stroke && s.alpha[1] != 1) {
			a.warn("transparence non reprise")
		}
		if a.layout && c.ink == unknown {
			a.warn("couleur de texte incertaine")
		}
		c.order = a.order
		c.bad = approx || v == "" || s.rough || extent.cut(s.clip) != extent
		c.em = math.Hypot(m[0], m[1]) * math.Abs(s.size*s.scale)
		c.spacing = s.tc * c.em / s.size
		c.follows = run.id != 0
		// De grands sauts servent aussi à écrire toute une rangée en un seul TJ.
		if run.id == 0 || run.spaced || math.Hypot(start.x-run.end.x, start.y-run.end.y) > .6*c.em {
			a.runLengths = append(a.runLengths, 0)
			run.id = len(a.runLengths)
		}
		c.run = run.id - 1
		a.runLengths[c.run]++
		run.end = end
		a.letters = append(a.letters, c)
		run.spaced = false
		run.spaces = 0
	}
}

func (a *Drawing) hiddenLayer(o types.Object) bool {
	if o == nil {
		return false
	}
	if ref, ok := o.(types.IndirectRef); ok {
		if v, ok := a.hidden[ref]; ok {
			return v
		}
	}
	m := a.dict(o)
	if a.get(m["Type"]) == types.Name("OCG") {
		return false
	}
	panic(refusal(Unsupported))
}

func (a *Drawing) run(buf []byte, res types.Dict, s state, depth int) {
	if depth > 16 {
		panic(ErrTooBig)
	}
	l := lexer{a.document, buf}
	var stack []state
	var marks []bool
	var args []token
	var path []edge
	var bends []point // une courbe reste dans l'enveloppe de ses points
	var starts []int
	var trace vector
	var from, here point
	var tm, line matrix
	var run textRun
	var clip, evenOdd, curve, inText bool
	var textClip bool
	var mask box
	num := func(i int) float64 { return args[i].num() }
	mat := func() matrix { return matrix{num(0), num(1), num(2), num(3), num(4), num(5)} }
	pt := func(i int) point { return s.cm.at(num(i), num(i+1)) }
	shift := func(x, y float64) { line = line.move(x, y); tm = line; run = textRun{} }
	add := func(p point) {
		a.lines++
		a.check()
		if here != p {
			path = append(path, edge{a: here, b: p})
		}
		here = p
	}
	resource := func(group string, i int) types.Object {
		if args[i].k != '/' {
			panic(ErrUnreadable)
		}
		return a.dict(res[group])[args[i].s]
	}
	show := func(t token) {
		if !inText || t.k != 's' {
			panic(ErrUnreadable)
		}
		a.show(&s, &tm, &run, t.s, &mask)
		if s.mode >= 4 && !s.hide {
			textClip = true
		}
	}
	nesting := 0
	afterImage := false
	for {
		t := l.readToken(afterImage)
		if t.k == 0 {
			break
		}
		if t.k == '<' || t.k == '[' {
			nesting++
		}
		if t.k == '>' || t.k == ']' {
			nesting--
		}
		if t.k != 'o' || nesting > 0 {
			if len(args) >= 65536 {
				panic(ErrTooBig)
			}
			args = append(args, t)
			continue
		}
		op := t.s
		switch op {
		case "q":
			if len(stack) >= 256 {
				panic(ErrTooBig)
			}
			stack = append(stack, s)
		case "Q":
			hidden := s.hide
			s = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			s.hide = hidden
		case "cm":
			s.cm = s.cm.mul(mat())
		case "BT":
			run = textRun{}
			tm = unit
			line = unit
			inText = true
		case "ET":
			inText = false
			if textClip {
				s.textMask = true
				s.clip = s.clip.cut(mask)
				mask = box{}
				textClip = false
			}
		case "Tf":
			s.font = a.pageFont(resource("Font", 0))
			s.size = num(1)
		case "Tm":
			run = textRun{}
			tm = mat()
			line = tm
		case "Td", "TD":
			if op == "TD" {
				s.leading = -num(1)
			}
			shift(num(0), num(1))
		case "T*":
			shift(0, -s.leading)
		case "Tc":
			s.tc = num(0)
		case "Tw":
			s.tw = num(0)
		case "Tz":
			s.scale = num(0) / 100
		case "TL":
			s.leading = num(0)
		case "Ts":
			s.rise = num(0)
		case "Tr":
			s.mode = args[0].integer()
			if s.mode < 0 || s.mode > 7 {
				panic(ErrUnreadable)
			}
		case "Tj":
			show(args[0])
		case "TJ":
			if args[0].k != '[' || args[len(args)-1].k != ']' {
				panic(ErrUnreadable)
			}
			for _, x := range args[1 : len(args)-1] {
				if x.k == '0' {
					tm = tm.move(-x.num()*s.size*s.scale/1000, 0)
				} else {
					show(x)
				}
			}
		case "'":
			shift(0, -s.leading)
			show(args[0])
		case "\"":
			s.tw = num(0)
			s.tc = num(1)
			shift(0, -s.leading)
			show(args[2])
		case "BMC", "BDC":
			if len(marks) >= 256 {
				panic(ErrTooBig)
			}
			marks = append(marks, s.hide)
			if op == "BDC" && args[0].s == "OC" {
				s.hide = s.hide || a.hiddenLayer(resource("Properties", 1))
			}
		case "EMC":
			s.hide = marks[len(marks)-1]
			marks = marks[:len(marks)-1]
		case "Do":
			if s.hide || s.clip.empty() {
				break
			}
			obj := a.get(resource("XObject", 0)).(types.StreamDict)
			if a.hiddenLayer(obj.Dict["OC"]) {
				break
			}
			switch a.get(obj.Dict["Subtype"]) {
			case types.Name("Image"):
				a.markImage(s, &obj)
			case types.Name("Form"):
				a.form(obj, res, s, depth+1)
			default:
				panic(refusal(Unsupported))
			}
		case "BI":
			img, uncertain := l.image(res)
			afterImage = uncertain
			a.markImage(s, img)
		case "EI":
			if afterImage {
				panic(ambiguousEnd)
			}
			panic(refusal(Unsupported))
		case "sh":
			if !s.hide && !s.clip.empty() && s.alpha[0] > 0 {
				b := s.clip
				obj := a.get(resource("Shading", 0))
				dict, _ := obj.(types.Dict)
				if sd, ok := obj.(types.StreamDict); ok {
					dict = sd.Dict
				}
				if o := dict["BBox"]; o != nil {
					b = b.cut(s.cm.rect(a.nums(o, 4)))
				}
				a.order++
				a.mark(b, Uncertain)
				a.warn(DrawingReason)
			}
		case "w":
			s.width = math.Abs(num(0))
		case "re":
			x, y, w, h := num(0), num(1), num(2), num(3)
			r := [4]point{pt(0), s.cm.at(x+w, y), s.cm.at(x+w, y+h), s.cm.at(x, y+h)}
			starts = append(starts, len(path))
			from = r[0]
			here = from
			if a.layout {
				trace.add('M', from)
				for _, p := range r[1:] {
					trace.add('L', p)
				}
				trace.add('Z', from)
			}
			add(r[1])
			add(r[2])
			add(r[3])
			add(from)
		case "m":
			starts = append(starts, len(path))
			from = pt(0)
			here = from
			if a.layout {
				trace.add('M', from)
			}
		case "l":
			if a.layout {
				trace.add('L', pt(0))
			}
			add(pt(0))
		case "c", "v", "y":
			curve = true
			if a.layout {
				c, d, end := pt(0), pt(2), pt(len(args)-2)
				switch op {
				case "v":
					c, d = here, c
				case "y":
					d = end
				case "c":
					end = pt(4)
				}
				trace.add('C', c, d, end)
			}
			bends = append(bends, here)
			for i := 0; i < len(args); i += 2 {
				bends = append(bends, pt(i))
			}
			here = pt(len(args) - 2)
		case "h":
			if a.layout {
				trace.add('Z', from)
			}
			add(from)
		case "W", "W*":
			clip = true
			evenOdd = op == "W*"
		case "S", "s", "f", "F", "f*", "B", "B*", "b", "b*", "n":
			if (op[0] == 's' || op[0] == 'b') && (a.layout || here != from) {
				if a.layout {
					trace.add('Z', from)
				}
				add(from)
			}
			if op != "n" && !s.hide && !s.clip.empty() {
				a.order++
				if a.layout {
					a.vector(s, op, trace, path, bends, starts)
				}
				if strings.ContainsAny(op, "fFBb") && s.alpha[0] > 0 {
					a.paintFill(s, path, bends, starts)
				}
				if strings.ContainsAny(op, "SsBb") && s.alpha[1] > 0 && (s.uncertain() || s.alpha[1] != 1) {
					b, _ := outline(path, bends)
					w := max(.5, s.width*max(math.Hypot(s.cm[0], s.cm[1]), math.Hypot(s.cm[2], s.cm[3]))/2)
					a.mark(box{b.l - w, b.b - w, b.r + w, b.t + w}.cut(s.clip), Uncertain)
				} else if strings.ContainsAny(op, "SsBb") && s.alpha[1] > 0 && (!a.layout || !curve) {
					if curve {
						b, _ := outline(nil, bends)
						if b = b.cut(s.clip); !b.empty() {
							a.Curves = append(a.Curves, Segment{X: b.l, Y: b.b, End: b.r, EndY: b.t})
						}
					}
					for _, e := range path {
						if q, ok := clipEdge(e, s.clip); ok {
							if s.rough && (!a.layout || !a.encloses(s, bounds(q.a, q.b))) {
								if q, ok = clipBevel(q, s.bevel); !ok {
									if a.layout {
										continue
									}
									panic(refusal(Unsupported))
								}
							}
							q.width = s.width * max(math.Hypot(s.cm[0], s.cm[1]), math.Hypot(s.cm[2], s.cm[3]))
							q.order = a.order
							a.edges = append(a.edges, q)
						}
					}
				}
			}
			if clip {
				if !curve && len(starts) == 1 && here != from {
					add(from)
				}
				b, exact := outline(path, bends)
				if !exact || len(starts) != 1 {
					if !s.rough && len(starts) == 1 && !curve && (a.layout || min(b.r-b.l, b.t-b.b) <= thin) {
						s.bevel = convexPath(path)
					} else {
						s.bevel = nil
					}
					if a.layout {
						s.boundary = &boundary{trace, evenOdd, s.boundary}
					}
					s.rough = true
				}
				s.clip = s.clip.cut(b)
				clip = false
			}
			trace = vector{}
			path = nil
			bends = nil
			starts = nil
			curve = false
		case "cs", "CS":
			i, c := 0, color{}
			if op == "CS" {
				i = 1
			}
			s.space[i] = a.colorSpace(args[0].s, res)
			if s.space[i] == "" || s.space[i] == "tint" {
				c = unknown
			}
			if op == "cs" {
				s.fill = c
			} else {
				s.stroke = c
			}
		case "g", "rg", "k", "sc", "scn":
			if op[0] != 's' {
				s.space[0] = map[string]string{"g": "1", "rg": "3", "k": "4"}[op]
			}
			s.fill = ink(s.space[0], args)
		case "G", "RG", "K", "SC", "SCN":
			if op[0] != 'S' {
				s.space[1] = map[string]string{"G": "1", "RG": "3", "K": "4"}[op]
			}
			s.stroke = ink(s.space[1], args)
		case "gs":
			gs := a.dict(resource("ExtGState", 0))
			if o := gs["LW"]; o != nil && a.layout {
				s.width = math.Abs(a.num(o))
			}
			for i, key := range []string{"ca", "CA"} {
				if o := gs[key]; o != nil {
					s.alpha[i] = a.num(o)
				}
			}
			if o := a.get(gs["SMask"]); o != nil {
				s.mask = o != types.Name("None")
			}
			if o := a.get(gs["BM"]); o != nil {
				s.blend = o != types.Name("Normal") && o != types.Name("Compatible")
			}
			if gs["Font"] != nil {
				panic(refusal(Unsupported))
			}
		case "d":
			if len(args) > 3 {
				a.warn("pointillés non repris")
			}
		case "J", "j", "M", "ri", "i", "MP", "DP", "BX", "EX":
		default:
			panic(refusal(Unsupported))
		}
		args = args[:0]
	}
	if len(args) != 0 || len(marks) != 0 || inText || len(stack) != 0 {
		panic(ErrUnreadable)
	}
}

// Au-delà, une découpe biseautée peut cacher autre chose que le bout d'un filet.
const thin = 3

func (s state) uncertain() bool { return s.mask || s.blend || s.textMask || s.group }

const ImageReason = Uncertain + " (image dans le tableau)"
const DrawingReason = "dessin non repris"

type zone struct {
	box
	reason             string
	order              int
	possibleBackground bool
}

// Une case même vide peut contenir un dessin que nous ne savons pas lire.
func (a *Drawing) mark(b box, reason string) {
	if !b.empty() {
		a.zones = append(a.zones, zone{box: b, reason: reason, order: a.order})
	}
}

func (a *Drawing) paintFill(s state, path []edge, bends []point, starts []int) {
	if len(starts) > 0 && len(bends) == 0 {
		if rects := a.rectangles(path, starts); rects != nil {
			for _, r := range rects {
				b := r.cut(s.clip)
				if b.empty() {
					continue
				}
				if s.uncertain() || s.rough || s.fill == unknown {
					a.mark(b, Uncertain)
					continue
				}
				a.fills = append(a.fills, fillBox{b, s.fill, a.order, false, s.alpha[0]})
				if min(b.r-b.l, b.t-b.b) <= thin && (a.layout || s.fill != (color{1, 1, 1})) {
					a.filet(b)
				}
			}
			return
		}
	}
	b, _ := outline(path, bends)
	if len(bends) > 0 && !a.layout {
		// Un remplissage courbe peut masquer du texte. Garder le refus.
		a.mark(b.cut(s.clip), DrawingReason)
		return
	}
	a.mark(b.cut(s.clip), Uncertain)
}

// Les sous-tracés peuvent se soustraire. Balayer les intérieurs, sans
// compter les côtés communs, dans le budget de travail de la page.
func (a *Drawing) rectangles(path []edge, starts []int) []box {
	rects := make([]box, 0, len(starts))
	for i, start := range starts {
		end := len(path)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		p := path[start:end:end]
		if len(p) == 0 {
			continue
		}
		if p[0].a != p[len(p)-1].b {
			p = append(p, edge{a: p[len(p)-1].b, b: p[0].a})
		}
		b, ok := outline(p, nil)
		if !ok {
			return nil
		}
		if !b.empty() {
			rects = append(rects, b)
		}
	}
	if len(rects) < 2 {
		return rects
	}
	// Pour chaque intervalle horizontal, retenir la dernière hauteur occupée.
	var xs []float64
	for _, r := range rects {
		xs = append(xs, r.l, r.r)
	}
	sort.Float64s(xs)
	xs = slices.Compact(xs)
	sort.Slice(rects, func(i, j int) bool { return rects[i].b < rects[j].b })
	top := make([]float64, len(xs))
	for i := range top {
		top[i] = math.Inf(-1)
	}
	budget := 128 * len(rects)
	for _, r := range rects {
		for i := sort.SearchFloat64s(xs, r.l); xs[i] < r.r; i++ {
			budget--
			if budget < 0 {
				panic(ErrTooBig)
			}
			a.work++
			a.check()
			if top[i] > r.b {
				return nil
			}
			top[i] = r.t
		}
	}
	return rects
}

func (a *Drawing) filet(b box) {
	x, y := (b.l+b.r)/2, (b.b+b.t)/2
	if b.r-b.l < b.t-b.b {
		a.edges = append(a.edges, edge{point{x, b.b}, point{x, b.t}, b.r - b.l, a.order})
	} else {
		a.edges = append(a.edges, edge{point{b.l, y}, point{b.r, y}, b.t - b.b, a.order})
	}
}

// side rend la distance signée d'un point à la droite d'un côté ; les arrondis de
// position valent zéro.
func side(e edge, p point) float64 {
	n := math.Hypot(e.b.x-e.a.x, e.b.y-e.a.y)
	if n == 0 {
		return 0
	}
	d := ((e.b.x-e.a.x)*(p.y-e.a.y) - (e.b.y-e.a.y)*(p.x-e.a.x)) / n
	if math.Abs(d) < 1e-4 {
		return 0
	}
	return d
}

// Dans un petit polygone convexe, chaque côté laisse tous les sommets du même côté.
func convexPath(path []edge) []edge {
	if len(path) < 2 || len(path) > 16 {
		return nil
	}
	if end, start := path[len(path)-1].b, path[0].a; end != start {
		path = append(path, edge{a: end, b: start})
	}
	var sign float64
	for i, e := range path {
		for j, v := range path {
			// Deux tours du même polygone s'annuleraient avec W*.
			if i != j && math.Hypot(e.a.x-v.a.x, e.a.y-v.a.y) < 1e-4 {
				return nil
			}
			d := side(e, v.a)
			if sign*d < 0 {
				return nil
			}
			if d != 0 {
				sign = d
			}
		}
	}
	if sign == 0 {
		return nil
	}
	return path
}

// clipBevel rend la partie visible d'un filet à travers une découpe convexe : elle est
// d'un seul tenant.
func clipBevel(line edge, path []edge) (edge, bool) {
	if len(path) == 0 {
		return line, false
	}
	var inner point
	for _, e := range path {
		inner.x += e.a.x / float64(len(path))
		inner.y += e.a.y / float64(len(path))
	}
	t, u := 0., 1.
	for _, e := range path {
		sign := 1.
		if side(e, inner) < 0 {
			sign = -1
		}
		a, b := sign*side(e, line.a), sign*side(e, line.b)
		switch {
		case a < 0 && b < 0:
			return line, false
		case a < 0:
			t = max(t, a/(a-b))
		case b < 0:
			u = min(u, a/(a-b))
		}
	}
	dx, dy := line.b.x-line.a.x, line.b.y-line.a.y
	return edge{a: point{line.a.x + t*dx, line.a.y + t*dy}, b: point{line.a.x + u*dx, line.a.y + u*dy}}, u > t
}

// outline rend l'enveloppe d'un tracé, et si ce tracé est exactement ce rectangle.
func outline(path []edge, bends []point) (box, bool) {
	if len(path) == 0 && len(bends) == 0 {
		return box{}, true
	}
	b := box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, e := range path {
		bends = append(bends, e.a, e.b)
	}
	for _, p := range bends {
		b = box{min(b.l, p.x), min(b.b, p.y), max(b.r, p.x), max(b.t, p.y)}
	}
	if len(path) != 4 || len(bends) != 8 {
		return b, false
	}
	for i, e := range path {
		if e.b != path[(i+1)%4].a || e.a.x != e.b.x && e.a.y != e.b.y {
			return b, false
		}
	}
	return b, path[0].a != path[2].a && path[1].a != path[3].a
}

// colorSpace rend le nombre de composantes d'un espace comparable, "tint" pour une encre
// nommée, vide pour un motif ou un espace inconnu.
func (a *Drawing) colorSpace(name string, res types.Dict) string {
	direct := map[string]string{"DeviceGray": "1", "DeviceRGB": "3", "DeviceCMYK": "4", "CalGray": "1", "CalRGB": "3"}
	if n := direct[name]; n != "" {
		return n
	}
	if res["ColorSpace"] == nil {
		return ""
	}
	obj := a.get(a.dict(res["ColorSpace"])[name])
	if alias, ok := obj.(types.Name); ok {
		return direct[string(alias)]
	}
	list, ok := obj.(types.Array)
	if !ok || len(list) == 0 {
		return ""
	}
	kind, _ := a.get(list[0]).(types.Name)
	switch kind {
	case "ICCBased":
		if sd, ok := a.get(list[1]).(types.StreamDict); ok {
			switch n := a.num(sd.Dict["N"]); n {
			case 1, 3, 4:
				return strconv.Itoa(int(n))
			}
		}
	case "Separation":
		return "tint"
	}
	return direct[string(kind)]
}

func ink(space string, args []token) color {
	n := map[string]int{"1": 1, "3": 3, "4": 4, "tint": 1, "": len(args)}[space]
	if len(args) != n {
		panic(ErrUnreadable)
	}
	switch space {
	case "1":
		return color{args[0].num(), args[0].num(), args[0].num()}
	case "3":
		return color{args[0].num(), args[1].num(), args[2].num()}
	case "4":
		k := args[3].num()
		return color{1 - min(1, args[0].num()+k), 1 - min(1, args[1].num()+k), 1 - min(1, args[2].num()+k)}
	}
	if space == "tint" && args[0].num() == 0 {
		return color{1, 1, 1} // aucune encre
	}
	return unknown
}

// Une enveloppe inclinée ne prouve pas la couverture des quatre coins.
func (m matrix) axisAligned() bool { return m[0] == 0 && m[3] == 0 || m[1] == 0 && m[2] == 0 }

func (a *Drawing) markImage(s state, img *types.StreamDict) {
	b := s.cm.rect([]float64{0, 0, 1, 1}).cut(s.clip)
	if !s.hide && !b.empty() && s.alpha[0] > 0 {
		large := b.area() >= a.page.area()*.5
		if a.layout {
			a.hasImage = true
			a.picture(img, s, b, large)
		}
		a.Scan = a.Scan || large
		a.order++
		a.zones = append(a.zones, zone{box: b, reason: ImageReason, order: a.order,
			possibleBackground: !s.rough && !s.uncertain() && s.cm.axisAligned()})
	}
}

func clipEdge(e edge, b box) (edge, bool) {
	t, u := 0., 1.
	dx, dy := e.b.x-e.a.x, e.b.y-e.a.y
	for _, axis := range [][4]float64{{e.a.x, dx, b.l, b.r}, {e.a.y, dy, b.b, b.t}} {
		x, v, lo, hi := axis[0], axis[1], axis[2], axis[3]
		if v == 0 {
			if x < lo || x > hi {
				return e, false
			}
			continue
		}
		a, c := (lo-x)/v, (hi-x)/v
		t = max(t, min(a, c))
		u = min(u, max(a, c))
	}
	return edge{a: point{e.a.x + t*dx, e.a.y + t*dy}, b: point{e.a.x + u*dx, e.a.y + u*dy}}, u > t
}

// Ramener les deux directions dominantes du quadrillage aux axes, y vers le bas.
func (a *Drawing) axes() matrix {
	u, v := point{1, 0}, point{0, 1}
	var w, h, horizontal, vertical float64
	for _, e := range a.edges {
		dx, dy := e.b.x-e.a.x, e.b.y-e.a.y
		if dy == 0 {
			horizontal += math.Abs(dx)
		}
		if dx == 0 {
			vertical += math.Abs(dy)
		}
		if math.Abs(dx) > w && math.Abs(dy) < .4*math.Abs(dx) {
			u = point{1, dy / dx}
			w = math.Abs(dx)
		}
		if math.Abs(dy) > h && math.Abs(dx) < .4*math.Abs(dy) {
			v = point{dx / dy, 1}
			h = math.Abs(dy)
		}
	}
	// Un trait oblique isolé plus long que la grille ne doit pas l'incliner.
	if horizontal >= 2*w && vertical >= 2*h {
		u.y, v.x = 0, 0
	}
	det := 1 - u.y*v.x
	m := matrix{1 / det, u.y / det, -v.x / det, -1 / det}
	var votes [4]int
	for _, c := range a.letters {
		dx, dy := c.b.x-c.a.x, c.b.y-c.a.y
		if math.Abs(dx) > math.Abs(dy) {
			if dx > 0 {
				votes[0]++
			} else {
				votes[2]++
			}
		} else if dy > 0 {
			votes[1]++
		} else {
			votes[3]++
		}
	}
	best := 0
	for i, n := range votes {
		if n > votes[best] {
			best = i
		}
	}
	for range best {
		m = matrix{0, 1, -1, 0}.mul(m)
	}
	return m
}

func (c letter) extent() box {
	dx, dy := .75*(c.up.x-c.a.x), .75*(c.up.y-c.a.y)
	b := bounds(c.a, c.b)
	return box{b.l + min(0, dx), b.b + min(0, dy), b.r + max(0, dx), b.t + max(0, dy)}
}

func (a *Drawing) visible() []letter {
	painted := make(map[int]bool)
	for _, shape := range a.Shapes {
		painted[shape.Order] = true
		if shape.StrokeAlpha > 0 || shape.Band {
			// Un trait large peut aussi servir de fond au texte.
			b := bounds(point{shape.X, shape.Y}, point{shape.End, shape.EndY})
			w := shape.Width / 2
			a.fills = append(a.fills, fillBox{box: box{b.l - w, b.b - w, b.r + w, b.t + w}, order: shape.Order, rough: true})
		}
	}
	// Balayer toute la hauteur du signe, y compris au-dessus de la ligne de base.
	sort.Slice(a.fills, func(i, j int) bool { return a.fills[i].b < a.fills[j].b })
	sort.SliceStable(a.letters, func(i, j int) bool { return a.letters[i].extent().b < a.letters[j].extent().b })
	var active, layers []fillBox
	masked := map[int]bool{}
	pos := 0
	budget := 128 * (len(a.fills) + len(a.letters))
	out := a.letters[:0]
	for _, c := range a.letters {
		b := c.extent()
		for pos < len(a.fills) && a.fills[pos].b <= b.t {
			active = append(active, a.fills[pos])
			pos++
		}
		budget -= len(active)
		if budget < 0 {
			panic(ErrTooBig)
		}
		a.work += len(active)
		a.check()
		keep := active[:0]
		layers = layers[:0]
		strokeOrder := 0
		background := color{1, 1, 1}
		order := 0
		for _, f := range active {
			if f.t < b.b {
				continue
			}
			keep = append(keep, f)
			part := f.cut(b)
			if part.l > part.r || part.b > part.t || f.order <= order {
				continue
			}
			if !f.rough && part == b && f.alpha == 1 {
				order, background = f.order, f.ink
			} else if f.order > c.order {
				c.bad = true
			} else {
				if a.layout && f.rough {
					strokeOrder = max(strokeOrder, f.order)
					continue
				}
				f.rough = f.rough || part != b
				layers = append(layers, f)
			}
		}
		active = keep
		if order > c.order {
			masked[c.run] = true
			continue
		}
		// Seuls les fonds translucides au-dessus du dernier fond opaque comptent.
		if len(layers) > 16 {
			panic(ErrTooBig)
		}
		if len(layers) > 1 {
			sort.Slice(layers, func(i, j int) bool { return layers[i].order < layers[j].order })
		}
		// Seuls les fonds antérieurs au texte peuvent le rendre visible.
		picture, missing := strokeOrder > order, 0
		a.work += len(a.zones)
		a.check()
		for _, z := range a.zones {
			if (a.layout || z.possibleBackground) && z.order > order && z.order < c.order && !z.cut(b).empty() {
				picture = true
				if painted[z.order] {
					strokeOrder = max(strokeOrder, z.order)
				} else {
					missing = max(missing, z.order)
				}
			}
		}
		for _, f := range layers {
			if f.order <= order {
				continue
			}
			if f.rough || f.ink == unknown || background == unknown {
				background = unknown
				break
			}
			for i, v := range f.ink {
				background[i] = v*f.alpha + background[i]*(1-f.alpha)
			}
		}
		if a.layout {
			// Une forme reprise par-dessus le fond perdu porte encore le texte : garder son encre.
			if missing > strokeOrder {
				// Juger sur ce qui reste dessous dans Word : un aplat connu, sinon le papier.
				white, left := color{1, 1, 1}, background
				if left == unknown || strokeOrder > order {
					left = white
				}
				if c.twoInks && contrast(c.contour, left) > contrast(c.ink, left) {
					c.ink = c.contour
				}
				if c.ink != unknown && contrast(c.ink, left) >= 3 {
					a.warn("fond non repris, contraste vérifié sur le fond restant")
				} else if contrast(color{}, left) >= contrast(white, left) {
					c.ink = color{}
					a.warn("fond non repris, texte passé en noir")
				} else {
					c.ink = white
					a.warn("fond non repris, texte passé en blanc")
				}
			} else if missing > 0 || c.twoInks && (picture || background == unknown) {
				a.warn("fond du texte incertain")
			} else if c.twoInks && contrast(c.contour, background) > contrast(c.ink, background) {
				c.ink = c.contour
			} else if picture && !c.twoInks && c.ink == background {
				a.warn("fond du texte incertain")
			}
		}
		if c.ink == unknown || background == unknown || picture && max(c.ink[0], c.ink[1], c.ink[2]) > .5 {
			c.bad = true
		}
		if picture || c.ink != background || c.twoInks || c.bad {
			out = append(out, c)
		} else {
			masked[c.run] = true
		}
	}
	// Si seule une partie de la suite subsiste, sa valeur n'est plus certaine.
	for i, c := range out {
		if masked[c.run] {
			out[i].bad = true
		}
	}
	return out
}

// Sans traits, exiger un pavage exact. Chaque côté intérieur doit avoir
// son opposé de même longueur, sans trou ni superposition.
func (a *Drawing) contrastingEdges() {
	if len(a.fills) < 4 || len(a.edges) > 0 {
		return
	}
	frame := a.fills[0].box
	first := a.fills[0].order
	sides := make(map[edge]color)
	for _, f := range a.fills {
		if f.rough || f.ink == unknown || f.alpha != 1 || min(f.r-f.l, f.t-f.b) <= thin {
			return
		}
		first = min(first, f.order)
		frame = box{min(frame.l, f.l), min(frame.b, f.b), max(frame.r, f.r), max(frame.t, f.t)}
		corners := [4]point{{f.l, f.b}, {f.r, f.b}, {f.r, f.t}, {f.l, f.t}}
		for i, p := range corners {
			e := edge{a: p, b: corners[(i+1)%4]}
			if _, ok := sides[e]; ok {
				return
			}
			sides[e] = f.ink
		}
	}
	var edges []edge
	for e, ink := range sides {
		other, ok := sides[edge{a: e.b, b: e.a}]
		if !ok {
			if !(e.a.x == e.b.x && (e.a.x == frame.l || e.a.x == frame.r) ||
				e.a.y == e.b.y && (e.a.y == frame.b || e.a.y == frame.t)) {
				return
			}
			other = color{1, 1, 1}
		} else if e.a.x > e.b.x || e.a.y > e.b.y {
			continue
		}
		if ink != other {
			e.order = first
			edges = append(edges, e)
		}
	}
	a.edges = edges
}

// Les coordonnées du PDF partent du bas. Une grille peut aussi être inclinée.
type Glyph struct {
	font                              *face
	inferred, follows                 bool
	Underline                         bool
	Spacing                           float64
	X, Y, End, EndY, Height, Em, Rise float64
	Text                              string
	Run, Order                        int
	Bad, Spaced, Bold, Italic         bool
	Color, Spaces                     int
	SpaceAfter                        bool
	FontName                          string
	URL                               string
	Bullet                            bool
}

type Segment struct {
	X, Y, End, EndY, Width float64
	Order                  int
}

func (a *Drawing) Project(grid bool) ([]Glyph, []Segment, bool) {
	m := matrix{1, 0, 0, -1, 0, a.Height}
	if grid {
		m = a.gridAxes
	}
	chars := make([]Glyph, 0, len(a.letters))
	for _, c := range a.letters {
		p, q := m.at(c.a.x, c.a.y), m.at(c.b.x, c.b.y)
		chars = append(chars, Glyph{
			X: p.x, Y: p.y, End: q.x, EndY: q.y, Height: c.h, Em: c.em, Rise: c.rise, Spacing: c.spacing,
			font: c.font, follows: c.follows, Text: c.text, Run: c.run, Order: c.order, Bad: c.bad, Spaced: c.spaced, SpaceAfter: c.spaceAfter,
			Bold: c.bold, Italic: c.italic, Color: c.ink.rgb(), Spaces: c.spaces, FontName: c.fontName, URL: c.url, Underline: c.underline, Bullet: c.bullet,
		})
	}
	var lines []Segment
	if grid || a.layout {
		lines = make([]Segment, 0, len(a.edges))
		for _, e := range a.edges {
			p, q := m.at(e.a.x, e.a.y), m.at(e.b.x, e.b.y)
			lines = append(lines, Segment{p.x, p.y, q.x, q.y, e.width, e.order})
		}
	}
	return chars, lines, m == (matrix{1, 0, 0, -1})
}

func (a *Drawing) Charge(work, cells int) {
	a.work += work
	a.cells += cells
	a.check()
}
func (a *Drawing) RunLength(i int) int { return a.runLengths[i] }

// CheckGrid distingue un fond antérieur à la grille d'une image dans une case.
func (a *Drawing) CheckGrid(x, y, u, v float64, first int) (int, string) {
	frame := box{x, y, u, v}
	background := 0
	for _, z := range a.zones {
		a.Charge(1, 0)
		part := frame.cut(z.box)
		if part.empty() {
			continue
		}
		if z.possibleBackground && part == frame && z.order < first {
			background = max(background, z.order)
			continue
		}
		return 0, z.reason
	}
	return background, ""
}
