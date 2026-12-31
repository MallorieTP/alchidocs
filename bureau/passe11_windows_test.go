package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/run"
)

func TestPasse11Tableau(t *testing.T) {
	p := wordParts("")
	p[2][1] = `<w:document xmlns:w="` + wordNS + `"><w:body><w:tbl><w:tblGrid><w:gridCol w:w="3000"/><w:gridCol w:w="3000"/></w:tblGrid>
 <w:tr><w:tc><w:p><w:r><w:t>Cour</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Jardin</w:t></w:r></w:p></w:tc></w:tr>
 <w:tr><w:tc><w:p/></w:tc><w:tc><w:p><w:r><w:t>X</w:t></w:r></w:p></w:tc></w:tr>
 </w:tbl><w:p/></w:body></w:document>`
	note := checkDocument(t, "scène.docx", zipData(t, p))
	r := run.Result{Made: []run.Made{{Office: []string{note}}}}
	if r.ExitCode() != 1 || !strings.Contains(note, "lignes, les colonnes et la correspondance entre les cellules") {
		t.Fatal(note)
	}
}

func TestPasse11Visibilite(t *testing.T) {
	shape := func(style string) [][2]string {
		p := wordParts("")
		p[2][1] = `<w:document xmlns:w="` + wordNS + `" xmlns:v="urn:schemas-microsoft-com:vml"><w:body>
 <w:p><w:r><w:t>Phare</w:t></w:r><w:r><w:pict>
 <v:rect style="position:absolute;margin-top:96pt;width:120pt;height:36pt;` + style + `">
 <v:textbox><w:txbxContent><w:p><w:r><w:t>Corail</w:t></w:r></w:p></w:txbxContent></v:textbox>
 </v:rect></w:pict></w:r></w:p><w:sectPr><w:pgSz w:w="11906" w:h="16838"/></w:sectPr></w:body></w:document>`
		return p
	}
	// Le mode « première page différente » est désactivé (pas de titlePg).
	first := section11("header", "word/header1.xml", "first")
	for _, tc := range []struct {
		name  string
		parts [][2]string
	}{
		{"masquée", shape("visibility:hidden")}, {"hors-page", shape("mso-position-horizontal-relative:page;margin-left:1200pt")}, {"première", first},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rendered []byte
			out, note, reason, err := prepare(t.Context(), "récif.docx", zipData(t, tc.parts), func(ctx context.Context, b []byte) ([]byte, error) {
				response, e := exchange(ctx, target(t), b, nil)
				if e != nil {
					t.Fatal(e)
				}
				rendered = response
				if len(rendered) > 0 && rendered[0] == fontWarning {
					rendered = rendered[1:]
				}
				return response, nil
			})
			t.Logf("PDF accepté=%t, bilan=%s, refus=%s", len(out) > 0, note, reason)
			if err != nil {
				t.Fatal(err)
			}
			if len(rendered) == 0 {
				if tc.name != "masquée" || !strings.Contains(reason, "masqué") {
					t.Fatal("refus inattendu", reason)
				}
				return
			}
			check := func(s string) bool {
				var text strings.Builder
				words(s, func(w string) { text.WriteString(w) })
				if !strings.Contains(text.String(), "phare") {
					t.Fatal("texte principal absent")
				}
				return strings.Contains(text.String(), "corail")
			}
			shown := check(pdfText(t, rendered))
			t.Logf("texte témoin extrait=%t", shown)
			if _, e := exec.LookPath("pdftotext"); e == nil {
				file := filepath.Join(t.TempDir(), "recif.pdf")
				if e := os.WriteFile(file, rendered, 0600); e != nil {
					t.Fatal(e)
				}
				other, e := exec.CommandContext(t.Context(), "pdftotext", "-layout", "-enc", "UTF-8", file, "-").Output()
				if e != nil || check(string(other)) {
					t.Fatal("texte inattendu dans la page", e)
				}
				t.Log("pdftotext -layout : témoin absent de la page")
			}
			switch tc.name {
			case "masquée":
				t.Fatal("forme masquée transmise au moteur")
			case "hors-page":
				if !shown || len(out) == 0 || !strings.Contains(note, "invisible dans Word") || !strings.Contains(note, "hors page") {
					t.Error("rendu ou signalement inattendu")
				}
			case "première":
				if shown || len(out) != 0 || !strings.Contains(reason, "texte manquant") {
					t.Error("en-tête inactif non détecté")
				}
			}
		})
	}
}
