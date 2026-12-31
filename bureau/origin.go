package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// La recherche ne s'effectue qu'après un refus. Les valeurs lues ne sont
// jamais incluses dans les diagnostics, même en cas d'erreur XML ou ZIP.
const (
	fieldCode     = "codes de champ"
	properties    = "propriétés du document"
	unusedStory   = "en-tête ou pied de page non utilisé"
	alternative   = "texte de remplacement d’une image"
	placeholder   = "texte d’espace réservé d’un contrôle de contenu"
	buildingBlock = "bloc de construction"
	commentPart   = "commentaire"
	removedText   = "texte supprimé ou masqué"
	embeddedPart  = "partie incorporée"
)

type originSearch struct {
	ctx        context.Context
	vocab      *vocabulary
	runs       [][]uint32
	byPrefix   map[[extraRunLimit]uint32][]int
	matched    []bool
	categories map[string]bool
	budget     int
	partial    bool
}

func (i *inspection) origins(ctx context.Context, v *vocabulary, runs [][]uint32) string {
	s := originSearch{ctx: ctx, vocab: v, runs: runs, matched: make([]bool, len(runs)), categories: map[string]bool{}, byPrefix: make(map[[extraRunLimit]uint32][]int), budget: MaxExpanded}
	for j, run := range runs {
		key := [extraRunLimit]uint32(run)
		s.byPrefix[key] = append(s.byPrefix[key], j)
	}
	for _, entry := range i.entries {
		if ctx.Err() != nil || s.budget <= 0 {
			s.partial = true
			break
		}
		category := ""
		switch i.roles[entry.Name] {
		case "properties":
			category = properties
		case "embedded", "control":
			category = embeddedPart
		case "glossary":
			category = buildingBlock
		case "comments", "legacyComments":
			category = commentPart
		case "hdr", "ftr":
			if !i.usedStories[entry.Name] {
				category = unusedStory
			}
		case "document", "footnotes", "endnotes", "vml":
		default:
			continue
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if !s.scan(entry, category, i.placeholders) {
			s.partial = true
		}
	}
	var names []string
	for k := range s.categories {
		names = append(names, k)
	}
	slices.Sort(names)
	var result []string
	if len(names) > 0 {
		result = append(result, "Ces mots se trouvent dans : "+strings.Join(names, ", "))
	}
	if slices.Contains(s.matched, false) {
		if s.partial {
			result = append(result, "origine non établie")
		} else {
			result = append(result, "suite introuvable dans le fichier")
		}
	}
	if s.partial {
		result = append(result, "recherche incomplète")
	}
	return strings.Join(result, ". ")
}

// Un préfixe sert seulement à trouver les candidats. Confirmer toute la
// suite, dans l'ordre et dans une seule partie, avec le même découpage.
func (s *originSearch) search(category, text string) {
	if category == "" || s.budget <= 0 || len(text) < extraRunLimit {
		return
	}
	var ids []uint32
	_, err := scanWords(s.ctx, text, func(w string) error {
		if len(ids) >= maxWords {
			return wordLimit
		}
		ids = append(ids, s.vocab.ids[w])
		return nil
	})
	if err != nil {
		s.partial = true
		return
	}
	for len(ids) >= extraRunLimit {
		if len(ids)%4096 == 0 && s.ctx.Err() != nil {
			s.partial = true
			return
		}
		for _, j := range s.byPrefix[[extraRunLimit]uint32(ids)] {
			if s.ctx.Err() != nil {
				s.partial = true
				return
			}
			run := s.runs[j]
			s.budget -= len(run)
			if s.budget < 0 {
				s.partial = true
				return
			}
			if len(run) <= len(ids) && slices.Equal(ids[:len(run)], run) {
				s.matched[j] = true
				s.categories[category] = true
			}
		}
		ids = ids[1:]
	}
}

func (s *originSearch) scan(entry *zip.File, base string, places map[string]bool) bool {
	r, e := entry.Open()
	if e != nil {
		return false
	}
	defer r.Close()
	input := io.LimitReader(r, int64(entry.UncompressedSize64)+1)
	if base == embeddedPart {
		b, e := io.ReadAll(input)
		if e != nil {
			return false
		}
		if !bytes.HasPrefix(bytes.TrimSpace(b), []byte("<")) {
			s.search(base, string(b))
			// Le contenu compressé ou binaire n'est pas interprété.
			return utf8.Valid(b) && !bytes.ContainsRune(b, 0)
		}
		input = bytes.NewReader(b)
	}
	decoder := xml.NewDecoder(input)
	var text strings.Builder
	category := ""
	flush := func() { s.search(category, text.String()); text.Reset() }
	appendText := func(kind, value string) {
		if kind != category {
			flush()
			category = kind
		}
		if kind != "" {
			text.WriteString(value)
		}
	}
	depth, hidden, run, part, control := 0, 0, 0, 0, 0
	var tag string
	for n := 0; n < 4000000; n++ {
		if n%256 == 0 && (s.ctx.Err() != nil || s.budget <= 0) {
			return false
		}
		start := decoder.InputOffset()
		tok, e := decoder.Token()
		if e == io.EOF {
			flush()
			return depth == 0
		}
		if e != nil || decoder.InputOffset()-start > 1<<20 {
			return false
		}
		switch t := tok.(type) {
		case xml.Directive:
			return false
		case xml.StartElement:
			depth++
			if depth > 128 || len(t.Attr) > 256 {
				return false
			}
			tag = t.Name.Local
			attr := func(name string) string {
				for _, a := range t.Attr {
					if a.Name.Local == name {
						return a.Value
					}
				}
				return ""
			}
			switch tag {
			case "p", "tab", "br", "cr", "tc":
				text.WriteByte(' ')
			case "r":
				run = depth
			case "del", "moveFrom":
				hidden = depth
			case "vanish", "webHidden", "specVanish":
				if !off(attr("val")) && hidden == 0 {
					hidden = run
				}
			case "name":
				if base == buildingBlock && places[attr("val")] {
					part = depth - 2
				}
			case "sdt":
				control = depth
			case "showingPlcHdr":
				if !off(attr("val")) && control > 0 {
					part = control
				}
			case "fldSimple":
				s.search(fieldCode, attr("instr"))
			case "fldChar":
				flush()
			case "docPr", "cNvPr", "shape", "imagedata", "pic":
				for _, key := range []string{"descr", "title", "alt"} {
					if value := attr(key); value != "" {
						s.search(alternative, value)
					}
				}
			}
		case xml.EndElement:
			if base == properties {
				flush()
			} // Ne jamais réunir deux propriétés indépendantes.
			if depth == hidden {
				hidden = 0
			}
			if depth == run {
				run = 0
			}
			if depth == part {
				part = 0
				flush()
			}
			if depth == control {
				control = 0
			}
			if t.Name.Local == "docPart" || t.Name.Local == "comment" {
				flush()
			}
			tag = ""
			depth--
		case xml.CharData:
			kind := base
			switch {
			case tag == "delText" || tag == "delInstrText" || hidden > 0 && tag == "t":
				kind = removedText
			case tag == "instrText":
				kind = fieldCode
			case tag == "t" && part > 0:
				kind = placeholder
			case tag == "t":
			case base == properties || base == embeddedPart:
				if len(bytes.TrimSpace(t)) == 0 {
					continue
				}
				text.WriteByte(' ')
			default:
				continue
			}
			appendText(kind, string(t))
		}
	}
	return false
}
