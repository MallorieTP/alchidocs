package pdfout

import (
	"bytes"
	"context"
	"math"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// En validant puis en réunissant des PDF, pdfcpu change parfois ce qu'ils montrent sans rien
// dire : une police annulée, un tampon retiré, un champ sans son formulaire, un calque
// masqué qui réapparaît… Le contrôle de fidélité ne cherche pas ces cas un à un : il relit
// le PDF réuni et compare, page par page et de proche en proche, tout ce qui la dessine à ce
// que montrait le PDF reçu. Les deux sont lus de la même façon, sans la validation.

// part est un des PDF à réunir : un PDF reçu, ou la page d'une image.
type part struct {
	pdf    []byte
	source int // celle dont il vient
}

// DamagedError est ErrDamaged, et dit quelle source ne peut être reprise.
type DamagedError struct {
	Source int  // -1 si on ne sait pas
	form   bool // un champ y serait dessiné d'après un autre formulaire
}

func (e *DamagedError) Error() string        { return ErrDamaged.Error() }
func (e *DamagedError) Is(target error) bool { return target == ErrDamaged }

// FormsError est ErrForms, et dit quelles sources sont des formulaires.
type FormsError struct{ Sources []int }

func (e *FormsError) Error() string        { return ErrForms.Error() }
func (e *FormsError) Is(target error) bool { return target == ErrForms }

// faithful rend une DamagedError si une page de parts n'est pas dans merged telle qu'elle
// était, ou si merged n'a pas ce nombre de pages.
func faithful(ctx context.Context, parts []part, merged []byte, pages int) (err error) {
	source := -1
	defer func() { // pdfcpu ne rattrape pas toutes ses fautes
		if recover() != nil {
			err = &DamagedError{Source: source}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	out, err := readDrawing(ctx, merged, len(parts)+1)
	if err != nil {
		return &DamagedError{Source: source}
	}
	left := pages
	for _, p := range parts {
		source = p.source
		in, err := readDrawing(ctx, p.pdf, 1)
		if err != nil {
			return &DamagedError{Source: source}
		}
		c := comparison{ctx: ctx, a: in, b: out, seen: map[pair]bool{}}
		for page := in.next(); page != nil; page = in.next() {
			if !c.page(page, out.next()) {
				return &DamagedError{source, c.form}
			}
			left--
		}
	}
	if left != 0 || out.next() != nil || out.count() != pages {
		return &DamagedError{Source: -1}
	}
	return nil
}

// drawing est un PDF lu sans être validé.
type drawing struct {
	*model.Context
	ctx    context.Context
	open   []branch     // les nœuds de l'arbre des pages en cours de lecture
	nodes  int          // ce qu'il peut encore en lire : un arbre piégé ne finirait pas
	form   types.Dict   // /AcroForm, le formulaire
	hidden map[int]bool // les calques : lesquels sont masqués
}

// branch est une page, ou un groupe de pages, avec les entrées dont héritent les suivants.
type branch struct {
	id        int // son numéro d'objet
	resources int // le numéro de celle dont viennent ses ressources
	dict      types.Dict
	inherited [len(inheritable)]types.Object
	kids      types.Array // ceux qui restent à lire
}

var inheritable = [...]string{"Resources", "MediaBox", "CropBox", "Rotate"}

// readDrawing lit un PDF, qui peut avoir times fois plus d'objets qu'un PDF reçu.
func readDrawing(ctx context.Context, pdf []byte, times int) (*drawing, error) {
	conf := configuration()
	conf.Limits.MaxObjectCount *= times
	conf.Limits.MaxXRefEntries *= times
	doc, err := api.ReadContext(ctx, newReader(ctx, pdf), conf)
	if err != nil {
		return nil, err
	}
	// pdfcpu a copié tous les flux : ceux qui sont tels quels dans pdf n'ont pas à l'être.
	for _, entry := range doc.Table {
		if entry == nil {
			continue
		}
		if sd, ok := entry.Object.(types.StreamDict); ok {
			start := min(max(sd.StreamOffset, 0), int64(len(pdf)))
			if same := pdf[start:min(int64(len(pdf)), start+int64(len(sd.Raw)))]; bytes.Equal(same, sd.Raw) {
				sd.Raw = same
				entry.Object = sd
			}
		}
	}
	catalog, err := doc.Catalog()
	if err != nil {
		return nil, err
	}
	d := &drawing{Context: doc, ctx: ctx, nodes: maxObjects * times * 2, hidden: map[int]bool{}}
	d.form = d.dict(catalog["AcroForm"])
	d.open = []branch{{kids: types.Array{catalog["Pages"]}}}
	d.layers(d.dict(catalog["OCProperties"]))
	return d, nil
}

// get rend l'objet que désigne o, nil s'il n'existe pas.
func (d *drawing) get(o types.Object) types.Object {
	for range 10 { // une référence peut désigner une autre référence
		if _, ok := o.(types.IndirectRef); !ok {
			return o
		}
		var err error
		if o, err = d.Dereference(o); err != nil {
			return nil
		}
	}
	return nil
}

func (d *drawing) dict(o types.Object) types.Dict {
	dict, _ := d.get(o).(types.Dict)
	return dict
}

func (d *drawing) array(o types.Object) types.Array {
	list, _ := d.get(o).(types.Array)
	return list
}

// layers note les calques masqués, d'après les réglages du PDF.
func (d *drawing) layers(all types.Dict) {
	settings := d.dict(all["D"])
	each := func(list types.Object, hidden func(ref types.IndirectRef) bool) {
		for _, o := range d.array(list) {
			if ref, ok := o.(types.IndirectRef); ok {
				d.hidden[ref.ObjectNumber.Value()] = hidden(ref)
			}
		}
	}
	off := d.get(settings["BaseState"]) == types.Name("OFF")
	each(all["OCGs"], func(types.IndirectRef) bool { return off })
	each(settings["ON"], func(types.IndirectRef) bool { return false })
	each(settings["OFF"], func(types.IndirectRef) bool { return true })
	if settings["AS"] != nil { // selon l'usage : à l'écran, à l'impression
		each(all["OCGs"], func(ref types.IndirectRef) bool {
			view := d.dict(d.dict(d.dict(ref)["Usage"])["View"])
			return d.hidden[ref.ObjectNumber.Value()] || d.get(view["ViewState"]) == types.Name("OFF")
		})
	}
}

// count rend le nombre de pages annoncé : des lecteurs s'y fient.
func (d *drawing) count() int {
	catalog, _ := d.Catalog()
	n, _ := number(d.get(d.dict(catalog["Pages"])["Count"]))
	return int(n)
}

// next rend la page suivante, nil après la dernière.
func (d *drawing) next() *branch {
	for len(d.open) > 0 {
		group := &d.open[len(d.open)-1]
		if len(group.kids) == 0 {
			d.open = d.open[:len(d.open)-1]
			continue
		}
		if d.nodes--; d.nodes < 0 {
			return nil
		}
		n := branch{id: maxObjects + d.nodes, dict: d.dict(group.kids[0]), resources: group.resources, inherited: group.inherited}
		if ref, ok := group.kids[0].(types.IndirectRef); ok {
			n.id = ref.ObjectNumber.Value()
		}
		group.kids = group.kids[1:]
		for i, name := range inheritable {
			if own := d.get(n.dict[name]); own != nil {
				if n.inherited[i] = n.dict[name]; name == "Resources" {
					n.resources = n.id
				}
			}
		}
		if n.kids = d.array(n.dict["Kids"]); n.kids == nil {
			return &n
		}
		d.open = append(d.open, n)
	}
	return nil
}

// comparison compare ce que dessinent a, un PDF reçu, et b, le PDF réuni.
type comparison struct {
	ctx   context.Context
	a, b  *drawing
	seen  map[pair]bool // ce qui est déjà comparé
	todo  []couple      // ceux qui restent à comparer
	steps int
	depth int
	form  bool // la différence vient des réglages du formulaire
}

// pair désigne deux choses de même sorte par leurs numéros.
type pair struct {
	kind string
	a, b int
}

type couple struct {
	a, b types.IndirectRef
	name string // l'entrée où ils ont été trouvés
}

// page dit si deux pages sont dessinées de la même façon.
func (c *comparison) page(p, q *branch) bool {
	if q == nil || p.dict == nil || c.ctx.Err() != nil {
		return false
	}
	resources, box, crop, turn := 0, 1, 2, 3
	if c.first("ressources", p.resources, q.resources) && !c.value(p.inherited[resources], q.inherited[resources], "Resources") ||
		c.a.box(p.inherited[box], nil) != c.b.box(q.inherited[box], nil) ||
		c.a.box(p.inherited[crop], p.inherited[box]) != c.b.box(q.inherited[crop], q.inherited[box]) ||
		c.a.turn(p.inherited[turn]) != c.b.turn(q.inherited[turn]) ||
		!c.follow() {
		return false
	}
	return !c.first("page", p.id, q.id) || c.own(p.dict, q.dict) && c.follow()
}

// first dit si deux choses de même sorte n'ont pas encore été comparées, et le note. Une page
// peut être citée mille fois, mille pages hériter des mêmes ressources, un objet se citer
// lui-même : chaque couple n'est comparé qu'une fois.
func (c *comparison) first(kind string, a, b int) bool {
	at := pair{kind, a, b}
	if c.seen[at] {
		return false
	}
	c.seen[at] = true
	return true
}

// own compare ce qu'une page n'hérite pas.
func (c *comparison) own(p, q types.Dict) bool {
	if !c.value(p["UserUnit"], q["UserUnit"], "") || !c.value(p["Group"], q["Group"], "") {
		return false
	}
	if !c.values(c.a.contents(p), c.b.contents(q)) {
		return false
	}
	shown, kept := c.a.annotations(p), c.b.annotations(q)
	if len(shown) != len(kept) {
		return false
	}
	for i := range shown {
		if c.ctx.Err() != nil || !c.annotation(shown[i], kept[i]) {
			return false
		}
	}
	return true
}

// follow compare les objets notés dans todo, et ceux qu'ils citent.
func (c *comparison) follow() bool {
	for len(c.todo) > 0 {
		next := c.todo[len(c.todo)-1]
		c.todo = c.todo[:len(c.todo)-1]
		if !c.object(next.a, next.b, next.name) {
			return false
		}
	}
	return true
}

// box rend un cadre, ou missing s'il n'y en a pas, quel que soit l'ordre de ses coins.
func (d *drawing) box(o, missing types.Object) (box [4]float64) {
	list := d.array(o)
	if len(list) != 4 {
		list = d.array(missing)
	}
	if len(list) != 4 {
		return box
	}
	for i := range box {
		box[i], _ = number(d.get(list[i]))
	}
	return [4]float64{min(box[0], box[2]), min(box[1], box[3]), max(box[0], box[2]), max(box[1], box[3])}
}

// turn rend la rotation d'une page, de 0 à 359 degrés.
func (d *drawing) turn(o types.Object) int {
	angle, _ := number(d.get(o))
	return (int(angle)%360 + 360) % 360
}

func number(o types.Object) (float64, bool) {
	switch o := o.(type) {
	case types.Integer:
		return float64(o), true
	case types.Float:
		return float64(o), true
	}
	return 0, false
}

// contents rend les flux qui font le contenu d'une page, sans ceux qui sont vides : pdfcpu
// les retire.
func (d *drawing) contents(page types.Dict) (list types.Array) {
	all := d.array(page["Contents"])
	if all == nil {
		all = types.Array{page["Contents"]}
	}
	for _, o := range all {
		if d.ctx.Err() != nil {
			break
		}
		sd, ok := d.get(o).(types.StreamDict)
		if ok && len(sd.Raw) < 100 && sd.DecodeWithLimit(1<<20) == nil && len(sd.Content) == 0 {
			continue
		}
		if ok || d.get(o) != nil {
			list = append(list, o)
		}
	}
	return list
}

// annotations rend les annotations d'une page : tampons, notes, champs… Une fenêtre de note
// (Popup) ne s'ouvre que d'un clic.
func (d *drawing) annotations(page types.Dict) (list []types.Dict) {
	for _, o := range d.array(page["Annots"]) {
		if a := d.dict(o); a != nil && d.get(a["Subtype"]) != types.Name("Popup") {
			list = append(list, a)
		}
	}
	return list
}

var (
	// placed : où, et si, une annotation se montre.
	placed = []string{"Subtype", "Rect", "F", "AS", "OC", "BM"}
	// traced : d'après quoi les lecteurs dessinent une annotation sans apparence.
	traced = []string{"Border", "BS", "BE", "C", "IC", "CA", "ca", "LE", "L", "LL", "LLE", "LLO", "Cap", "CO", "CP", "IT", "Vertices",
		"InkList", "Path", "QuadPoints", "CL", "RD", "DS", "RC", "Contents", "Sy", "Name", "MK"}
	// filled : d'après quoi ils dessinent un champ ; il peut le tenir de son parent, ou du
	// formulaire (DA et Q).
	filled = []string{"FT", "Ff", "V", "Opt", "MaxLen", "DA", "Q"}
)

// annotation dit si deux annotations se dessinent de la même façon.
func (c *comparison) annotation(p, q types.Dict) bool {
	for _, name := range placed {
		if !c.value(p[name], q[name], "") {
			return false
		}
	}
	look := c.a.dict(p["AP"])["N"]
	if !c.value(look, c.b.dict(q["AP"])["N"], "") {
		return false
	}
	drawn, widget := c.a.get(look) != nil, c.a.get(p["Subtype"]) == types.Name("Widget")
	if widget {
		// Sans formulaire, des lecteurs ne montrent plus aucun champ.
		if c.a.form != nil && c.b.form == nil {
			return false
		}
		if c.a.get(c.a.field(p, "FT")) == types.Name("Sig") { // les lecteurs ne dessinent pas une signature
			return true
		}
		// Ils redessinent les autres champs, par-dessus leur apparence, si le PDF le demande.
		redrawn := c.a.get(c.a.form["NeedAppearances"]) == types.Boolean(true)
		if redrawn != (c.b.get(c.b.form["NeedAppearances"]) == types.Boolean(true)) {
			c.form = true
			return false
		}
		drawn = drawn && !redrawn
	}
	if drawn {
		return true
	}
	for _, name := range traced {
		if !c.value(p[name], q[name], "") {
			return false
		}
	}
	if !widget {
		return true
	}
	if !c.follow() {
		return false
	}
	c.form = !c.fill(p, q) || !c.follow()
	return !c.form
}

// fill dit si le lecteur remplirait deux champs de la même façon : même valeur, même style, et
// la police que ce style cite, prise dans les ressources du formulaire.
func (c *comparison) fill(p, q types.Dict) bool {
	for _, name := range filled {
		if !c.value(c.a.field(p, name), c.b.field(q, name), "") {
			return false
		}
	}
	style, _ := text(c.a.get(c.a.field(p, "DA")))
	for _, font := range written.FindAllSubmatch(style, 10) {
		if name, _ := types.DecodeName(string(font[1])); !c.value(c.a.font(name), c.b.font(name), "") {
			return false
		}
	}
	return true
}

func (d *drawing) font(name string) types.Object {
	return d.dict(d.dict(d.form["DR"])["Font"])[name]
}

// field rend une entrée d'un champ, ou celle dont il hérite.
func (d *drawing) field(own types.Dict, name string) types.Object {
	for range 100 {
		if d.get(own[name]) != nil {
			return own[name]
		}
		if own = d.dict(own["Parent"]); own == nil {
			break
		}
	}
	if name == "DA" || name == "Q" {
		return d.form[name]
	}
	return nil
}

// value compare deux valeurs. name est l'entrée qui les porte, quand elle compte : voir
// entries. Deux références sont notées, et suivies plus tard.
func (c *comparison) value(x, y types.Object, name string) bool {
	if c.steps++; c.steps%4096 == 0 && c.ctx.Err() != nil {
		return false
	}
	p, ok := x.(types.IndirectRef)
	q, also := y.(types.IndirectRef)
	if !ok || !also {
		return c.same(c.a.get(x), c.b.get(y), name)
	}
	if len(c.seen) > 4*maxObjects {
		return false
	}
	if c.first("objet", p.ObjectNumber.Value(), q.ObjectNumber.Value()) {
		c.todo = append(c.todo, couple{p, q, name})
	}
	return true
}

// object compare deux objets. D'un calque, seul compte s'il est masqué.
func (c *comparison) object(p, q types.IndirectRef, name string) bool {
	if c.a.hidden[p.ObjectNumber.Value()] != c.b.hidden[q.ObjectNumber.Value()] {
		return false
	}
	if layer := types.Name("OCG"); c.a.get(c.a.dict(p)["Type"]) == layer {
		return c.b.get(c.b.dict(q)["Type"]) == layer
	}
	return c.same(c.a.get(p), c.b.get(q), name)
}

func (c *comparison) same(x, y types.Object, name string) bool {
	if c.depth++; c.depth > 1000 {
		return false
	}
	defer func() { c.depth-- }()
	if x == nil { // un dictionnaire vide n'en dit pas plus qu'une entrée absente
		x, y = y, x
	}
	switch x := x.(type) {
	case types.Dict:
		y, ok := y.(types.Dict)
		return (ok || len(x) == 0) && c.entries(x, y, name)
	case types.StreamDict:
		y, ok := y.(types.StreamDict)
		return ok && bytes.Equal(x.Raw, y.Raw) && c.entries(x.Dict, y.Dict, "stream")
	case types.Array:
		y, ok := y.(types.Array)
		return ok && c.values(x, y)
	case types.StringLiteral, types.HexLiteral:
		if x == y {
			return true
		}
		s, _ := text(x)
		t, ok := text(y)
		return ok && bytes.Equal(s, t)
	}
	if n, ok := number(x); ok { // pdfcpu écrit 12 décimales
		m, ok := number(y)
		return ok && math.Abs(n-m) <= 1e-9*max(1, math.Abs(n))
	}
	return x == y
}

// text rend les octets d'un texte, quelle que soit la façon dont il est écrit.
func text(o types.Object) ([]byte, bool) {
	var b []byte
	var err error
	switch o := o.(type) {
	case types.StringLiteral:
		b, err = types.Unescape(string(o))
	case types.HexLiteral:
		b, err = o.Bytes()
	default:
		return nil, false
	}
	return b, err == nil
}

func (c *comparison) values(x, y types.Array) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if !c.value(x[i], y[i], "") {
			return false
		}
	}
	return true
}

// kinds : les ressources qu'un dessin peut employer. Les autres ne servent plus, ou pas encore.
var kinds = map[string]bool{"ColorSpace": true, "ExtGState": true, "Font": true, "Pattern": true, "Properties": true, "Shading": true, "XObject": true}

// aside : ce qui, dans le dictionnaire d'un flux, ne se dessine pas.
var aside = map[string]bool{"Length": true, "Metadata": true, "PieceInfo": true, "LastModified": true, "StructParent": true, "StructParents": true}

// metrics : les mesures d'une police. PDF 2.0 les veut même pour les 14 polices que tous les
// lecteurs connaissent ; pdfcpu les ajoute alors, sans rien changer au dessin.
var metrics = map[string]bool{"FirstChar": true, "LastChar": true, "Widths": true, "FontDescriptor": true}

// entries compare deux dictionnaires. name dit s'ils ont une règle à part : « stream », celui
// d'un flux ; « Resources », des ressources ; « Properties », leur liste de propriétés, où
// seuls les calques se voient. Ailleurs, un nom ne veut rien dire : il peut être celui que le
// PDF donne à une police ou à une lettre.
func (c *comparison) entries(x, y types.Dict, name string) bool {
	// Un calque peut se montrer quand un autre est masqué, si le PDF règle ses calques.
	if len(c.a.hidden) > 0 && len(c.b.hidden) == 0 && c.a.inverse(x) {
		return false
	}
	entry := func(key string) bool {
		inside := ""
		switch {
		case name == "stream" && aside[key], name == "Resources" && !kinds[key]:
			return true
		case name == "Properties":
			if !c.a.layered(x[key]) && !c.b.layered(y[key]) {
				return true
			}
		case name == "Font" && c.a.misplaced(x[key]):
			return true
		case metrics[key] && x[key] == nil && x["Widths"] == nil && c.a.get(x["Subtype"]) == types.Name("Type1"):
			return true
		case name == "Resources", key == "Resources" && (name == "" || name == "stream"):
			inside = key
		}
		return c.value(x[key], y[key], inside)
	}
	for key := range x {
		if !entry(key) {
			return false
		}
	}
	for key := range y {
		if _, both := x[key]; !both && !entry(key) {
			return false
		}
	}
	return true
}

// misplaced dit si une entrée rangée avec les polices n'en est pas une : pdfcpu la retire.
func (d *drawing) misplaced(o types.Object) bool {
	font := d.dict(o)
	return font != nil && font["Subtype"] == nil && font["BaseFont"] == nil && d.get(font["Type"]) != types.Name("Font")
}

// inverse dit si un groupe de calques a une règle à lui : montré quand ils sont masqués, ou
// selon une formule.
func (d *drawing) inverse(group types.Dict) bool {
	rule := d.get(group["P"])
	return d.get(group["Type"]) == types.Name("OCMD") && (group["VE"] != nil || rule == types.Name("AllOff") || rule == types.Name("AnyOff"))
}

// layered dit si une propriété est un calque (OCG), ou un groupe de calques (OCMD).
func (d *drawing) layered(o types.Object) bool {
	if ref, ok := o.(types.IndirectRef); ok {
		if _, listed := d.hidden[ref.ObjectNumber.Value()]; listed { // son type peut manquer
			return true
		}
	}
	kind := d.get(d.dict(o)["Type"])
	return kind == types.Name("OCG") || kind == types.Name("OCMD")
}
