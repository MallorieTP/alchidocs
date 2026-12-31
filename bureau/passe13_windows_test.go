package main

import (
	"context"
	"strings"
	"testing"
)

func TestPasse13PartiesReliees(t *testing.T) {
	const phrase = "Les rames reposent sur le ponton au bord du lac"
	p := wordParts("Kayak")
	p[1][1] = strings.Replace(p[1][1], "</Relationships>", `<Relationship Id="titre" Type="`+relNS+`/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`, 1)
	p[2][1] = strings.Replace(p[2][1], "<p>", `<p><pPr><pStyle val="Etape"/></pPr>`, 1)
	p = append(p,
		[2]string{"docProps/core.xml", "<titre>" + phrase + "</titre>"},
		[2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `">
 <Relationship Id="s" Type="` + docRel + `styles" Target="styles.xml"/>
 <Relationship Id="n" Type="` + docRel + `numbering" Target="numbering.xml"/>
 <Relationship Id="r" Type="` + docRel + `settings" Target="settings.xml"/></Relationships>`},
		[2]string{"word/styles.xml", `<styles xmlns="` + wordNS + `"><style styleId="Etape"><pPr><numPr><numId val="1"/></numPr></pPr></style></styles>`},
		[2]string{"word/numbering.xml", `<numbering xmlns="` + wordNS + `"><abstractNum abstractNumId="2"><lvl ilvl="0"><numFmt val="decimal"/><lvlText val="%1."/></lvl></abstractNum><num numId="1"><abstractNumId val="2"/></num></numbering>`},
		[2]string{"word/settings.xml", `<settings xmlns="` + wordNS + `" xmlns:r="` + strings.TrimSuffix(docRel, "/") + `"><attachedTemplate r:id="modele"/></settings>`},
		[2]string{"word/_rels/settings.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="modele" Type="` + docRel + `attachedTemplate" TargetMode="External" Target="canevas.dotx"/></Relationships>`})
	data := zipData(t, p)
	note := checkDocument(t, "sortie.docx", data)
	if !strings.Contains(note, "numérotation") || !strings.Contains(note, "Liens externes") {
		t.Fatal(note)
	}
	pdf, _ := verifiedDocument(t, "plan.docx", wordDocument(t, "Kayak "+phrase))
	out, _, reason, err := prepare(t.Context(), "sortie.docx", data, func(context.Context, []byte) ([]byte, error) { return pdf, nil })
	if err != nil || len(out) != 0 || !strings.Contains(reason, "propriétés du document") {
		t.Error(reason, err)
	}
}

func TestPasse13Conversion(t *testing.T) {
	t.Run("commentaires", func(t *testing.T) {
		p := linked12("comments", "word/comments.xml", `<w:comments xmlns:w="`+wordNS+`"><w:comment w:id="4" w:author="Relecture"><w:p><w:r><w:t>Note</w:t></w:r></w:p></w:comment></w:comments>`)
		p[2][1] = strings.Replace(p[2][1], "<p>", `<p xmlns:w="`+wordNS+`" xmlns:x="urn:atelier" x:author="Guide"><w:commentRangeStart w:id="4"/>`, 1)
		p[2][1] = strings.Replace(p[2][1], "</p>", `<w:commentRangeEnd w:id="4"/><r><w:commentReference w:id="4"/></r></p>`, 1)
		if note := checkDocument(t, "parcours.docx", zipData(t, p)); !strings.Contains(note, "Commentaires non reproduits") {
			t.Fatal(note)
		}
	})
	t.Run("glossaire", func(t *testing.T) {
		checkDocument(t, "modele.docx", zipData(t, glossary13(t)))
	})
}
