package main

import (
	"alchidocs/internal/run"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func verifyFooters(t *testing.T, pdf []byte, want ...string) {
	t.Helper()
	if _, e := exec.LookPath("pdftotext"); e != nil {
		t.Log("lecteur indépendant indisponible")
		return
	}
	path := filepath.Join(t.TempDir(), "essai.pdf")
	if e := os.WriteFile(path, pdf, 0600); e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(t.Context(), "pdftotext", "-layout", path, "-")
	out, e := cmd.Output()
	if e != nil {
		t.Fatal(e)
	}
	pages := strings.Split(strings.TrimSpace(string(out)), "\f")
	if len(pages) != len(want) {
		t.Fatal(len(pages))
	}
	for j, page := range pages {
		if !strings.HasSuffix(strings.Join(strings.Fields(page), ""), strings.ReplaceAll(want[j], " ", "")) {
			t.Fatal(j+1, page)
		}
	}
	t.Log("Pieds relus avec pdftotext", want)
}

func TestDocumentsAutomatiques(t *testing.T) {
	ns := ` xmlns:w="` + wordNS + `"`
	const props = `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`
	for _, tc := range []struct{ name, body, kind, file, xml, want string }{
		{"itineraire", `<w:p><w:pPr><w:pStyle w:val="Heading1"/>` + props + `</w:pPr><w:r><w:t>Canal</w:t></w:r></w:p><w:p><w:pPr>` + props + `</w:pPr><w:r><w:t>Halte</w:t></w:r></w:p>`,
			"numbering", "numbering.xml", `<w:numbering` + ns + `><w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num></w:numbering>`, "1. Canal 2. Halte"},
		{"catalogue", `<w:p><w:r><w:fldChar w:fldCharType="begin"/><w:instrText xml:space="preserve"> TOC \o "1-3" \u </w:instrText><w:fldChar w:fldCharType="separate"/><w:t>Gravure 1</w:t><w:fldChar w:fldCharType="end"/></w:r></w:p><w:p><w:pPr><w:pStyle w:val="Heading1"/><w:outlineLvl w:val="0"/></w:pPr><w:bookmarkStart w:id="0" w:name="art"/><w:r><w:t>Gravure</w:t></w:r><w:bookmarkEnd w:id="0"/></w:p><w:p><w:r><w:t xml:space="preserve">Voir </w:t></w:r><w:fldSimple w:instr="REF art"><w:r><w:t>Gravure</w:t></w:r></w:fldSimple></w:p>`, "styles", "styles.xml", `<w:styles` + ns + `><w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:outlineLvl w:val="0"/></w:pPr></w:style></w:styles>`, "Gravure 1 Gravure Voir Gravure"},
		{"moulin", `<w:p><w:r><w:t>Meule</w:t><w:footnoteReference w:id="1"/></w:r></w:p>`, "footnotes", "footnotes.xml", `<w:footnotes` + ns + `><w:footnote w:id="1"><w:p><w:r><w:footnoteRef/><w:t> En granit</w:t></w:r></w:p></w:footnote></w:footnotes>`, "En granit"},
		{"saisons", `<w:p><w:r><w:t>Hiver</w:t><w:br w:type="page"/><w:t>Printemps</w:t></w:r></w:p><w:sectPr><w:footerReference w:type="default" r:id="rel"/></w:sectPr>`, "footer", "footer1.xml", `<w:ftr` + ns + `><w:p><w:r><w:t>Page </w:t></w:r><w:fldSimple w:instr="PAGE"><w:r><w:t>1</w:t></w:r></w:fldSimple><w:r><w:t> sur </w:t></w:r><w:fldSimple w:instr="NUMPAGES"><w:r><w:t>2</w:t></w:r></w:fldSimple></w:p></w:ftr>`, "Page 1 sur 2 Hiver Page 2 sur 2 Printemps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := wordParts("")
			p[2][1] = `<w:document` + ns + ` xmlns:r="` + strings.TrimSuffix(docRel, "/") + `"><w:body>` + tc.body + `</w:body></w:document>`
			if tc.file != "" {
				p = append(p, [2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="rel" Type="` + docRel + tc.kind + `" Target="` + tc.file + `"/></Relationships>`}, [2]string{"word/" + tc.file, tc.xml})
			}
			data := zipData(t, p)
			pdf, e := exchange(t.Context(), target(t), data, nil)
			if e != nil {
				t.Fatal(e)
			}
			if pdf[0] == fontWarning {
				pdf = pdf[1:]
			}
			got := strings.Join(strings.Fields(pdfText(t, pdf)), " ")
			compact := strings.NewReplacer(" ", "", ".", "")
			if !strings.Contains(compact.Replace(got), compact.Replace(tc.want)) {
				t.Error(got)
			}
			if tc.kind == "footer" {
				verifyFooters(t, pdf, "Page 1 sur 2", "Page 2 sur 2")
			}
			i, e := Preflight(tc.name+".docx", data)
			if e != nil {
				t.Fatal(e)
			}
			e = i.validate(t.Context(), pdf)
			note := i.note()
			hasDigits := tc.name == "catalogue" || tc.name == "saisons"
			if e != nil || !strings.Contains(note, run.WordNotice) || strings.Contains(note, "ambigu") || strings.Contains(note, "numériques") != hasDigits {
				t.Error(got, e, note)
			}
			if tc.name == "itineraire" {
				if !strings.Contains(note, "2 mots du PDF sans correspondance") || !strings.Contains(note, "numérotation automatique") {
					t.Error(note)
				}
			} else if strings.Contains(note, "mot") {
				t.Error(note)
			}
		})
	}
}
