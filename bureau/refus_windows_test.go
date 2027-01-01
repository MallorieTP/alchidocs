package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func sampleWord(t *testing.T, body string, extra ...[2]string) []byte {
	t.Helper()
	p := officeFixture(extra...)
	p[2][1] = `<w:document xmlns:w="` + wordNS + `" xmlns:r="` + strings.TrimSuffix(docRel, "/") + `" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" xmlns:v="urn:schemas-microsoft-com:vml" xmlns:a="` + openXML + `drawingml/2006/main" xmlns:wp="` + openXML + `drawingml/2006/wordprocessingDrawing"><w:body>` + body + `</w:body></w:document>`
	return zipData(t, p)
}

func samplePages(t *testing.T, pdf []byte) []string {
	t.Helper()
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	doc, err := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf), conf)
	if err != nil {
		t.Fatal(err)
	}
	var pages []string
	for n := 1; n <= doc.PageCount; n++ {
		var b strings.Builder
		err = pageText(t.Context(), doc, n, &b, new(int))
		pages = append(pages, strings.Join(strings.Fields(b.String()), " "))
		if err != nil {
			t.Log("Lecture interrompue.", err)
			break
		}
	}
	return pages
}

func TestEnteteCoupe(t *testing.T) {
	var table strings.Builder
	table.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9000" w:type="dxa"/><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid><w:gridCol w:w="1500"/><w:gridCol w:w="7500"/></w:tblGrid>`)
	for n := 0; n <= 50; n++ {
		a, b := fmt.Sprint(n), "Stock disponible en magasin"
		table.WriteString(`<w:tr><w:trPr><w:cantSplit/>`)
		if n == 0 {
			table.WriteString(`<w:tblHeader/>`)
			a, b = "Approvisionnement", "Liste des fournitures pour les ateliers de poterie du premier trimestre"
		}
		fmt.Fprintf(&table, `</w:trPr><w:tc><w:tcPr><w:tcW w:w="1500" w:type="dxa"/></w:tcPr><w:p><w:r><w:t>%s</w:t></w:r></w:p></w:tc><w:tc><w:tcPr><w:tcW w:w="7500" w:type="dxa"/></w:tcPr><w:p><w:r><w:t>%s</w:t></w:r></w:p></w:tc></w:tr>`, a, b)
	}
	data := sampleWord(t, table.String()+"</w:tbl><w:p/>")
	pdf, err := exchange(t.Context(), target(t), data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pdf[0] == fontWarning {
		pdf = pdf[1:]
	}
	pages := samplePages(t, pdf)
	if len(pages) < 2 {
		t.Fatal("Le tableau tient sur une page.")
	}
	for n, page := range pages {
		t.Logf("Page %d : %.105s", n+1, page)
		head, _, ok := strings.Cut(page, " Liste des fournitures")
		if !ok || !strings.Contains(head, " ") || strings.ReplaceAll(head, " ", "") != "Approvisionnement" {
			t.Error("La coupure attendue est absente.")
		}
	}
	out, note, reason, err := prepare(t.Context(), "atelier.docx", data, func(context.Context, []byte) ([]byte, error) { return pdf, nil })
	t.Log(note, reason)
	if err != nil || len(out) == 0 || reason != "" || !strings.Contains(note, fmt.Sprintf("%d mots répétés", 13*(len(pages)-1))) || !strings.Contains(note, "non retrouvé tel quel") {
		t.Error("La reprise doit être signalée et la première coupure doit rester visible.", err)
	}
}
