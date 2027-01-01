package main

import (
	"context"
	"strings"
	"testing"

	"github.com/itsgiahung/topdf"
)

func TestConstructionsWord(t *testing.T) {
	// Un seul chargement du moteur pour ces petits fichiers fabriqués.
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("USERPROFILE", "")
	const run = `<w:r><w:t>Atelier scolaire</w:t></w:r>`
	const p = `<w:p>` + run + `</w:p>`
	const mc = `<mc:AlternateContent><mc:Choice Requires="w">` + p + `</mc:Choice><mc:Fallback>` + p + `</mc:Fallback></mc:AlternateContent>`
	const box = `<w:p><w:r><w:pict><v:shape style="width:160pt;height:60pt"><v:textbox><w:txbxContent>` + p + `</w:txbxContent></v:textbox></v:shape></w:pict></w:r></w:p>`
	const image = `<w:p><w:r><w:drawing><wp:inline><wp:extent cx="300000" cy="300000"/><wp:docPr id="2" name="Motif"/><a:graphic><a:graphicData uri="` + openXML + `drawingml/2006/picture">` + picture + `</a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`
	const bullet = `<w:numbering xmlns:w="` + wordNS + `"><w:abstractNum w:abstractNumId="2"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/><w:lvlText w:val="&#xF0A7;"/><w:rPr><w:rFonts w:ascii="Wingdings" w:hAnsi="Wingdings"/></w:rPr></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="2"/></w:num></w:numbering>`
	for _, tc := range []struct {
		name, body string
		extra      [][2]string
	}{
		{"contrôle", `<w:sdt><w:sdtPr/><w:sdtContent>` + p + `</w:sdtContent></w:sdt>`, nil},
		{"garde", `<w:sdt><w:sdtPr><w:docPartObj><w:docPartGallery w:val="Cover Pages"/></w:docPartObj></w:sdtPr><w:sdtContent>` + p + `</w:sdtContent></w:sdt><w:sectPr><w:titlePg/></w:sectPr>`, nil},
		{"alternative", mc, nil},
		{"alternative_en_ligne", `<w:p><w:r><mc:AlternateContent><mc:Choice Requires="w"><w:t>Atelier scolaire</w:t></mc:Choice><mc:Fallback><w:t>Atelier scolaire</w:t></mc:Fallback></mc:AlternateContent></w:r></w:p>`, nil},
		{"glyphe_rare", `<w:p><w:r><w:t>𠀀</w:t></w:r></w:p>`, nil},
		{"zone_dessin", `<w:p><w:r><w:drawing><wp:inline><wp:extent cx="3600000" cy="900000"/><wp:docPr id="1" name="Cours"/><a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:cNvSpPr txBox="1"/><wps:spPr><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></wps:spPr><wps:txbx><w:txbxContent>` + p + `</w:txbxContent></wps:txbx><wps:bodyPr/></wps:wsp></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`, nil},
		{"contrôle_en_ligne", `<w:p><w:sdt><w:sdtPr/><w:sdtContent>` + run + `</w:sdtContent></w:sdt></w:p>`, nil},
		{"zone", box, nil},
		{"cadre", `<w:p><w:pPr><w:framePr w:w="4000" w:h="800" w:wrap="around"/></w:pPr>` + run + `</w:p>`, nil},
		{"smartTag", `<w:p><w:smartTag w:element="cours">` + run + `</w:smartTag></w:p>`, nil},
		{"customXml", `<w:customXml w:element="cours">` + p + `</w:customXml>`, nil},
		{"altChunk", `<w:altChunk r:id="r1"/>`, [][2]string{wordDocumentRelation("aFChunk", "cours.html"), {"word/cours.html", "<html><body><p>Atelier scolaire</p></body></html>"}}},
		{"symbole", `<w:p><w:r><w:sym w:font="Wingdings" w:char="F0FC"/></w:r>` + run + `</w:p>`, nil},
		{"police", `<w:p><w:r><w:rPr><w:rFonts w:ascii="Wingdings" w:hAnsi="Wingdings"/></w:rPr><w:t>&#xF0FC;</w:t></w:r>` + run + `</w:p>`, nil},
		{"puce", `<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr>` + run + `</w:p>`, [][2]string{wordDocumentRelation("numbering", "numbering.xml"), {"word/numbering.xml", bullet}}},
		{"hors_plan", `<w:p><w:r><w:t>🌱 Atelier scolaire</w:t></w:r></w:p>`, nil},
		{"légende", image + p, [][2]string{{"word/media/motif.png", illustration(t)}, {"word/_rels/document.xml.rels", strings.Replace(wordDocumentRelation("image", "media/motif.png")[1], "r1", "img", 1)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := sampleWord(t, tc.body, tc.extra...)
			// On observe aussi le rendu brut du fragment HTML local, refusé au tri.
			pdf, err := (topdf.Options{}).Convert(t.Context(), data)
			if err != nil {
				t.Fatal(err)
			}
			pages := samplePages(t, pdf)
			out, note, reason, err := prepare(t.Context(), "ecole.docx", data, func(context.Context, []byte) ([]byte, error) { return pdf, nil })
			t.Logf("Pages %q. %s %s", pages, note, reason)
			if err != nil || len(pages) != 1 {
				t.Fatal(err)
			}
			if tc.name == "altChunk" {
				if len(out) != 0 || !strings.Contains(reason, "source externe") || pages[0] != "Atelier scolaire" {
					t.Error("Le fragment incorporé doit rester refusé.")
				}
				return
			}
			// Une police disponible sur un autre poste peut couvrir cet idéogramme.
			if tc.name == "glyphe_rare" && pages[0] == "𠀀" && len(out) > 0 {
				return
			}
			if tc.name == "alternative_en_ligne" || tc.name == "glyphe_rare" {
				want := "aucun texte"
				if tc.name == "glyphe_rare" {
					want = "caractère sans correspondance"
				}
				if pages[0] != "" || len(out) != 0 || !strings.Contains(reason, want) || !strings.Contains(reason, "0 caractères extraits") {
					t.Error("La cause du refus doit être précise.")
				}
				return
			}
			if len(out) == 0 || !strings.Contains(pages[0], "Atelier scolaire") {
				t.Error("Le texte attendu manque ou le contrôle a échoué.")
			}
			signs := map[string]string{"puce": "§▪", "symbole": "✓✔", "police": "✓✔", "hors_plan": "🌱"}
			if want := signs[tc.name]; want != "" && !strings.ContainsAny(pages[0], want) {
				t.Errorf("Le signe attendu est absent : %+q", pages[0])
			}
		})
	}
}
