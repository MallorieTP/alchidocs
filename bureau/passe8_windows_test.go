package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPasse8Tableau(t *testing.T) {
	const title = "Relevé des températures du bassin pendant la saison"
	for _, repeat := range []bool{false, true} {
		var table strings.Builder
		table.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9000" w:type="dxa"/></w:tblPr><w:tblGrid><w:gridCol w:w="9000"/></w:tblGrid><w:tr>`)
		if repeat {
			table.WriteString("<w:trPr><w:tblHeader/></w:trPr>")
		}
		const cell = `<w:tc><w:tcPr><w:tcW w:w="9000" w:type="dxa"/></w:tcPr><w:p><w:r><w:t>%s</w:t></w:r></w:p></w:tc></w:tr>`
		fmt.Fprintf(&table, cell, title)
		for j := 1; j <= 160; j++ {
			fmt.Fprintf(&table, "<w:tr>"+cell, fmt.Sprintf("Station %d", j))
		}
		table.WriteString("</w:tbl>")
		p := wordParts("")
		p[2][1] = `<w:document xmlns:w="` + wordNS + `"><w:body>` + table.String() + `<w:p/><w:sectPr><w:pgSz w:w="11906" w:h="16838"/></w:sectPr></w:body></w:document>`
		data := zipData(t, p)
		pdf, e := exchange(t.Context(), target(t), data, nil)
		if e != nil {
			t.Fatal(e)
		}
		if pdf[0] == fontWarning {
			pdf = pdf[1:]
		}
		if _, e := exec.LookPath("pdftotext"); e == nil {
			file := filepath.Join(t.TempDir(), "sondes.pdf")
			if e := os.WriteFile(file, pdf, 0600); e != nil {
				t.Fatal(e)
			}
			text, e := exec.CommandContext(t.Context(), "pdftotext", "-layout", "-enc", "UTF-8", file, "-").Output()
			if e != nil {
				t.Fatal(e)
			}
			pages := strings.Split(strings.TrimSpace(string(text)), "\f")
			var counts []int
			for _, page := range pages {
				counts = append(counts, strings.Count(page, "Relevé"))
			}
			t.Logf("tblHeader=%v, titres par page %v", repeat, counts)
			if len(pages) < 3 || !strings.Contains(string(text), "Station 160") {
				t.Error("tableau incomplet")
			}
			for j, n := range counts {
				if (repeat || j == 0) && n != 1 || !repeat && j > 0 && n != 0 {
					t.Error("titre inattendu", j+1, n)
				}
			}
		} else {
			t.Log("pdftotext absent, lecture indépendante non effectuée")
		}
		out, note, reason, e := prepare(t.Context(), "sondes.docx", data, func(context.Context, []byte) ([]byte, error) { return pdf, nil })
		t.Log(note, reason)
		if repeat && !strings.Contains(note, "48 mots répétés par la mise en page") {
			t.Error("compte inattendu", note)
		}
		if e != nil || len(out) == 0 || reason != "" || strings.Contains(note, "mots répétés par la mise en page") != repeat {
			t.Error(e, note, reason)
		}
	}
}

func TestPasse8ParagrapheEtranger(t *testing.T) {
	pdf, _ := verifiedDocument(t, "affiche.docx", wordDocument(t, "Exposition</t></r></p><p><r><t>Des trains desservent chaque matin les gares voisines"))
	out, note, reason, e := prepare(t.Context(), "affiche.docx", wordDocument(t, "Exposition"), func(context.Context, []byte) ([]byte, error) { return pdf, nil })
	if e != nil || len(out) != 0 || note != "" || !strings.Contains(reason, "8 à la suite") || !strings.Contains(reason, "introuvable") {
		t.Error(e, reason)
	}
}
