package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func illustration(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := range 12 {
		for x := range 12 {
			img.Set(x, y, color.RGBA{20, 120, uint8(10 * x), 255})
		}
	}
	var b bytes.Buffer
	if e := png.Encode(&b, img); e != nil {
		t.Fatal(e)
	}
	return b.String()
}

const picture = `<pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:nvPicPr><pic:cNvPr id="3" name="Motif"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="img"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="360000" y="1800000"/><a:ext cx="300000" cy="300000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic>`

func letter(t *testing.T) []byte {
	parts := officeFixture()
	ns := wordNS
	parts[0][1] = strings.Replace(parts[0][1], "</Types>", `<Default Extension="png" ContentType="image/png"/><Override PartName="/word/header1.xml" ContentType="`+mainMIME+`wordprocessingml.header+xml"/><Override PartName="/word/footer1.xml" ContentType="`+mainMIME+`wordprocessingml.footer+xml"/></Types>`, 1)
	parts[2][1] = `<w:document xmlns:w="` + ns + `" xmlns:r="` + strings.TrimSuffix(docRel, "/") + `" xmlns:a="` + openXML + `drawingml/2006/main" xmlns:wp="` + openXML + `drawingml/2006/wordprocessingDrawing"><w:body>
 <w:p><w:r><w:t>Bonjour, voici les semences disponibles.</w:t></w:r></w:p>
 <w:tbl><w:tblGrid><w:gridCol w:w="2800"/><w:gridCol w:w="2800"/></w:tblGrid><w:tr><w:tc><w:p><w:r><w:t>Carottes</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Radis</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
 <w:p><w:r><w:drawing><wp:inline><wp:extent cx="300000" cy="300000"/><wp:docPr id="2" name="Motif"/><a:graphic><a:graphicData uri="` + openXML + `drawingml/2006/picture">` + picture + `</a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>
 <w:sectPr><w:headerReference w:type="default" r:id="entete"/><w:footerReference w:type="default" r:id="pied"/><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:bottom="1440" w:left="1440" w:right="1440" w:header="720" w:footer="720"/></w:sectPr>
 </w:body></w:document>`
	const bom = "\ufeff"
	parts[0][1] = bom + strings.Replace(parts[0][1], "</Types>", `
 <Default Extension="xml" ContentType="application/xml"/>
 <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
 <Override PartName="/word/stylesWithEffects.xml" ContentType="application/vnd.ms-word.stylesWithEffects+xml"/>
 <Override PartName="/customXml/itemProps1.xml" ContentType="application/vnd.openxmlformats-officedocument.customXmlProperties+xml"/>
 <Override PartName="/word/footnotes.xml" ContentType="`+mainMIME+`wordprocessingml.footnotes+xml"/>
 <Override PartName="/word/endnotes.xml" ContentType="`+mainMIME+`wordprocessingml.endnotes+xml"/>
 <Override PartName="/word/comments.xml" ContentType="`+mainMIME+`wordprocessingml.comments+xml"/>
 </Types>`, 1)
	parts[2][1] = bom + strings.Replace(parts[2][1], "</w:p>", `<w:r><w:footnoteReference w:id="1"/></w:r><w:r><w:endnoteReference w:id="1"/></w:r><w:r><w:commentReference w:id="0"/></w:r></w:p>`, 1)
	return zipData(t, append(parts,
		[2]string{"word/stylesWithEffects.xml", bom + `<w:styles xmlns:w="` + ns + `"><w:style w:styleId="Annexe"><w:rPr><w:vanish/></w:rPr></w:style></w:styles>`},
		[2]string{"customXml/item1.xml", bom + `<collection>Inventaire</collection>`},
		[2]string{"customXml/itemProps1.xml", `<ds:datastoreItem xmlns:ds="` + openXML + `officeDocument/2006/customXml" ds:itemID="{0865CE3C-866D-408B-A285-35B3FF4046FA}"><ds:schemaRefs/></ds:datastoreItem>`},
		[2]string{"customXml/_rels/item1.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="props" Type="` + docRel + `customXmlProps" Target="itemProps1.xml"/></Relationships>`},
		[2]string{"word/footnotes.xml", bom + `<w:footnotes xmlns:w="` + ns + `"><w:footnote w:id="1"><w:p><w:r><w:footnoteRef/><w:t> Germination</w:t></w:r></w:p></w:footnote><w:footnote w:id="2"><w:p><w:r><w:t>Inutilisée</w:t></w:r></w:p></w:footnote></w:footnotes>`},
		[2]string{"word/endnotes.xml", `<w:endnotes xmlns:w="` + ns + `"><w:endnote w:id="1"><w:p><w:r><w:endnoteRef/><w:t> Récolte</w:t></w:r></w:p></w:endnote></w:endnotes>`},
		[2]string{"word/comments.xml", `<w:comments xmlns:w="` + ns + `"><w:comment w:id="0"><w:p><w:r><w:t>Annotation</w:t></w:r></w:p></w:comment></w:comments>`},
		[2]string{"word/header1.xml", `<w:hdr xmlns:w="` + ns + `"><w:p><w:r><w:t>Pépinière</w:t></w:r></w:p></w:hdr>`},
		[2]string{"word/footer1.xml", `<w:ftr xmlns:w="` + ns + `"><w:p><w:r><w:t>Printemps</w:t></w:r></w:p></w:ftr>`},
		[2]string{"word/media/motif.png", illustration(t)},
		[2]string{"word/_rels/document.xml.rels", bom + `<Relationships xmlns="` + relNS + `">
 <Relationship Id="styles" Type="http://schemas.microsoft.com/office/2007/relationships/stylesWithEffects" Target="stylesWithEffects.xml"/>
 <Relationship Id="props" Type="` + docRel + `customXml" Target="../customXml/item1.xml"/>
 <Relationship Id="bas" Type="` + docRel + `footnotes" Target="footnotes.xml"/>
 <Relationship Id="fin" Type="` + docRel + `endnotes" Target="endnotes.xml"/>
 <Relationship Id="remarque" Type="` + docRel + `comments" Target="comments.xml"/>
 <Relationship Id="entete" Type="` + docRel + `header" Target="header1.xml"/><Relationship Id="pied" Type="` + docRel + `footer" Target="footer1.xml"/><Relationship Id="img" Type="` + docRel + `image" Target="media/motif.png"/></Relationships>`}))
}

func TestRefusConfidentialite(t *testing.T) {
	for _, tc := range []struct{ ext, from, to, reason string }{
		{".docx", "<r>", "<r><rPr><vanish/></rPr>", "masqué"},
		{".docx", "<p>", "<p><ins/>", "modifications"},
		{".docx", "<p>", "<p><del/>", "modifications"},
	} {
		parts := wordParts("Atelier")
		for j, p := range parts {
			parts[j][1] = strings.Replace(p[1], tc.from, tc.to, 1)
		}
		_, _, reason, _ := prepare(t.Context(), "essai"+tc.ext, zipData(t, parts), func(context.Context, []byte) ([]byte, error) { t.Fatal("auxiliaire lancé"); return nil, nil })
		if !strings.Contains(reason, tc.reason) {
			t.Fatal(tc.to, reason)
		}
	}
}

func TestMots(t *testing.T) {
	if compareText("été été 1948 du", "ETE ete 1948 du") != nil || compareText("été", "bientôt") == nil || compareText("été", "") == nil {
		t.Fatal("normalisation")
	}
	var words []string
	for n := range 50 {
		words = append(words, fmt.Sprintf("mot%c", rune('一'+n)))
	}
	text := strings.Join(words, " ")
	if compareText(text, strings.Join(words[1:], " ")) == nil || compareText(text, strings.Join(words[2:], " ")) == nil {
		t.Fatal("perte localisée")
	}
}

func TestNotes(t *testing.T) {
	rel := `<Relationships xmlns="` + relNS + `"><Relationship Id="rel" Type="` + docRel + `hyperlink" Target="https://example.invalid" TargetMode="External"/></Relationships>`
	data := zipData(t, officeFixture([2]string{"word/_rels/document.xml.rels", rel}, [2]string{"word/comments.xml", "<comments><comment><t>Annotation</t></comment></comments>"}, [2]string{"word/embeddings/objet.bin", "inerte"}, [2]string{"word/vbaProject.bin", "inerte"}))
	i, e := Preflight("catalogue.docm", data)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(i.text.String(), "Annotation") {
		t.Fatal("commentaire compté dans le texte")
	}
	for _, word := range []string{"macros", "Commentaires", "Liens externes", "images"} {
		if !strings.Contains(i.note(), word) {
			t.Fatal(word)
		}
	}
}
