package main

import (
	"strings"
	"unicode"
)

// Seule la pagination des en-têtes et pieds change à chaque page.
type textSpan struct{ start, end int }
type wordField struct {
	textSpan
	kind string
}

// Le bilan décrit les éléments présents dans Word, même quand aucun
// résultat n'a été enregistré ou que le moteur ne les a pas imprimés.
type wordFeatures struct {
	symbols, boxes, math, hyphens, tabs, controls, ruby, datesInText, fallback bool
	characters, punctuation, unusualStyles                                     bool
	toc, numbering, references, dates, calculated, pagination                  bool
}

func (f *wordFeatures) field(code string) {
	parts := strings.Fields(code)
	if len(parts) == 0 {
		f.calculated = true
		return
	}
	kind, _, _ := strings.Cut(parts[0], "\\")
	switch strings.ToUpper(kind) {
	case "TOC":
		f.toc = true
	case "REF", "PAGEREF", "NOTEREF", "STYLEREF":
		f.references = true
	case "DATE", "TIME", "CREATEDATE", "SAVEDATE", "PRINTDATE", "EDITTIME":
		f.dates = true
	case "PAGE", "NUMPAGES", "SECTIONPAGES":
		f.pagination = true
	case "LISTNUM", "AUTONUM", "AUTONUMLGL", "AUTONUMOUT", "SEQ":
		f.numbering = true
	default:
		f.calculated = true
	}
}
func (f wordFeatures) notice() string {
	var names []string
	if f.punctuation {
		names = append(names, "ponctuation et signes comme % ignorés dans la comparaison des mots")
	}
	if f.characters {
		names = append(names, "symboles saisis comme caractères")
	}
	if f.unusualStyles {
		names = append(names, "styles ou numérotation dans une partie non reconnue")
	}
	if f.symbols {
		names = append(names, "symboles Word")
	}
	if f.boxes {
		names = append(names, "cases à cocher")
	}
	if f.math {
		names = append(names, "équations et signes mathématiques")
	}
	if f.hyphens {
		names = append(names, "trait d’union et césures")
	}
	if f.tabs {
		names = append(names, "tabulations positionnées")
	}
	if f.controls {
		names = append(names, "valeurs des contrôles de formulaire")
	}
	if f.ruby {
		names = append(names, "annotations phonétiques")
	}
	if f.datesInText {
		names = append(names, "chiffres de date automatiques")
	}
	if f.fallback {
		names = append(names, "contenu de remplacement")
	}
	if f.toc {
		names = append(names, "sommaire")
	}
	if f.numbering {
		names = append(names, "numérotation automatique")
	}
	if f.references {
		names = append(names, "renvois")
	}
	if f.dates {
		names = append(names, "dates")
	}
	if f.calculated {
		names = append(names, "champs calculés ou non reconnus")
	}
	if f.pagination {
		names = append(names, "numérotation des pages")
	}
	if len(names) == 0 {
		return ""
	}
	return " Éléments non vérifiés intégralement (" + strings.Join(names, ", ") + ")."
}

type automatic struct {
	features                   wordFeatures
	fields                     []wordField
	styles, basedOn            map[string]string
	usedStyles, numberedStyles map[string]bool
}

type fieldReader struct {
	prefix, style string
	pending       bool
	depth         int
	field         wordField
}

func (r *fieldReader) instruction(s string) error {
	if len(r.prefix) < 64 {
		s0 := s
		if r.prefix == "" {
			s0 = strings.TrimLeftFunc(s0, unicode.IsSpace)
		}
		r.prefix += s0[:min(64-len(r.prefix), len(s0))]
	}
	if len(r.prefix) >= 3 && strings.EqualFold(r.prefix[:3], "DDE") {
		return refused("champ DDE")
	}
	return nil
}

func (r *fieldReader) result(i *inspection, name string) {
	r.pending = false
	code := r.prefix
	r.prefix = ""
	i.features.field(code)
	if r.depth != 1 || (i.roles[name] != "hdr" && i.roles[name] != "ftr") {
		return
	}
	parts := strings.Fields(code)
	if len(parts) > 0 {
		switch kind := strings.ToUpper(parts[0]); kind {
		case "PAGE", "NUMPAGES":
			r.field = wordField{textSpan{i.text.Len(), 0}, kind}
		}
	}
}

func (r *fieldReader) finish(i *inspection) {
	if r.depth == 0 {
		return
	}
	r.depth--
	if r.depth == 0 && r.field.kind != "" {
		if i.text.Len() == r.field.start {
			i.text.WriteByte(' ')
		}
		r.field.end = i.text.Len()
		i.fields = append(i.fields, r.field)
		r.field = wordField{}
	}
}

func (r *fieldReader) open(i *inspection, name, tag string, a map[string]string) {
	val := a["val"]
	if i.roles[name] == "numbering" {
		if tag == "pstyle" {
			i.numberedStyles[val] = true
		}
		return
	}
	if i.roles[name] == "styles" {
		if tag == "style" {
			r.style = a["styleid"]
		}
		if tag == "style" && a["default"] != "" && !off(a["default"]) && a["type"] == "paragraph" {
			i.usedStyles[r.style] = true
		}
		if tag == "basedon" {
			i.basedOn[r.style] = val
		}
		if tag == "numid" && r.style == "" && val != "" && val != "0" {
			i.features.numbering = true
		}
		if tag == "numid" && r.style != "" {
			if i.styles == nil {
				i.styles = map[string]string{}
			}
			i.styles[r.style] = val
		}
		return
	}
	if !i.usedStories[name] {
		return
	}
	switch tag {
	case "numpr", "numid", "footnotereference", "endnotereference":
		i.features.numbering = true
	case "date", "datelong", "dateshort", "daylong", "dayshort", "monthlong", "monthshort", "yearlong", "yearshort":
		i.features.dates = true
	case "pgn":
		i.features.pagination = true
	case "pstyle", "docpartgallery":
		if tag == "pstyle" {
			i.usedStyles[val] = true
		}
		style := strings.ToLower(val)
		if strings.HasPrefix(style, "toc") || strings.Contains(style, "table of contents") || strings.Contains(style, "sommaire") || strings.Contains(style, "table des matières") {
			i.features.toc = true
		}
	case "placeholder":
		if a["val"] != "" {
			i.placeholders[a["val"]] = true
		}
	case "docpart":
		if val != "" {
			i.placeholders[val] = true
		}
	case "fldsimple":
		r.depth++
		r.result(i, name)
	case "fldchar":
		switch strings.ToLower(a["fldchartype"]) {
		case "begin":
			if r.prefix != "" {
				r.result(i, name)
			}
			r.depth++
			r.pending = true
		case "separate":
			r.result(i, name)
		case "end":
			if r.pending || r.prefix != "" {
				r.result(i, name)
			}
			r.finish(i)
		default:
			i.features.calculated = true
		}
	}
}

// Le ZIP peut placer les définitions après le texte. Ne signaler que les
// styles utilisés ou hérités, et ne suivre chaque lien qu'une seule fois.
func (i *inspection) checkStyles() {
	seen := map[string]bool{}
	for name := range i.usedStyles {
		for name != "" && !seen[name] {
			if i.ctx.Err() != nil {
				return
			}
			seen[name] = true
			if id, ok := i.styles[name]; ok && id == "0" {
				break
			}
			if i.styles[name] != "" || i.numberedStyles[name] {
				i.features.numbering = true
				return
			}
			name = i.basedOn[name]
		}
	}
}
