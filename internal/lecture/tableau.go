// Package lecture lit le dessin des pages PDF.
package lecture

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Pages vide sélectionne tout le document. Sinon les numéros commencent à 1
// et doivent être strictement croissants.
type Options struct{ Pages []int }
type Issue struct {
	Page   int    `json:"page"`
	Reason string `json:"reason"`
}

var (
	ErrUnreadable = errors.New("PDF illisible")
	ErrEncrypted  = errors.New("PDF chiffré")
	ErrTooBig     = errors.New("document trop volumineux ou trop complexe")
	ErrPages      = errors.New("sélection de pages invalide")
)

// MaxBytes permet de borner la lecture du PDF avant même son chargement.
const MaxBytes = 128 << 20

const (
	maxObjects = 200000
	MaxCells   = 500000

	Scan = "page scannée : son texte n'est pas lu"

	Uncertain = "texte du tableau indéchiffrable"
)

type document struct {
	layout                           bool
	internalLinks, imagesFull        bool
	pixels, media                    int
	imageBytes                       int64
	ctx                              context.Context
	doc                              *model.Context
	hidden                           map[types.Object]bool
	fonts                            map[types.IndirectRef]*face
	ops, chars, lines, cells         int
	work, decoded, mappings, strings int
}

// Les compteurs sont communs aux pages et aux appels de formulaires.
func (d *document) check() {
	if d.ctx.Err() != nil {
		panic(d.ctx.Err())
	}
	if d.ops > 2_000_000 || d.work > 8_000_000 || d.chars > 500000 || d.lines > 200000 ||
		d.cells > MaxCells || d.mappings > 300000 || d.strings > 16<<20 || d.decoded > 64<<20 {
		panic(ErrTooBig)
	}
}

func (d *document) get(o types.Object) types.Object {
	for range 12 {
		if _, ok := o.(types.IndirectRef); !ok {
			return o
		}
		var err error
		o, err = d.doc.Dereference(o)
		if err != nil {
			panic(readError(err))
		}
	}
	panic(ErrUnreadable)
}

func (d *document) dict(o types.Object) types.Dict   { v, _ := d.get(o).(types.Dict); return v }
func (d *document) array(o types.Object) types.Array { v, _ := d.get(o).(types.Array); return v }
func (d *document) num(o types.Object) float64 {
	switch v := d.get(o).(type) {
	case types.Integer:
		return float64(v)
	case types.Float:
		return float64(v)
	}
	panic(ErrUnreadable)
}

func (d *document) nums(o types.Object, n int) []float64 {
	a := d.array(o)
	if len(a) != n {
		panic(ErrUnreadable)
	}
	v := make([]float64, n)
	for i, x := range a {
		v[i] = d.num(x)
	}
	return v
}

func readError(err error) error {
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "limit") || strings.Contains(s, "too large") {
		return ErrTooBig
	}
	if strings.Contains(s, "password") || strings.Contains(s, "encrypted") {
		return ErrEncrypted
	}
	return ErrUnreadable
}

func (d *document) stream(s types.StreamDict) []byte {
	d.work++
	d.check()
	left := 64<<20 - d.decoded
	if left <= 0 {
		panic(ErrTooBig)
	}
	if err := s.DecodeWithLimit(int64(left)); err != nil {
		panic(readError(err))
	}
	d.decoded += len(s.Content)
	d.check()
	return s.Content
}

type reader struct {
	*bytes.Reader
	ctx context.Context
}

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

var encrypt = regexp.MustCompile("/Encrypt[\\s<]")
var sizeEntry = regexp.MustCompile("/Size\\s+([0-9]+)\\b")

// Read présente une page à la fois, sans retenir tout le dessin. Une erreur globale annule tout résultat partiel.
func Read(ctx context.Context, pdf []byte, o Options, layout bool, visit func(int, *Drawing, bool)) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = ErrUnreadable
			if v == ErrTooBig || v == ErrEncrypted || v == ErrPages {
				err = v.(error)
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(pdf) > MaxBytes || len(o.Pages) > 200 {
		return ErrTooBig
	}
	for i, n := range o.Pages {
		if n < 1 || i > 0 && n <= o.Pages[i-1] {
			return ErrPages
		}
	}
	if !bytes.Contains(pdf[:min(len(pdf), 1024)], []byte("%PDF-")) {
		return ErrUnreadable
	}
	n := min(len(pdf), 64<<10)
	if encrypt.Match(pdf[:n]) || encrypt.Match(pdf[len(pdf)-n:]) {
		return ErrEncrypted
	}
	if !bytes.Contains(pdf[max(0, len(pdf)-1024):], []byte("%%EOF")) {
		return ErrUnreadable
	}
	// Une table trop grande peut être réparée silencieusement, en perdant des objets.
	sizes := sizeEntry.FindAllSubmatch(pdf, 1001)
	if len(sizes) > 1000 {
		return ErrTooBig
	}
	for _, m := range sizes {
		if n, e := strconv.Atoi(string(m[1])); e != nil || n > maxObjects {
			return ErrTooBig
		}
	}
	conf := model.NewStatelessConfiguration()
	conf.Offline = true
	conf.ValidateLinks = false
	conf.Limits.MaxObjectCount = maxObjects
	conf.Limits.MaxXRefEntries = maxObjects
	conf.Limits.MaxDecodeBytes = 64 << 20
	doc, e := api.ReadContext(ctx, reader{bytes.NewReader(pdf), ctx}, conf)
	if e != nil {
		return readError(e)
	}
	// Réutiliser les données brutes déjà en mémoire, comme dans pdfout.
	for _, entry := range doc.Table {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if entry == nil {
			continue
		}
		if sd, ok := entry.Object.(types.StreamDict); ok {
			start := sd.StreamOffset
			if start >= 0 && start <= int64(len(pdf)-len(sd.Raw)) {
				raw := pdf[start : start+int64(len(sd.Raw))]
				if bytes.Equal(raw, sd.Raw) {
					sd.Raw = raw
					entry.Object = sd
				}
			}
		}
	}
	if doc.Encrypt != nil {
		return ErrEncrypted
	}
	if doc.Size == nil || *doc.Size > maxObjects || len(doc.Table) > maxObjects {
		return ErrTooBig
	}
	cat, e := doc.Catalog()
	if e != nil {
		return readError(e)
	}
	d := document{ctx: ctx, layout: layout, doc: doc, hidden: map[types.Object]bool{}, fonts: map[types.IndirectRef]*face{}}
	d.layers(d.dict(cat["OCProperties"]))
	var pages []page
	d.walk(cat["Pages"], page{}, 0, &pages)
	if len(pages) == 0 {
		return ErrUnreadable
	}
	if len(o.Pages) > 0 && o.Pages[len(o.Pages)-1] > len(pages) {
		return ErrPages
	}
	selected := 0
	for i, p := range pages {
		d.check()
		if len(o.Pages) > 0 && (selected == len(o.Pages) || o.Pages[selected] != i+1) {
			continue
		}
		selected++
		a := d.readPage(p)
		if layout && selected == 1 && len(d.dict(d.dict(cat["Outlines"])["First"])) > 0 {
			a.warn("signets non repris")
		}
		visit(i+1, a, i+1 == len(pages) || selected == len(o.Pages))
	}
	return nil
}

type page struct {
	annots                types.Object
	res                   types.Dict
	media, crop, contents types.Object
	rotation              int
	userUnit              float64
}

func (d *document) walk(o types.Object, p page, depth int, pages *[]page) {
	d.work++
	d.check()
	if depth > 64 || d.work > 2*maxObjects {
		panic(ErrTooBig)
	}
	m := d.dict(o)
	if m["Resources"] != nil {
		p.res = d.dict(m["Resources"])
	}
	if m["MediaBox"] != nil {
		p.media = m["MediaBox"]
	}
	if m["CropBox"] != nil {
		p.crop = m["CropBox"]
	}
	if m["Rotate"] != nil {
		p.rotation = int(d.num(m["Rotate"]))
	}
	switch d.get(m["Type"]) {
	case types.Name("Pages"):
		count := d.num(m["Count"])
		start := len(*pages)
		if count > 200 {
			panic(ErrTooBig)
		}
		for _, kid := range d.array(m["Kids"]) {
			d.walk(kid, p, depth+1, pages)
		}
		if float64(len(*pages)-start) != count {
			panic(ErrUnreadable)
		}
	case types.Name("Page"):
		if len(*pages) >= 200 {
			panic(ErrTooBig)
		}
		p.annots = m["Annots"]
		p.contents = m["Contents"]
		p.userUnit = 1
		if m["UserUnit"] != nil {
			p.userUnit = d.num(m["UserUnit"])
			if !(p.userUnit > 0 && p.userUnit <= 75000) {
				panic(ErrUnreadable)
			}
		}
		*pages = append(*pages, p)
	default:
		panic(ErrUnreadable)
	}
}

func (d *document) layers(all types.Dict) {
	cfg := d.dict(all["D"])
	for _, k := range []string{"OCGs", "ON", "OFF"} {
		src := cfg
		if k == "OCGs" {
			src = all
		}
		for _, o := range d.array(src[k]) {
			d.work++
			d.check()
			d.hidden[o] = k == "OFF" || k == "OCGs" && d.get(cfg["BaseState"]) == types.Name("OFF")
		}
	}
	if cfg["AS"] != nil {
		for o := range d.hidden {
			if d.get(d.dict(d.dict(d.dict(o)["Usage"])["View"])["ViewState"]) == types.Name("OFF") {
				d.hidden[o] = true
			}
		}
	}
}
