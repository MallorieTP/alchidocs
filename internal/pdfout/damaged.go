package pdfout

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Damaged dit si une page d'un PDF reçu perdrait quelque chose une fois réunie à d'autres.
// pdfcpu ne refuse pas ce qu'il n'a pas su lire : il met une page blanche à la place,
// laisse une image de côté, coupe un flux, et une fois sur deux son journal n'en dit rien.
// Le contrôle porte donc sur ce qu'il a lu, avant qu'il ne le répare. À n'appeler que sur un
// PDF dont il a su compter les pages. Ce qu'il change ensuite se voit dans le PDF réuni :
// voir faithful.
func Damaged(ctx context.Context, pdf []byte) bool {
	damaged, _, _ := inspect(ctx, pdf)
	return damaged
}

// inspect dit si un PDF est abîmé, au sens de Damaged, s'il a des champs à remplir, et s'il
// porte un formulaire, même fait de signatures seules.
func inspect(ctx context.Context, pdf []byte) (damaged, fields, form bool) {
	defer func() { // la validation de pdfcpu ne rattrape pas ses propres fautes
		if recover() != nil {
			damaged = true
		}
	}()
	doc, err := api.ReadContext(ctx, newReader(ctx, pdf), configuration())
	// pdfcpu ne limite pas les numéros d'objet d'une table qu'il refait, et réserve à la réunion
	// une place pour chacun : un seul numéro géant épuiserait la mémoire.
	if err != nil || *doc.Size < 1 || *doc.Size > maxObjects { // moins de 1 : le plus grand entier, plus un
		return true, false, false
	}
	c := checker{ctx: ctx, doc: doc, pdf: pdf, seen: map[int]bool{}, listed: map[int]bool{}, budget: 16 << 20}
	if !c.objects() || !c.pages() || !c.allForms() || c.byXFA() {
		return true, false, false
	}
	catalog, _ := doc.Catalog()
	form = c.boxes || catalog["AcroForm"] != nil
	return api.ValidateContext(ctx, doc) != nil, c.fields, form
}

type checker struct {
	ctx    context.Context
	doc    *model.Context
	pdf    []byte
	seen   map[int]bool // objets déjà contrôlés : chacun ne l'est qu'une fois
	forms  []form       // formulaires trouvés, à contrôler
	listed map[int]bool // ceux qui sont ou ont été dans forms
	budget int64        // octets de contenu, décompressés, qui restent à regarder
	values int          // valeurs vues dans les objets
	boxes  bool         // une page a un champ de formulaire, quel qu'il soit
	fields bool         // une page a un champ à remplir
}

var (
	objectHeader = regexp.MustCompile(`^\s*\d+\s+\d+\s+obj\s*`)
	// Ce que peut porter une page blanche, elle et ses ressources.
	blankEntry = regexp.MustCompile(`^(Type|Parent|\w+Box|Rotate|UserUnit|Resources|Annots|Group|Tabs|StructParents|LastModified|Metadata|PieceInfo|Thumb|ID|PZ|B|Dur|Trans|AA|AF|BoxColorInfo|SeparationInfo|VP|` +
		`ExtGState|Font|ProcSets?|Properties|ColorSpace|Pattern|Shading|Encoding)$`)
	drawn   = regexp.MustCompile(`/([^\s/<>()\[\]{}%]*)\s+Do\b`)
	written = regexp.MustCompile(`/([^\s/<>()\[\]{}%]*)\s+[-+.\d]+\s+Tf\b`)
	// Un texte ou une image dans le contenu peut ressembler à un dessin.
	textOrImage = regexp.MustCompile(`\(|\bBI\b`)
)

// raw rend ce qui suit l'en-tête d'un objet dans le fichier ; vide s'il est dans un flux
// compressé.
func (c *checker) raw(entry *model.XRefTableEntry) []byte {
	if entry == nil || entry.Offset == nil {
		return nil
	}
	// Des octets placés avant le PDF décalent toutes les adresses.
	for _, at := range []int64{*entry.Offset, *entry.Offset + c.doc.Read.RepairOffset} {
		if at > 0 && at < int64(len(c.pdf)) {
			text := c.pdf[at:]
			if header := objectHeader.Find(text[:min(len(text), 4<<10)]); header != nil {
				return text[len(header):]
			}
		}
	}
	return nil
}

// objects dit si chaque objet a été lu, et chaque flux en entier, et si tout ce qu'ils
// citent existe : une référence sans objet désignerait, une fois les PDF réunis, l'objet
// d'un autre.
func (c *checker) objects() bool {
	for number, entry := range c.doc.Table {
		if entry == nil {
			continue
		}
		if c.ctx.Err() != nil {
			return false
		}
		if entry.Generation != nil && *entry.Generation > 65535 {
			return false // pdfcpu l'écrirait tronquée : tout le PDF réuni serait illisible
		}
		if entry.Free {
			continue
		}
		// Un objet rangé dans un flux compressé n'est lu qu'à la demande.
		if o, err := c.doc.Dereference(*types.NewIndirectRef(number, 0)); err != nil || !c.refs(o) {
			return false
		}
		if entry.Offset == nil || *entry.Offset == 0 {
			continue
		}
		if !legible(c.raw(entry)) {
			return false
		}
		switch o := entry.Object.(type) {
		case types.ObjectStreamDict: // les objets qu'il contient
			if o.DecodeWithLimit(c.doc.Conf.DecodeLimit()) != nil || !legible(o.Content[min(o.FirstObjOffset, len(o.Content)):]) {
				return false
			}
		case nil: // illisible, s'il n'est pas vraiment « null »
			if !bytes.HasPrefix(c.raw(entry), []byte("null")) {
				return false
			}
		case types.StreamDict:
			if !c.whole(o) {
				return false
			}
		}
	}
	return true
}

// numeral est un nombre que pdfcpu sait lire. Il prend les autres (« 50-3 », « 5e1 ») pour
// rien, et un entier géant pour 0 : le dessin se déplacerait, ou disparaîtrait.
var numeral = regexp.MustCompile(`^[-+]?(\d+\.?\d*|\.\d+)$`)

// legible dit si pdfcpu sait lire tous les nombres d'un objet. text peut continuer après lui.
func legible(text []byte) bool {
	const special = " \t\r\n\f\x00()<>[]{}/%"
	depth := 0 // parenthèses ouvertes : on est dans un texte
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case depth > 0 && c == '\\':
			i++
		case c == '(':
			depth++
		case depth > 0:
			if c == ')' {
				depth--
			}
		case c == '%': // un commentaire
			for i < len(text) && text[i] != '\r' && text[i] != '\n' {
				i++
			}
		case c == '<' && !bytes.HasPrefix(text[i+1:], []byte("<")) && !bytes.HasSuffix(text[:i], []byte("<")): // un texte en hexadécimal
			for i < len(text) && text[i] != '>' {
				i++
			}
		case c == '/' || strings.IndexByte(special, c) < 0: // un nom, ou un mot
			start := i
			for i+1 < len(text) && strings.IndexByte(special, text[i+1]) < 0 {
				i++
			}
			word, last := bytes.CutSuffix(text[start:i+1], []byte("endobj"))
			if strings.IndexByte("+-.0123456789", c) >= 0 {
				if _, err := strconv.Atoi(string(word)); err != nil && (!numeral.Match(word) || !bytes.Contains(word, []byte("."))) {
					return false
				}
			}
			if last || bytes.HasPrefix(word, []byte("stream")) {
				return true
			}
		}
	}
	return true
}

// refs dit si tous les objets que o cite sont dans la table, et si pdfcpu a la place de les
// renuméroter : il lui faut près de 500 octets par valeur d'une liste, et une liste de
// millions de zéros tient, compressée, dans un petit fichier.
func (c *checker) refs(o types.Object) bool {
	for todo := []types.Object{o}; len(todo) > 0; {
		if c.values++; c.values > 50*maxObjects || len(todo) > 5*maxObjects {
			return false
		}
		o := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if sd, ok := o.(types.StreamDict); ok {
			o = sd.Dict
		}
		switch o := o.(type) {
		case types.IndirectRef:
			if c.doc.Table[o.ObjectNumber.Value()] == nil {
				return false
			}
		case types.Dict:
			for _, value := range o {
				todo = append(todo, value)
			}
		case types.Array:
			todo = append(todo, o...)
		}
	}
	return true
}

// whole dit si un flux a toutes ses données. pdfcpu croit la longueur écrite : trop courte,
// elle les coupe, et leur fin n'est plus à sa place.
func (c *checker) whole(sd types.StreamDict) bool {
	if c.doc.Encrypt != nil { // déchiffré, un flux n'a plus la longueur qu'il a dans le fichier
		return true
	}
	after := c.pdf[min(int64(len(c.pdf)), sd.StreamOffset+int64(len(sd.Raw))):]
	// Des blancs de trop ne manquent à personne. Au-delà de quelques-uns, ce serait l'image.
	start := after[:min(len(after), 64)]
	after = after[len(start)-len(bytes.TrimLeft(start, " \t\r\n\f\x00")):]
	return bytes.Contains(after[:min(len(after), 12)], []byte("endstream")) || // à trois octets près
		bytes.Contains(after[:min(len(after), 20)], []byte("endobj")) || // le mot « endstream » est abîmé
		bytes.Contains(sd.Raw[max(0, len(sd.Raw)-40):], []byte("endstream")) // un peu trop longue : rien ne manque
}

// node est un nœud de l'arbre des pages : une page, ou un groupe de pages.
type node struct {
	object    int
	dict      types.Dict
	resources types.Object // les siennes, ou celles dont il hérite
}

// pages dit si toutes les pages sont là, avec ce qu'elles montrent.
func (c *checker) pages() bool {
	catalog, err := c.doc.Catalog()
	if err != nil {
		return false
	}
	root, err := c.doc.DereferenceDict(catalog["Pages"])
	if err != nil {
		return false
	}
	for todo := []node{{dict: root}}; len(todo) > 0; {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if own, found := n.dict["Resources"]; found {
			if !c.named(own) {
				return false
			}
			n.resources = own
		}
		kids, _ := c.doc.DereferenceArray(n.dict["Kids"])
		if kids == nil && !c.page(n) {
			return false
		}
		for _, kid := range kids {
			ref, ok := kid.(types.IndirectRef)
			if !ok {
				return false
			}
			object := ref.ObjectNumber.Value()
			if c.seen[object] {
				continue
			}
			c.seen[object] = true
			dict, err := c.doc.DereferenceDict(ref)
			if err != nil || len(dict) == 0 {
				return false
			}
			todo = append(todo, node{object, dict, n.resources})
		}
	}
	return true
}

// named dit si tout ce que des ressources nomment existe, polices et images comprises. Les
// formulaires sont ajoutés à forms.
func (c *checker) named(o types.Object) bool {
	if ref, ok := o.(types.IndirectRef); ok {
		if c.seen[ref.ObjectNumber.Value()] {
			return true
		}
		c.seen[ref.ObjectNumber.Value()] = true
	}
	resources, err := c.doc.DereferenceDict(o)
	if err != nil || resources == nil {
		return false
	}
	for kind, o := range resources {
		names, err := c.doc.Dereference(o)
		if err != nil || names == nil && kind != "ProcSet" { // ProcSet ne sert plus à rien
			return false
		}
		list, _ := names.(types.Dict)
		for _, o := range list {
			ref, _ := o.(types.IndirectRef)
			o, err := c.doc.Dereference(o)
			sd, stream := o.(types.StreamDict)
			if err != nil || o == nil || kind == "XObject" && !stream || kind == "Font" && stream {
				return false
			}
			if kind != "XObject" {
				continue
			}
			switch subtype, _ := c.doc.Dereference(sd.Dict["Subtype"]); subtype {
			case types.Name("Image"), types.Name("PS"):
			case types.Name("Form"):
				if object := ref.ObjectNumber.Value(); !c.listed[object] {
					c.listed[object] = true
					c.forms = append(c.forms, form{sd, resources})
				}
			default:
				return false
			}
		}
	}
	return true
}

// form est un dessin rangé dans un objet à part, qu'une page ou un autre formulaire reprend.
type form struct {
	types.StreamDict
	user types.Dict // les ressources où il est nommé
}

// allForms dit si chaque formulaire a ce qu'il dessine, y compris ceux que d'autres nomment.
func (c *checker) allForms() bool {
	for len(c.forms) > 0 {
		if c.ctx.Err() != nil {
			return false
		}
		f := c.forms[len(c.forms)-1]
		c.forms = c.forms[:len(c.forms)-1]
		own, found := f.Dict["Resources"]
		if found && !c.named(own) {
			return false
		}
		content, _, damaged := c.content(&f.StreamDict)
		resources := f.user // un vieux formulaire peut employer celles-là, sans en avoir
		if found {
			resources, _ = c.doc.DereferenceDict(own)
		} else if damaged || !c.has(written, content, resources["Font"]) {
			return false
		}
		if !textOrImage.Match(content) && !c.has(drawn, content, resources["XObject"]) {
			return false
		}
	}
	return true
}

// has dit si tous les noms que use trouve dans un contenu sont dans names.
func (c *checker) has(use *regexp.Regexp, content []byte, names types.Object) bool {
	list, _ := c.doc.DereferenceDict(names)
	for _, name := range use.FindAllSubmatch(content, 1000) {
		if decoded, _ := types.DecodeName(string(name[1])); list[decoded] == nil {
			return false
		}
	}
	return true
}

// page dit si une page a son contenu, et ce contenu les images qu'il dessine.
func (c *checker) page(n node) bool {
	if c.ctx.Err() != nil {
		return false
	}
	c.widgets(n.dict)
	contents, found := n.dict["Contents"]
	if !found {
		return c.blank(n)
	}
	resources, _ := c.doc.DereferenceDict(n.resources)
	parts, err := c.doc.DereferenceArray(contents)
	if err != nil { // un seul flux
		parts = types.Array{contents}
	}
	for _, part := range parts {
		sd, _, err := c.doc.DereferenceStreamDict(part)
		if err != nil || sd == nil || c.ctx.Err() != nil {
			return false
		}
		content, whole, _ := c.content(sd)
		if resources == nil && (!whole || bytes.Contains(content, []byte("/"))) { // elle en nomme une
			return false
		}
		if !textOrImage.Match(content) && !c.has(drawn, content, resources["XObject"]) {
			return false
		}
	}
	return parts != nil
}

// widgets note les champs de formulaire d'une page. Une signature, ou un bouton qui ne fait que
// lancer une action, comme « Imprimer », ne se remplit pas.
func (c *checker) widgets(page types.Dict) {
	d := drawing{Context: c.doc}
	for _, a := range d.annotations(page) {
		if d.get(a["Subtype"]) == types.Name("Widget") {
			kind := d.get(d.field(a, "FT"))
			flags, _ := number(d.get(d.field(a, "Ff")))
			c.boxes = true
			c.fields = c.fields || kind != types.Name("Sig") && (kind != types.Name("Btn") || int(flags)&(1<<16) == 0)
		}
	}
}

// byXFA dit si les pages sont dessinées par l'ancien formulaire d'Adobe (XFA) : la seule page
// du PDF demande d'attendre, et pdfcpu retire le reste. Un XFA ordinaire double de vrais champs.
func (c *checker) byXFA() bool {
	d := drawing{Context: c.doc}
	catalog, _ := c.doc.Catalog()
	return d.get(catalog["NeedsRendering"]) == types.Boolean(true) ||
		d.get(d.dict(catalog["AcroForm"])["XFA"]) != nil && !c.boxes
}

// content rend le contenu d'un flux de page, décompressé. S'il est trop gros pour être
// regardé en entier (whole faux), seul son début est rendu, ou rien. damaged : il ne se
// décompresse pas.
func (c *checker) content(sd *types.StreamDict) (content []byte, whole, damaged bool) {
	limit := min(c.budget, 1<<20)
	if limit <= 0 {
		return nil, false, false
	}
	if sd.DecodeWithLimit(limit) == nil && int64(len(sd.Content)) <= limit {
		c.budget -= int64(len(sd.Content))
		return sd.Content, true, false
	}
	c.budget -= limit
	content, err := sd.DecodeLengthWithLimit(limit, limit)
	return content, false, err != nil && !errors.Is(err, filter.ErrDecodeLimitExceeded)
}

// blank dit si une page sans contenu est vraiment une page blanche. pdfcpu saute sans rien
// dire ce qu'il ne comprend pas dans un dictionnaire : le contenu a pu s'y perdre.
func (c *checker) blank(n node) bool {
	own, _ := c.doc.DereferenceDict(n.dict["Resources"])
	for _, dict := range []types.Dict{n.dict, own} {
		for entry := range dict {
			if !blankEntry.MatchString(entry) {
				return false
			}
		}
	}
	text := c.raw(c.doc.Table[n.object])
	text, _, _ = bytes.Cut(text[:min(len(text), 4<<10)], []byte("endobj"))
	return !bytes.Contains(text, []byte("Contents"))
}
