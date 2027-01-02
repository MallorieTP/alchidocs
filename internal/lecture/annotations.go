package lecture

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

const unreadableAnnotation = "annotation du tableau illisible"

func (a *Drawing) annotation(o types.Object, res types.Dict, s state) {
	// Une erreur en cours de lecture ne doit laisser aucun dessin partiel.
	before := *a
	why := "notes et annotations non reprises"
	defer func() {
		if v := recover(); v != nil {
			if v == ErrTooBig || v == ErrEncrypted || a.ctx.Err() != nil {
				panic(v)
			}
			*a = before
			a.mark(s.clip, unreadableAnnotation)
			a.warn(why)
		}
	}()
	m := a.get(o).(types.Dict)
	kind := a.get(m["Subtype"]).(types.Name)
	if kind == "Widget" {
		why = "champs de formulaire non repris"
	}
	if kind == "Link" {
		why = "liens non repris"
	}
	if kind == "Link" && !a.layout || kind == "Popup" {
		return
	}
	if f := m["F"]; f != nil && int(a.num(f))&(2|32) != 0 {
		return
	}
	rect := a.nums(m["Rect"], 4)
	s.clip = s.clip.cut(s.cm.rect(rect))
	if s.clip.empty() || a.hiddenLayer(m["OC"]) {
		return
	}
	if kind == "Link" {
		a.link(m, s.clip, s.cm)
		return
	}
	normal := a.get(a.dict(m["AP"])["N"])
	if normal == nil && m["AP"] == nil && kind == "Widget" && !a.filled(m) {
		return
	}
	if states, ok := normal.(types.Dict); ok {
		name := a.get(m["AS"]).(types.Name)
		normal = a.get(states[string(name)])
	}
	obj, ok := normal.(types.StreamDict)
	if !ok || a.get(obj.Dict["Subtype"]) != types.Name("Form") || obj.Dict["BBox"] == nil {
		panic(refusal(Unsupported))
	}
	if a.hiddenLayer(obj.Dict["OC"]) {
		return
	}
	if opacity := m["CA"]; opacity != nil && a.num(opacity) != 1 {
		panic(refusal(Unsupported))
	}
	// Ajuster l'enveloppe déjà transformée à Rect, dans les axes de la page.
	src := a.formMatrix(obj).rect(a.nums(obj.Dict["BBox"], 4))
	if src.empty() {
		panic(refusal(Unsupported))
	}
	dst := unit.rect(rect)
	x, y := (dst.r-dst.l)/(src.r-src.l), (dst.t-dst.b)/(src.t-src.b)
	s.cm = s.cm.mul(matrix{x, 0, 0, y, dst.l - x*src.l, dst.b - y*src.b})
	a.form(obj, res, s, 1)
	if kind == "Widget" && len(a.letters) == len(before.letters) && len(a.zones) == len(before.zones) && a.filled(m) {
		// Un flux vide ou un simple fond ne restitue pas la valeur.
		panic(refusal(Unsupported))
	}
}

// La valeur d'un champ peut appartenir à un parent du widget.
func (a *Drawing) filled(m types.Dict) bool {
	for depth := 0; m != nil; depth++ {
		if depth > 16 {
			return true
		}
		if v := a.get(m["V"]); v != nil {
			return v != types.StringLiteral("") && v != types.HexLiteral("") && v != types.Name("Off")
		}
		if m["Parent"] == nil {
			return false
		}
		m = a.get(m["Parent"]).(types.Dict)
	}
	return false
}

func (a *Drawing) formMatrix(obj types.StreamDict) matrix {
	if o := obj.Dict["Matrix"]; o != nil {
		return matrix(a.nums(o, 6))
	}
	return unit
}

func (a *Drawing) form(obj types.StreamDict, res types.Dict, s state, depth int) {
	s.cm = s.cm.mul(a.formMatrix(obj))
	if o := obj.Dict["BBox"]; o != nil {
		s.clip = s.clip.cut(s.cm.rect(a.nums(o, 4)))
	}
	if s.clip.empty() {
		return
	}
	if a.get(a.dict(obj.Dict["Group"])["S"]) == types.Name("Transparency") {
		s.group = true
	}
	if obj.Dict["Resources"] != nil {
		res = a.dict(obj.Dict["Resources"])
	}
	a.run(a.stream(obj), res, s, depth)
}

type link struct {
	box
	target string
}

func (a *Drawing) link(m types.Dict, b box, cm matrix) {
	action := a.dict(m["A"])
	if m["Dest"] != nil || a.get(action["S"]) == types.Name("GoTo") {
		if !a.internalLinks {
			a.warn("liens internes non repris")
			a.internalLinks = true
		}
		return
	}
	if a.get(action["S"]) != types.Name("URI") {
		panic(ErrUnreadable)
	}
	var data []byte
	var err error
	switch v := a.get(action["URI"]).(type) {
	case types.StringLiteral:
		if len(v) > 8192 {
			panic(ErrUnreadable)
		}
		data, err = types.Unescape(string(v))
	case types.HexLiteral:
		if len(v) > 16384 {
			panic(ErrUnreadable)
		}
		data, err = v.Bytes()
	}
	raw := string(data)
	if err != nil || !utf8.Valid(data) || strings.ContainsAny(raw, "\\\ufffe\uffff") || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		panic(ErrUnreadable)
	}
	u, err := url.Parse(raw)
	if err != nil || !(u.Scheme == "mailto" && u.Opaque != "" || (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "") {
		panic(ErrUnreadable)
	}
	a.strings += len(raw)
	a.check()
	// Une adresse sur plusieurs lignes ne couvre pas forcément tout Rect.
	if m["QuadPoints"] == nil {
		a.links = append(a.links, link{b, raw})
		return
	}
	coords := a.array(m["QuadPoints"])
	if len(coords) == 0 || len(coords)%8 != 0 || len(coords) > 8192 {
		panic(ErrUnreadable)
	}
	for i := 0; i < len(coords); i += 8 {
		a.Charge(8, 0)
		var pts [4]point
		for k := range pts {
			pts[k] = cm.at(a.num(coords[i+2*k]), a.num(coords[i+2*k+1]))
		}
		r := bounds(pts[0], pts[1])
		r.l = min(r.l, pts[2].x, pts[3].x)
		r.r = max(r.r, pts[2].x, pts[3].x)
		r.b = min(r.b, pts[2].y, pts[3].y)
		r.t = max(r.t, pts[2].y, pts[3].y)
		for _, p := range pts {
			if p.x != r.l && p.x != r.r || p.y != r.b && p.y != r.t {
				panic(ErrUnreadable)
			}
		}
		if r = r.cut(b); !r.empty() {
			a.links = append(a.links, link{r, raw})
		}
	}
}

// Certains soulignements sont découpés autour des jambages. Différer
// l'avertissement jusqu'à la lecture des liens, si le trait est visible.
func (a *Drawing) clippedLine(s state, b box, ink color) {
	if b.t-b.b <= thin && b.r-b.l > b.t-b.b {
		y := (b.b + b.t) / 2
		for i := range 5 {
			x := b.l + (float64(i)+.5)*(b.r-b.l)/5
			if a.encloses(s, box{x, y, x, y}) {
				a.clipped = append(a.clipped, Shape{X: b.l, End: b.r, Y: b.t, EndY: b.b, Color: ink.rgb(), FillAlpha: 1})
				return
			}
		}
	}
	a.warn("dessin non repris : découpe")
}

func (a *Drawing) underlines() {
	var linked []*letter
	if len(a.links) > 0 {
		for i, c := range a.letters {
			scheme, _, ok := strings.Cut(c.url, ":")
			if ok && !strings.EqualFold(scheme, "mailto") && c.a.y == c.b.y && c.b.x > c.a.x {
				linked = append(linked, &a.letters[i])
			}
		}
	}
	match := func(s Shape) bool {
		if len(linked) == 0 || s.Data != nil || s.Path != nil {
			return false
		}
		w := s.Width
		if w == 0 {
			w = s.Y - s.EndY
		} else if s.Y != s.EndY {
			return false
		}
		lo, hi := min(s.X, s.End), max(s.X, s.End)
		if w <= 0 || w > thin || hi-lo < 2*w {
			return false
		}
		y := (s.Y + s.EndY) / 2
		a.Charge(len(linked), 0)
		var hits []*letter
		for _, c := range linked {
			if dy := c.a.y - y; dy <= 0 || dy > .3*c.h || w > .15*c.h || c.b.x <= lo || c.a.x >= hi {
				continue
			}
			hits = append(hits, c)
		}
		if len(hits) == 0 {
			return false
		}
		left, right := hi, lo
		for _, c := range hits {
			if c.url != hits[0].url {
				return false
			}
			left = min(left, c.a.x)
			right = max(right, c.b.x)
		}
		if lo < left-.25*hits[0].h || hi > right+.25*hits[0].h || hi-lo < .5*(right-left) {
			return false
		}
		for _, c := range hits {
			c.underline = true
		}
		return true
	}
	kept := a.Shapes[:0]
	for _, s := range a.Shapes {
		if !match(s) {
			kept = append(kept, s)
		}
	}
	a.Shapes = kept
	for _, s := range a.clipped {
		if !match(s) {
			a.warn("dessin non repris : découpe")
		}
	}
}

// Le milieu du signe évite de prendre aussi le mot voisin.
func (a *Drawing) matchLinks() {
	for _, l := range a.links {
		found := false
		a.Charge(len(a.letters), 0)
		for i, c := range a.letters {
			b := c.extent()
			x, y := (b.l+b.r)/2, (b.b+b.t)/2
			if x < l.l || x > l.r || y < l.b || y > l.t {
				continue
			}
			if c.url != "" && c.url != l.target {
				a.warn("liens superposés")
				continue
			}
			a.letters[i].url = l.target
			found = true
		}
		if !found {
			a.warn("liens non repris")
		}
	}
}
