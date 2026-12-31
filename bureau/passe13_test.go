package main

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestPasse13Revisions(t *testing.T) {
	for _, edit := range []string{"w:tblPrExChange", "w14:conflictIns", "w:cellIns", "w:moveFromRangeStart"} {
		mark := `<` + edit + ` xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" xmlns:m="` + wordNS + `" m:author="Atelier" m:id="3"/>`
		for _, j := range []int{2, 3} {
			p := section11("header", "word/header1.xml", "default")
			t.Run(p[j][0]+"/"+edit, func(t *testing.T) {
				p[j][1] = strings.Replace(p[j][1], "<w:p>", "<w:p>"+mark, 1)
				refuse12(t, p, "modifications")
			})
		}
	}
	// Un nom inconnu et une valeur vide suffisent aussi dans une note non appelée.
	refuse12(t, linked12("endnotes", "word/endnotes.xml", `<w:endnotes xmlns:w="`+wordNS+`"><w:endnote w:id="7"><w:p w:author=""/></w:endnote></w:endnotes>`), "modifications")
}

func glossary13(t *testing.T) [][2]string {
	p := linked12("glossaryDocument", "word/glossary/document.xml",
		`<w:glossaryDocument xmlns:w="`+wordNS+`"><w:docParts><w:docPart><w:docPartBody><w:p><w:r><w:t>Gabarit</w:t></w:r></w:p></w:docPartBody></w:docPart></w:docParts></w:glossaryDocument>`)
	return append(p,
		[2]string{"word/glossary/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `">
 <Relationship Id="s" Type="` + docRel + `styles" Target="styles.xml"/>
 <Relationship Id="r" Type="` + docRel + `settings" Target="settings.xml"/>
 <Relationship Id="p" Type="` + docRel + `fontTable" Target="fontTable.xml"/>
 <Relationship Id="i" Type="` + docRel + `image" Target="media/forme.png"/></Relationships>`},
		[2]string{"word/glossary/styles.xml", `<styles xmlns="` + wordNS + `"><style><rPr><vanish/></rPr></style></styles>`},
		[2]string{"word/glossary/settings.xml", `<settings xmlns="` + wordNS + `"/>`},
		[2]string{"word/glossary/fontTable.xml", `<fonts xmlns="` + wordNS + `"/>`},
		[2]string{"word/glossary/media/forme.png", illustration(t)})
}

func TestPasse13Glossaire(t *testing.T) {
	p := glossary13(t)
	checkRemoved13(t, p, "word/glossary/")
	outside := glossary13(t)
	outside[4][1] = strings.Replace(outside[4][1], "</Relationships>", `<Relationship Id="s" Type="`+docRel+`styles" Target="styles.xml"/></Relationships>`, 1)
	outside[5][1] = strings.Replace(outside[5][1], "styles.xml", "../styles.xml", 1)
	refuse12(t, append(outside, [2]string{"word/styles.xml", "<styles/>"}), "structure inhabituelle")
	// La même illustration est aussi demandée par un en-tête.
	q := section11("header", "word/header1.xml", "default")
	q[4][1] = strings.Replace(q[4][1], "</Relationships>", `<Relationship Id="g" Type="`+docRel+`glossaryDocument" Target="glossary/document.xml"/></Relationships>`, 1)
	q = append(q, p[3])
	q = append(q, p[5:]...)
	q = append(q, [2]string{"word/_rels/header1.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="a" Type="` + docRel + `image" Target="Glossary/media/forme.png"/></Relationships>`})
	refuse12(t, q, "structure inhabituelle")
	p[4][1] = strings.Replace(p[4][1], "</Relationships>", `<Relationship Id="a" Type="`+docRel+`styles" Target="glossary/styles.xml"/></Relationships>`, 1)
	refuse12(t, p, "structure inhabituelle")
}

func checkRemoved13(t *testing.T, parts [][2]string, prefix string) {
	t.Helper()
	data := zipData(t, parts)
	i, err := Preflight("sentier.docx", data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(i.text.String()) != "Sentier" {
		t.Fatal("texte inattendu", i.text.String())
	}
	render, err := i.renderInput(data)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(render), int64(len(render)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, prefix) {
			t.Error("partie transmise au moteur", f.Name)
		}
	}
}

func TestPasse13SansRelation(t *testing.T) {
	for _, tc := range []struct{ role, file, root string }{
		{"footer", "word/footer2.xml", "ftr"},
		{"styles", "word/styles.xml", "styles"},
		{"numbering", "word/numbering.xml", "numbering"},
		{"settings", "word/settings.xml", "settings"},
		{"webSettings", "word/webSettings.xml", "webSettings"},
		{"fontTable", "word/fontTable.xml", "fonts"},
		{"theme", "word/theme/theme1.xml", "theme"},
	} {
		t.Run(tc.role, func(t *testing.T) {
			p := linked12(tc.role, tc.file, `<`+tc.root+` xmlns="`+wordNS+`"/>`)
			refuse12(t, p[:4], "structure inhabituelle")
			if _, err := Preflight("nuage.docx", zipData(t, p)); err != nil {
				t.Fatal("partie reliée", err)
			}
		})
	}
	for _, file := range []string{"word/media/cercle.png", "word/embeddings/objet.bin", "word/activeX/controle.bin", "docProps/core.xml", "docProps/thumbnail.jpg", "word/vbaProject.bin", "customXml/item1.xml", "docMetadata/label.xml"} {
		t.Run(file, func(t *testing.T) {
			checkRemoved13(t, append(wordParts("Sentier"), [2]string{file, "<vanish/>"}), file)
		})
	}
}

func TestPasse13AnnexesIgnorees(t *testing.T) {
	const phrase = "Le cerf volant survole les collines au soleil couchant"
	for _, file := range []string{"docProps/core.xml", "word/embeddings/texte.txt"} {
		p := append(wordParts("Vent"), [2]string{file, "<titre>" + phrase + "</titre>"})
		i, err := Preflight("envol.docx", zipData(t, p))
		if err != nil {
			t.Fatal(err)
		}
		got := "Vent " + phrase
		err = i.compare(t.Context(), i.text.String(), "", got, 1, len(got))
		if err == nil || !strings.Contains(err.Error(), "introuvable") {
			t.Error(file, err)
		}
	}
}
