package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func refuse12(t *testing.T, parts [][2]string, reason string) {
	t.Helper()
	data := zipData(t, parts)
	original := bytes.Clone(data)
	out, _, why, err := prepare(t.Context(), "atlas.docx", data, func(context.Context, []byte) ([]byte, error) { t.Fatal("moteur appelé"); return nil, nil })
	if err != nil || len(out) != 0 || !strings.Contains(why, reason) || !bytes.Equal(data, original) {
		t.Fatalf("refus attendu %q, obtenu %q (%v)", reason, why, err)
	}
}

func linked12(role, file, content string) [][2]string {
	p := wordParts("Sentier")
	return append(p, [2]string{file, content}, [2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="img" Type="` + docRel + role + `" Target="/` + strings.ToLower(file) + `"/></Relationships>`})
}

func TestPasse12Revisions(t *testing.T) {
	for _, tc := range []struct{ role, file, root, edit string }{
		{"header", "header1.xml", "hdr", "ins"}, {"footer", "footer2.xml", "ftr", "pPrChange"},
		{"footnotes", "footnotes.xml", "footnotes", "cellDel"}, {"endnotes", "endnotes.xml", "endnotes", "cellMerge"},
	} {
		for _, folder := range []string{"annexes/", "WoRd/"} {
			t.Run(folder+tc.role, func(t *testing.T) {
				body := `<` + tc.root + ` xmlns="` + wordNS + `"><` + tc.edit + `/></` + tc.root + `>`
				reason := "modifications"
				if folder == "annexes/" {
					reason = "structure inhabituelle"
				}
				refuse12(t, linked12(tc.role, folder+tc.file, body), reason)
			})
		}
	}
}

func TestPasse12Conflits(t *testing.T) {
	for _, file := range []string{"docProps/plan.png", "word/embeddings/carte.png", "customXml/plan.png", "word/glossary/plan.png"} {
		t.Run(file, func(t *testing.T) {
			p := linked12("image", file, illustration(t))
			p[2][1] = strings.Replace(p[2][1], "</r>", `<drawing xmlns:a="`+openXML+`drawingml/2006/main">`+picture+`</drawing></r>`, 1)
			refuse12(t, p, "structure inhabituelle")
		})
	}
	for _, file := range []string{"word/header1.xml", "Word/FOOTER2.xml", "word/footnotes.xml", "word/endnotes.xml"} {
		t.Run(file, func(t *testing.T) { refuse12(t, officeFixture([2]string{file, "<p/>"}), "structure inhabituelle") })
	}
	for _, tc := range []struct{ role, file string }{
		{"header", "word/footer1.xml"}, {"comments", "word/endnotes.xml"}, {"styles", "docProps/styles.xml"},
		{"numbering", "word/styles.xml"}, {"package", "word/media/image.png"}, {"oleObject", "customXml/item1.xml"},
		{"customXml", "word/footnotes.xml"}, {"image", "word/activeX/controle.png"},
	} {
		t.Run(tc.role, func(t *testing.T) { refuse12(t, linked12(tc.role, tc.file, "<x/>"), "structure inhabituelle") })
	}
	p := section11("header", "word/header1.xml", "default")
	p = append(p, [2]string{"word/_rels/header1.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="plan" Type="` + docRel + `image" Target="../docProps/plan.png"/></Relationships>`}, [2]string{"docProps/plan.png", illustration(t)})
	refuse12(t, p, "structure inhabituelle")
}

func TestPasse12Casse(t *testing.T) {
	p := section11("header", "word/header1.xml", "default")
	p[3][0] = "WORD/Header1.XML"
	p[4][0] = "Word/_RELS/Document.xml.RELS"
	i, err := Preflight("carte.docx", zipData(t, p))
	if err != nil || !strings.Contains(i.text.String(), "Corail") {
		t.Fatal("texte absent", err)
	}
	for _, tc := range []struct{ tag, reason string }{{"<w:vanish/>", "masqué"}, {`<w:fldSimple w:instr="DDE"/>`, "champ DDE"}} {
		q := append([][2]string(nil), p...)
		q[3][1] = strings.Replace(q[3][1], "<w:r>", "<w:r>"+tc.tag, 1)
		refuse12(t, q, tc.reason)
	}
	refuse12(t, append(p, [2]string{"word/header1.xml", p[3][1]}), "double")
}
