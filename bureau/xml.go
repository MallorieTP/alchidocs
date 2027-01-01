package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/url"
	"path"
	"strings"
)

const relNS = openXML + "package/2006/relationships"
const docRel = openXML + "officeDocument/2006/relationships/"

func (i *inspection) xml(name string, b []byte) error {
	role := i.roles[name]
	xmlBytes := bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	bom := len(b) - len(xmlBytes)
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var stack []xml.Name
	seen := false
	skipText := 0
	boxDepth := 0
	// Seules les premières lignes consécutives du même tableau du corps
	// peuvent former un en-tête répété. Conserver leurs bornes, sans copie.
	var header tableSpan
	var leading, marked bool
	const maxDepth = 128
	type runColors struct{ ink, fill string }
	var savedColors [maxDepth]runColors
	var ink, fill string
	var fields, ignoredFields fieldReader
	// Contrôler aussi les instructions hors du texte attendu, sans les
	// mêler à la pagination ni au classement des champs visibles.
	readerFor := func(n xml.Name) *fieldReader {
		if n.Space == wordNS && skipText == 0 && i.usedStories[name] {
			return &fields
		}
		return &ignoredFields
	}
	fieldCount := 0
	for count := 0; ; count++ {
		if count%256 == 0 && i.ctx != nil && i.ctx.Err() != nil {
			return i.ctx.Err()
		}
		if count > 4000000 || i.nodes > 2500000 {
			return limit("trop d’éléments XML")
		}
		offset := dec.InputOffset()
		tok, e := dec.Token()
		if dec.InputOffset()-offset > 1<<20 {
			return limit("jeton XML trop long")
		}
		if e == io.EOF && seen && len(stack) == 0 {
			if fields.depth != 0 {
				i.features.calculated = true
			}
			if fields.prefix != "" && i.usedStories[name] {
				i.features.field(fields.prefix)
			}
			return nil
		}
		if e != nil {
			return refused("XML illisible")
		}
		switch t := tok.(type) {
		case xml.Directive:
			return refused("directive XML")
		case xml.ProcInst:
			if t.Target != "xml" || seen {
				return refused("instruction XML")
			}
		case xml.CharData:
			if len(stack) > 0 && (skipText == 0 || stack[len(stack)-1].Local == "instrText") {
				if top := stack[len(stack)-1]; top.Local == "instrText" {
					if err := readerFor(top).instruction(string(t)); err != nil {
						return err
					}
				}
				if skipText == 0 && stack[len(stack)-1].Local == "t" && i.usedStories[name] && len(bytes.TrimSpace(t)) > 0 {
					if len(ink) == 6 && (strings.EqualFold(ink, "FFFFFF") || strings.EqualFold(ink, fill)) {
						i.colorWarning = true
					}
					if boxDepth > 0 {
						i.boxText = true
					} else {
						i.plainText = true
					}
				}
				if err := i.characters(name, stack[len(stack)-1].Local, string(t)); err != nil {
					return err
				}
			}
			if len(stack) == 0 && len(bytes.TrimSpace(t)) > 0 {
				return refused("texte hors document XML")
			}
		case xml.StartElement:
			i.nodes += 1 + len(t.Attr)/8
			if len(stack) >= maxDepth || len(t.Attr) > 256 {
				return limit("structure XML excessive")
			}
			if len(stack) == 0 {
				if seen {
					return refused("plusieurs racines XML")
				}
				seen = true
				if story(role) && (t.Name.Local != role || t.Name.Space != wordNS) {
					return unusualStructure
				}
				switch role {
				case "legacyComments":
					if t.Name.Local != "comments" {
						return unusualStructure
					}
					fallthrough
				case "comments":
					i.omitted[name], i.comments = true, true
					return nil
				case "types":
					if t.Name != (xml.Name{Space: openXML + "package/2006/content-types", Local: "Types"}) {
						return refused("types de contenu incorrects")
					}
				}
				if role == "relations" && t.Name != (xml.Name{Space: relNS, Local: "Relationships"}) {
					return refused("relations incorrectes")
				}
			}
			if role == "document" && t.Name.Space == wordNS && t.Name.Local == "body" {
				i.body = len(stack) == 1
			}
			stack = append(stack, t.Name)
			local := strings.ToLower(t.Name.Local)
			if skipText == 0 {
				switch local {
				case "object", "oleobject", "oleobj", "chart", "diagram", "pic", "rph", "fallback":
					skipText = len(stack)
				}
			}
			attrs := map[string]string{}
			for _, a := range t.Attr {
				// Les commentaires ont déjà été écartés. Le préfixe et la valeur sont libres.
				if a.Name.Space == wordNS && a.Name.Local == "author" && story(role) {
					return tracked
				}
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" && a.Name.Space == "" {
					continue
				}
				key := strings.ToLower(a.Name.Local)
				if key == "id" && a.Name.Space == openXML+"officeDocument/2006/relationships" {
					key = "rid"
				}
				if _, ok := attrs[key]; ok {
					return refused("attribut XML en double")
				}
				attrs[key] = strings.TrimSpace(a.Value)
			}
			switch local {
			case "docpr", "cnvpr", "shape", "imagedata", "pic":
				if attrs["descr"] != "" || attrs["title"] != "" || attrs["alt"] != "" {
					if err := i.recordDescriptions(name, bom+int(offset), xmlBytes[offset:dec.InputOffset()], t.Attr); err != nil {
						return err
					}
				}
			}
			if role == "document" && (local == "headerreference" || local == "footerreference") {
				part := i.references[attrs["rid"]]
				expected := "hdr"
				if local == "footerreference" {
					expected = "ftr"
				}
				if i.roles[part] != expected {
					return refused("en-tête ou pied de page non relié")
				}
				i.usedStories[part] = true
				if attrs["type"] == "first" || attrs["type"] == "even" {
					i.variant = true
				}
			}
			if role == "document" && (local == "footnotereference" || local == "endnotereference") {
				if attrs["id"] == "" {
					return refused("référence de note sans identifiant")
				}
				i.notes[strings.TrimSuffix(local, "reference")+":"+attrs["id"]] = false
				i.layout = true
			}
			if len(stack) == 2 && (local == "footnote" || local == "endnote") && role == local+"s" {
				key := local + ":" + attrs["id"]
				if found, needed := i.notes[key]; needed {
					if found {
						return refused("note Word en double")
					}
					i.notes[key] = true
					i.usedStories[name] = true
					i.text.WriteByte(' ')
				}
			}
			if local == "fldsimple" || local == "fldchar" {
				ignoredFields.prefix = ""
				if local == "fldsimple" {
					reader := readerFor(t.Name)
					reader.prefix = ""
					if err := reader.instruction(attrs["instr"]); err != nil {
						return err
					}
				}
			}
			if role == "document" {
				switch len(stack) {
				case 3:
					leading = t.Name.Space == wordNS && t.Name.Local == "tbl" && stack[1].Space == wordNS && stack[1].Local == "body"
					header = tableSpan{start: i.text.Len()}
				case 4:
					marked = false
					// Une enveloppe peut cacher une ou plusieurs lignes.
					if leading && (t.Name.Space != wordNS || t.Name.Local != "tr" && t.Name.Local != "tblPr" && t.Name.Local != "tblGrid") {
						leading = false
						header.headEnd = 0
					}
				case 6:
					if leading && t.Name.Space == wordNS && t.Name.Local == "tblHeader" && stack[4].Space == wordNS && stack[4].Local == "trPr" && stack[3].Local == "tr" {
						marked = !off(attrs["val"])
					}
				}
			}
			if t.Name.Space == wordNS && skipText == 0 {
				// Comparer uniquement les couleurs déclarées sur le même passage.
				if local == "r" {
					savedColors[len(stack)-1] = runColors{ink, fill}
					ink, fill = "", ""
				} else if len(stack) >= 3 && stack[len(stack)-2].Local == "rPr" && stack[len(stack)-3].Local == "r" {
					switch local {
					case "color":
						ink = attrs["val"]
					case "shd":
						fill = attrs["fill"]
					}
				}
				if local == "txbxcontent" {
					boxDepth++
				}
				if local == "fldchar" || local == "fldsimple" {
					fieldCount++
					if fieldCount > 100000 || len(i.fields) >= 100000 {
						return limit("trop de champs Word")
					}
				}
				fields.open(i, name, local, attrs)
			}
			if i.usedStories[name] && (local == "pic" || local == "blip" || local == "imagedata") {
				i.picture = true
			}
			if (local == "styles" && role != "styles") || (local == "numbering" && role != "numbering") {
				i.features.unusualStyles = true
			}
			if (local == "fldsimple" || local == "fldchar" || local == "instrtext") && readerFor(t.Name) == &ignoredFields {
				i.features.calculated = true
			}
			if e := i.measure(name, local, attrs); e != nil {
				return e
			}
			if e := i.element(name, t.Name, attrs, len(stack)); e != nil {
				return e
			}
		case xml.EndElement:
			if t.Name.Space == wordNS && skipText == 0 {
				if role == "document" && len(stack) == 4 && t.Name.Local == "tr" && leading {
					leading = marked
					if marked {
						header.headEnd = i.text.Len()
					}
				}
				if role == "document" && len(stack) == 3 && t.Name.Local == "tbl" && header.headEnd > header.start {
					header.end = i.text.Len()
					i.tableHeaders = append(i.tableHeaders, header)
				}
				if t.Name.Local == "txbxContent" {
					boxDepth--
				}
				switch strings.ToLower(t.Name.Local) {
				case "r":
					outer := savedColors[len(stack)-1]
					ink, fill = outer.ink, outer.fill
					savedColors[len(stack)-1] = runColors{}
				case "fldsimple":
					fields.finish(i)
				case "style":
					fields.style = ""
				}
			}
			if len(stack) == 2 && (t.Name.Local == "footnote" || t.Name.Local == "endnote") {
				delete(i.usedStories, name)
			}
			if skipText == len(stack) {
				skipText = 0
			}
			stack = stack[:len(stack)-1]
		}
	}
}

func (i *inspection) element(member string, n xml.Name, a map[string]string, depth int) error {
	local := strings.ToLower(n.Local)
	if local == "override" && i.roles[member] == "types" && strings.EqualFold(a["partname"], "/"+wordMain) {
		if a["contenttype"] == macroMIME {
			i.macros = true
			a["contenttype"] = wordMIME
		}
		if i.mime || depth != 2 || n.Space != openXML+"package/2006/content-types" || a["contenttype"] != wordMIME {
			return refused("type principal incorrect")
		}
		i.mime = true
	}
	if (local == "documentprotection" || local == "writeprotection") && !off(a["enforcement"]) {
		return refused("document protégé")
	}
	switch local {
	case "attachedtemplate":
		i.links = true
	case "control", "object", "oleobject":
		i.embedded = true
	}
	if strings.HasPrefix(local, "dde") || anyPart(local, []string{"password", "encrypt", "connection", "querytable", "event-listener", "database-source", "database-range", "cell-range-source", "section-source", "table-source", "dataconnections", "mailmerge", "data-source", "filesharing", "altchunk", "subdoc", "webquery", "data-source", "script-link"}) {
		return refused("protection, objet ou source externe")
	}
	switch local {
	case "script", "macro", "applet", "plugin", "binary-data", "scriptsource", "sourcefile", "database-select", "database-next", "database-row-number", "tracked-changes-protection", "floating-frame", "data-pilot-table", "database-display", "database-name", "execute-macro", "hyperlinkbase", "include", "movie", "sound", "audio", "video":
		return refused("objet, script ou contenu lié")
	}
	for k, v := range a {
		lv := strings.ToLower(v)
		if anyPart(k, []string{"password", "protection-key", "dde-", "macro", "encryption", "baseuri"}) || k == "base" || (k == "protected" || k == "structure-protected") && (lv == "true" || lv == "1") {
			return refused("protection, macro ou liaison")
		}
		switch k {
		case "contenttype", "type", "media-type", "action":
			if k == "contenttype" && (lv == "application/vnd.ms-office.vbaproject" || lv == "application/vnd.ms-word.vbadata+xml" || lv == "application/vnd.ms-office.vbaprojectsignature") || k == "type" && relationRoles[v] == "macro" {
				i.macros = true
				continue
			}
			if anyPart(lv, []string{"macro", "vba", "connections", "querytable", "afchunk", "javascript", "script:", "launch", "program"}) {
				return refused("macro, objet ou source externe")
			}
		case "targetmode":
			if local != "relationship" {
				return refused("relation inattendue")
			}
		case "target", "href", "src", "datasource", "codebase", "sourcefile":
			if local == "relationship" && k == "target" {
				continue
			}
			if local == "a" && k == "href" && webLink(v) {
				i.links = true
				continue
			}
			if k == "src" && (local == "imagedata" || local == "image") && !i.internal(".", v) {
				i.links = true
				i.images = true
				continue
			}
			if !i.internal(".", v) {
				return refused("référence extérieure")
			}
		}
	}
	if local == "relationship" {
		if n.Space != relNS || depth != 2 || i.roles[member] != "relations" || a["id"] == "" || a["type"] == "" {
			return refused("relation incomplète")
		}
		target := a["target"]
		if a["targetmode"] == "External" && target != "" {
			switch a["type"] {
			case docRel + "image", docRel + "oleObject":
				i.images = true
			case docRel + "hyperlink", docRel + "attachedTemplate":
			default:
				return refused("source externe active")
			}
			i.links = true
			return nil
		}
		if a["targetmode"] != "" && a["targetmode"] != "Internal" || !i.internal(path.Dir(path.Dir(member)), target) {
			return refused("relation externe ou cible absente")
		}
		key := strings.ToLower(partPath(path.Dir(path.Dir(member)), target))
		part := i.members[key]
		mainRels := strings.EqualFold(member, "word/_rels/document.xml.rels")
		role := relationRoles[a["type"]]
		// Les relations internes au glossaire ne donnent aucun rôle dans le document.
		if strings.HasPrefix(strings.ToLower(member), glossaryDir) {
			if !strings.HasPrefix(key, glossaryDir) || strings.HasSuffix(key, ".rels") || strings.HasSuffix(part, "/") {
				return unusualStructure
			}
			return nil
		}
		if strings.HasPrefix(key, glossaryDir) && !(mainRels && role == "glossary" && key == glossaryDir+"document.xml") {
			return unusualStructure
		}
		if role != "" {
			if part == "" || strings.HasSuffix(key, ".rels") || strings.HasSuffix(part, "/") || i.roles[part] != "" && i.roles[part] != role {
				return unusualStructure
			}
			if role == "document" {
				if !strings.EqualFold(member, "_rels/.rels") || i.relationship {
					return unusualStructure
				}
				i.relationship = true
			} else if story(role) && !mainRels {
				return unusualStructure
			}
			i.roles[part] = role
		}
		if mainRels {
			if _, ok := i.references[a["id"]]; ok {
				return refused("relation en double")
			}
			if !story(role) {
				part = ""
			}
			i.references[a["id"]] = part
		}
	}
	return nil
}

func webLink(s string) bool {
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && !strings.Contains(s, "\\")
}

func (i *inspection) internal(base, v string) bool {
	if strings.HasPrefix(v, "#") {
		return true
	}
	if v == "" || strings.ContainsAny(v, "\\:%\x00\r\n\t?#") || strings.HasPrefix(v, "//") {
		return false
	}
	target := partPath(base, v)
	return !strings.HasPrefix(target, "../") && i.members[strings.ToLower(target)] != ""
}

func partPath(base, v string) string {
	if strings.HasPrefix(v, "/") {
		return path.Clean(v[1:])
	}
	return path.Join(base, v)
}

// Le décodeur a validé cette balise et fournit les attributs dans l’ordre.
// Retenir uniquement les valeurs entre guillemets, avant décodage des entités.
func (i *inspection) recordDescriptions(name string, base int, tag []byte, attrs []xml.Attr) error {
	if i.descriptions == nil {
		i.descriptions = make(map[string][]textSpan)
	}
	for _, a := range attrs {
		start := bytes.IndexAny(tag, "'\"")
		if start < 0 {
			return refused("attribut d’image illisible")
		}
		end := bytes.IndexByte(tag[start+1:], tag[start])
		if end < 0 {
			return refused("description d’image illisible")
		}
		end += start + 1
		if a.Name.Space != "xmlns" {
			switch strings.ToLower(a.Name.Local) {
			case "descr", "title", "alt":
				i.descriptions[name] = append(i.descriptions[name], textSpan{base + start + 1, base + end})
			}
		}
		base += end + 1
		tag = tag[end+1:]
	}
	return nil
}
