package main

import (
	"strings"
	"testing"
)

func TestPasse15CouleursImbriquees(t *testing.T) {
	const warning = "Du texte peut être invisible à l’écran et figurer dans le PDF. Vérifiez les couleurs du texte et du fond."
	const white = `<w:rPr><w:color w:val="FFFFFF"/></w:rPr>`
	for _, tc := range []struct {
		name, outer, inner string
		warn               bool
	}{
		{"blanc-exterieur", white, "", true},
		{"blanc-interieur", "", white, false},
		{"fond-identique", `<w:rPr><w:color w:val="123ABC"/><w:shd w:fill="123ABC"/></w:rPr>`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := wordParts("")
			// Une espace dans la forme pour que seul « Hermine » puisse déclencher l’avertissement.
			p[2][1] = `<w:document xmlns:w="` + wordNS + `" xmlns:v="urn:schemas-microsoft-com:vml"><w:body>
 <w:p><w:r>` + tc.outer + `<w:pict><v:rect style="position:absolute;margin-top:96pt;width:120pt;height:36pt">
 <v:textbox><w:txbxContent><w:p><w:r>` + tc.inner + `<w:t xml:space="preserve"> </w:t></w:r></w:p></w:txbxContent></v:textbox>
 </v:rect></w:pict><w:t>Hermine</w:t></w:r></w:p></w:body></w:document>`
			pdf, note := verifiedDocument(t, tc.name+".docx", zipData(t, p))
			if !strings.Contains(pdfText(t, pdf), "Hermine") {
				t.Fatal("Hermine absent du PDF")
			}
			if got := strings.Contains(note, warning); got != tc.warn {
				t.Errorf("avertissement de couleur obtenu %t, attendu %t", got, tc.warn)
			}
		})
	}
}
