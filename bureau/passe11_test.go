package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func section11(role, file, variant string) [][2]string {
	tag := map[string]string{"header": "hdr", "footer": "ftr"}[role]
	p := wordParts("Phare")
	p[0][1] = strings.Replace(p[0][1], "</Types>", `<Override PartName="/`+file+`" ContentType="`+mainMIME+`wordprocessingml.`+role+`+xml"/></Types>`, 1)
	p[2][1] = `<w:document xmlns:w="` + wordNS + `" xmlns:r="` + strings.TrimSuffix(docRel, "/") + `"><w:body>
 <w:p><w:r><w:t>Phare</w:t></w:r></w:p><w:sectPr><w:` + role + `Reference w:type="` + variant + `" r:id="bord"/></w:sectPr></w:body></w:document>`
	target := "/" + file
	if strings.HasPrefix(file, "word/") {
		target = strings.TrimPrefix(file, "word/")
	}
	return append(p, [2]string{file, `<w:` + tag + ` xmlns:w="` + wordNS + `"><w:p><w:r><w:t>Corail</w:t></w:r></w:p></w:` + tag + `>`},
		[2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="bord" Type="` + docRel + role + `" Target="` + target + `"/></Relationships>`})
}

func TestPasse11Conflits(t *testing.T) {
	for _, tc := range []struct{ role, file string }{
		{"header", "word/comments-header.xml"}, {"footer", "word/commentsFooter.xml"},
		{"footer", "word/glossary/bord.xml"}, {"header", "customXml/haut.xml"},
		{"footer", "word/embeddings/bas.xml"}, {"header", "docProps/haut.xml"},
		{"footer", "word/stylesWithEffects.xml"}, {"header", "word/media/image.png"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data := zipData(t, section11(tc.role, tc.file, "default"))
			original := bytes.Clone(data)
			out, _, why, err := prepare(t.Context(), "port.docx", data, func(context.Context, []byte) ([]byte, error) { t.Fatal("rendu appelé"); return nil, nil })
			if err != nil || len(out) != 0 || !strings.Contains(why, "partie textuelle") || !bytes.Equal(data, original) {
				t.Fatal(why, err)
			}
		})
	}
}

func TestPasse11Commentaires(t *testing.T) {
	for _, name := range []string{"comments.xml", "avis.xml"} {
		p := wordParts("Mosaïque")
		p = append(p, [2]string{"word/" + name, `<comments xmlns="` + wordNS + `"><comment id="1"><p><r><t>Ocre</t></r></p></comment></comments>`},
			[2]string{"word/commentsPalette.xml", `<palette/>`},
			[2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="avis" Type="` + docRel + `comments" Target="` + name + `"/></Relationships>`})
		data := zipData(t, p)
		i, err := Preflight("motif.docx", data)
		if err != nil {
			t.Fatal(err)
		}
		b, err := i.renderInput(data)
		if err != nil || bytes.Contains(b, []byte("word/"+name)) || !bytes.Contains(b, []byte("word/commentsPalette.xml")) || !strings.Contains(i.note(), "Commentaires non reproduits") {
			t.Fatal("retrait incorrect", err)
		}
	}
}

func TestPasse11Roles(t *testing.T) {
	for _, role := range []string{"footnotes", "endnotes"} {
		p := wordParts("Lecture")
		p = append(p, [2]string{"word/glossary/Notes.xml", "<notes/>"},
			[2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="n" Type="` + docRel + role + `" Target="glossary/notes.xml"/></Relationships>`})
		if _, err := Preflight("article.docx", zipData(t, p)); err == nil || !strings.Contains(err.Error(), "partie textuelle") {
			t.Error(role, err)
		}
	}
}

func TestPasse11Repetition(t *testing.T) {
	const fixed = "Les pistes longeant le canal traversent trois villages"
	for _, role := range []string{"hdr", "ftr"} {
		const body = "Itinéraire"
		i := inspection{running: []runningPart{{textSpan{len(body), len(body) + len(fixed)}, role}}}
		got := fixed + " " + body + " " + fixed
		if err := i.compare(t.Context(), body, fixed, got, 1, len(got)); err != nil || !strings.Contains(i.note(), "8 mots répétés") {
			t.Error(role, err, i.note())
		}
		if err := i.compare(t.Context(), body, fixed, fixed+" "+body, 1, len(got)); err != nil || len(i.warnings) != 0 {
			t.Error("double attribution", err, i.note())
		}
		i.running[0].textSpan = textSpan{len(fixed), 2 * len(fixed)}
		if i.compare(t.Context(), fixed, fixed, fixed, 1, len(fixed)) == nil {
			t.Error("corps manquant accepté")
		}
	}
}

func TestPasse11DDE(t *testing.T) {
	for _, field := range []string{
		`<fldChar fldCharType="begin"/><instrText> d</instrText></r><r><instrText>DeAUTO </instrText><fldChar fldCharType="separate"/><fldChar fldCharType="end"/>`,
		`<fldSimple instr=" DDE "/>`,
		`<instrText>DD</instrText><instrText>E</instrText>`,
	} {
		if _, err := Preflight("index.docx", wordDocument(t, "Index</t>"+field+"<t>")); err == nil || !strings.Contains(err.Error(), "champ DDE") {
			t.Error(field, err)
		}
	}
}
