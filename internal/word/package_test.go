package word

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"testing"
)

// Relire les pièces indépendamment de l'ordre des entrées dans le ZIP.
func checkPackage(t testing.TB, files map[string]string) {
	t.Helper()
	var types struct {
		Defaults []struct {
			Extension string `xml:"Extension,attr"`
			MIME      string `xml:"ContentType,attr"`
		} `xml:"Default"`
		Document struct {
			Path string `xml:"PartName,attr"`
			MIME string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	if err := xml.Unmarshal([]byte(files["[Content_Types].xml"]), &types); err != nil {
		t.Fatal(err)
	}
	mime := map[string]string{}
	for _, d := range types.Defaults {
		mime[d.Extension] = d.MIME
	}
	if mime["rels"] != "application/vnd.openxmlformats-package.relationships+xml" || mime["png"] != "image/png" || mime["jpg"] != "image/jpeg" || types.Document.Path != "/word/document.xml" || types.Document.MIME != "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml" {
		t.Fatal("types de contenu")
	}
	var links struct {
		Entries []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
			Type   string `xml:"Type,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal([]byte(files["_rels/.rels"]), &links); err != nil || len(links.Entries) != 1 || links.Entries[0].Target != "word/document.xml" || links.Entries[0].Type != rel+"/officeDocument" {
		t.Fatal("relation racine")
	}
	links.Entries = nil
	if err := xml.Unmarshal([]byte(files["word/_rels/document.xml.rels"]), &links); err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{}
	for _, r := range links.Entries {
		if r.ID == "" || refs[r.ID] != "" || r.Target == "" {
			t.Fatal("relation", r.ID)
		}
		refs[r.ID] = r.Type
		switch r.Type {
		case rel + "/image":
			if r.Mode != "" || files["word/"+r.Target] == "" || !strings.HasSuffix(r.Target, ".jpg") && !strings.HasSuffix(r.Target, ".png") {
				t.Fatal("média absent", r.ID)
			}
		case rel + "/hyperlink":
			if r.Mode != "External" {
				t.Fatal("lien", r.ID)
			}
		default:
			t.Fatal("type de relation", r.ID)
		}
	}

	const mc = "http://schemas.openxmlformats.org/markup-compatibility/2006"
	const wps = "http://schemas.microsoft.com/office/word/2010/wordprocessingShape"
	const drawing = "http://schemas.openxmlformats.org/drawingml/2006/"
	const word = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	// Vocabulaire utilisé par le moteur hors des extensions de Word 2010.
	allowed := map[string]string{
		word:                              " document body p pPr r rPr t b i u rtl br tab tabs w sz szCs position color rFonts hyperlink drawing framePr keepLines keepNext widowControl snapToGrid suppressAutoHyphens spacing ind sectPr type pgSz pgMar tbl tblPr tblW tblInd tblBorders tblLayout tblCellMar tblGrid gridCol tr trPr cantSplit trHeight tc tcPr tcW gridSpan vMerge tcBorders shd noWrap top left bottom right insideH insideV ",
		drawing + "wordprocessingDrawing": " anchor simplePos positionH positionV posOffset extent wrapNone docPr ",
		drawing + "main":                  " graphic graphicData blip stretch fillRect xfrm off ext prstGeom avLst ",
		drawing + "picture":               " pic nvPicPr cNvPr cNvPicPr blipFill spPr ",
	}
	dec := xml.NewDecoder(strings.NewReader(files["word/document.xml"]))
	ids := map[int]bool{}
	choice, alternate := false, false
	z, cx, cy := 0, 0, 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if end, ok := tok.(xml.EndElement); ok && end.Name.Space == mc {
			if end.Name.Local == "Choice" {
				choice = false
			}
			if end.Name.Local == "AlternateContent" {
				alternate = false
			}
		}
		e, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attr := func(key string) string {
			for _, a := range e.Attr {
				if a.Name.Local == key {
					return a.Value
				}
			}
			return ""
		}
		number := func(key string) int {
			v, err := strconv.Atoi(attr(key))
			if err != nil || v <= 0 {
				t.Fatal("mesure ou identifiant", e.Name.Local, key)
			}
			return v
		}
		switch e.Name.Space {
		case mc:
			switch e.Name.Local {
			case "AlternateContent":
				alternate = true
			case "Choice":
				if !alternate || attr("Requires") != "wps" {
					t.Fatal("choix incompatible")
				}
				choice = true
			case "Fallback":
			default:
				t.Fatal("élément de compatibilité inconnu")
			}
		case wps:
			if !choice {
				t.Fatal("forme sans choix")
			}
		case word, drawing + "main", drawing + "picture", drawing + "wordprocessingDrawing":
			if !choice && !strings.Contains(allowed[e.Name.Space], " "+e.Name.Local+" ") {
				t.Fatal("élément inconnu", e.Name.Local)
			}
		default:
			t.Fatal("espace de noms inconnu", e.Name.Local)
		}
		switch e.Name.Local {
		case "anchor":
			next := number("relativeHeight")
			if next <= z {
				t.Fatal("ordre des plans")
			}
			z = next
		case "extent":
			cx, cy = number("cx"), number("cy")
		case "ext":
			if number("cx") != cx || number("cy") != cy {
				t.Fatal("dimensions incohérentes")
			}
		case "docPr", "cNvPr":
			id := number("id")
			if ids[id] {
				t.Fatal("identifiant dupliqué", id)
			}
			ids[id] = true
		case "blip":
			if refs[attr("embed")] != rel+"/image" {
				t.Fatal("image sans relation")
			}
		case "hyperlink":
			if refs[attr("id")] != rel+"/hyperlink" {
				t.Fatal("lien sans relation")
			}
		case "pict":
			t.Fatal("VML")
		}
	}
}
