package main

import (
	"strings"
	"testing"
)

func TestPasse14Couleurs(t *testing.T) {
	const warning = "Du texte peut être invisible à l’écran et figurer dans le PDF. Vérifiez les couleurs du texte et du fond."
	for _, tc := range []struct {
		name, props string
		warn        bool
	}{
		{"blanc", `<w:color w:val="fFfFfF"/>`, true},
		{"noir", `<w:color w:val="000000"/>`, false},
		{"identiques", `<w:color w:val="123ABC"/><w:shd w:val="clear" w:fill="123abc"/>`, true},
		{"inverses", `<w:shd w:val="clear" w:fill="123ABC"/><w:color w:val="123ABC"/>`, true},
		{"distinctes", `<w:color w:val="000000"/><w:shd w:val="clear" w:fill="FFFFFF"/>`, false},
		{"automatique", `<w:color w:val="auto"/><w:shd w:val="clear" w:fill="auto"/>`, false},
		{"passages-separes", `<w:color w:val="123ABC"/></w:rPr><w:t>Neige</w:t></w:r></w:p><w:p>
 <w:r><w:rPr><w:shd w:val="clear" w:fill="123ABC"/>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := wordParts("")
			p[2][1] = `<w:document xmlns:w="` + wordNS + `"><w:background w:color="FFFFFF"/><w:body><w:p>
 <w:r><w:rPr>` + tc.props + `</w:rPr><w:t>Hermine</w:t></w:r>
 </w:p></w:body></w:document>`
			pdf, note := verifiedDocument(t, tc.name+".docx", zipData(t, p))
			text := strings.TrimSpace(pdfText(t, pdf))
			t.Logf("Texte extrait du PDF : %q", text)
			if !strings.Contains(text, "Hermine") || strings.Contains(note, warning) != tc.warn {
				t.Error(text, note)
			}
		})
	}
	t.Run("entete", func(t *testing.T) {
		p := section11("header", "word/header1.xml", "default")
		p[3][1] = `<w:hdr xmlns:w="` + wordNS + `"><w:tbl><w:tblGrid><w:gridCol w:w="2800"/></w:tblGrid><w:tr><w:tc>
 <w:tcPr><w:shd w:val="clear" w:fill="203040"/></w:tcPr>
 <w:p><w:r><w:rPr><w:color w:val="FFFFFF"/></w:rPr><w:t>Corail</w:t></w:r></w:p>
 </w:tc></w:tr></w:tbl></w:hdr>`
		if note := checkDocument(t, "entete.docx", zipData(t, p)); !strings.Contains(note, warning) {
			t.Error(note)
		}
	})
}
