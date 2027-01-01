package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"unicode"

	"github.com/itsgiahung/topdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func renduEssai(t *testing.T, data []byte) []byte {
	t.Helper()
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("USERPROFILE", "")
	pdf, e := (topdf.Options{}).Convert(t.Context(), data)
	if e != nil {
		t.Fatal(e)
	}
	return pdf
}

func TestLectureContinue(t *testing.T) {
	data := sampleWord(t, "<w:p><w:r><w:t>Début</w:t><w:br w:type=\"page\"/><w:t>Suite</w:t></w:r></w:p>")
	pdf := renduEssai(t, data)
	if len(samplePages(t, pdf)) != 2 {
		t.Fatal("Deux pages sont attendues.")
	}
	i, e := Preflight("cours.docx", wordDocument(t, "Suite"))
	if e != nil {
		t.Fatal(e)
	}
	if e = i.validate(t.Context(), pageEssai(t, pdf, "")); e != nil {
		t.Error(e)
	}
	for _, op := range []string{"BT /Test 11 Tf <FFFF> Tj ET", "BT <FFFF>Tj%fin", "BT\n/Test 11 Tf\n<FFFF> Tj <FFFF> Tj\nET", "BT /Test 11 Tf [<FFFF>] TJ ET", "BT /Test 11 Tf <FFFF> ' ET", "BT /Test 11 Tf 1 2 <FFFF> \" ET"} {
		if e = i.validate(t.Context(), pageEssai(t, pdf, op)); e == nil || !strings.Contains(e.Error(), "structure de page inattendue") {
			t.Error(op, e)
		}
	}
}

func TestSignesComptes(t *testing.T) {
	pdf := renduEssai(t, wordDocument(t, "A"))
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	doc, e := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf), conf)
	if e != nil {
		t.Fatal(e)
	}
	_, _, attrs, e := doc.PageDict(t.Context(), 1, false)
	if e != nil {
		t.Fatal(e)
	}
	fonts, e := doc.DereferenceDict(attrs.Resources["Font"])
	if e != nil {
		t.Fatal(e)
	}
	var a string
	for _, f := range fonts {
		m, e := glyphs(doc, f)
		if e != nil {
			t.Fatal(e)
		}
		for k, s := range m {
			if s == "A" {
				a = fmt.Sprintf("%04X", k)
			}
		}
	}
	if a == "" {
		t.Fatal("Lettre absente.")
	}
	const start = "BT\n/Test 11 Tf\n<"
	page := pageEssai(t, pdf, start+strings.Repeat(a+"FFFF", 100)+"> Tj\nET\n")
	for _, suffix := range []string{"", "Z", "7", "𠀀"} {
		i, e := Preflight("classe.docx", wordDocument(t, strings.Repeat("A｜ ", 100)+suffix))
		if e != nil {
			t.Fatal(e)
		}
		e = i.validate(t.Context(), page)
		if suffix == "" {
			if e != nil || !strings.Contains(i.note(), "100 signes n'ont pas pu être dessinés, faute de police adaptée. Ils manquent dans le PDF ou y apparaissent comme des cases vides.") {
				t.Error(e, i.note())
			}
		} else if e == nil || !strings.Contains(e.Error(), "caractère sans correspondance") || !strings.Contains(e.Error(), "100 signes") {
			t.Error(suffix, e)
		}
	}
	// Les cinq signes peuvent être disponibles sur le poste. Imposer
	// ici cinq codes inconnus entre deux lettres de la police du moteur.
	i, e := Preflight("classe.docx", wordDocument(t, "A｜「」＿　A"))
	if e != nil {
		t.Fatal(e)
	}
	five := pageEssai(t, pdf, start+a+strings.Repeat("FFFF", 5)+a+"> Tj\nET\n")
	e = i.validate(t.Context(), five)
	note := i.note()
	if e != nil || !strings.Contains(note, "5 signes n'ont pas pu être dessinés") || strings.Index(note, "5 signes") > strings.Index(note, "Éléments non vérifiés") || strings.Contains(note, "non retrouvé") {
		t.Error(e, note)
	}
	i, e = Preflight("classe.docx", wordDocument(t, "A"))
	if e != nil {
		t.Fatal(e)
	}
	if e = i.validate(t.Context(), withoutUnicode(t, page)); e == nil || !strings.Contains(e.Error(), "police sans correspondance") || !strings.Contains(e.Error(), "0 caractères extraits") {
		t.Error(e)
	}
}

func TestSignesMoteur(t *testing.T) {
	if !unicode.IsDigit('\U00010d41') || !unicode.IsLetter('\U00010d50') {
		t.Fatal("Les caractères d’essai doivent être un chiffre et une lettre.")
	}
	para := func(s string) string { return "<w:p><w:r><w:t>" + s + "</w:t></w:r></w:p>" }
	base := para(strings.Repeat("Atelier de poterie. ", 40))
	header := section11("header", "word/header1.xml", "default")
	header[2][1] = strings.Replace(header[2][1], "Phare", strings.Repeat("Accueil ", 110), 1)
	header[3][1] = strings.Replace(header[3][1], "Corail", "𠀀", 1)
	note := sampleWord(t, base+"<w:p><w:r><w:footnoteReference w:id=\"1\"/></w:r></w:p>", wordDocumentRelation("footnotes", "footnotes.xml"), [2]string{"word/footnotes.xml", "<w:footnotes xmlns:w=\"" + wordNS + "\"><w:footnote w:id=\"1\">" + para("𠀀") + "</w:footnote></w:footnotes>"})
	table := func(title string) []byte {
		return sampleWord(t, "<w:tbl><w:tblGrid><w:gridCol w:w=\"9000\"/></w:tblGrid>"+ligneEssai(title, true)+strings.Repeat(ligneEssai("Stock disponible", false), 65)+"</w:tbl>")
	}
	for _, tc := range []struct {
		name   string
		data   []byte
		letter string
	}{
		{"ponctuation", sampleWord(t, para("Atelier｜「cours」＿　école")), ""},
		{"isolé", sampleWord(t, base+para("𠀀")), "𠀀"},
		{"collé", sampleWord(t, base+para("cours𠀀")), "𠀀"},
		{"chiffre", sampleWord(t, base+para("\U00010d41")), "\U00010d41"},
		{"lettre", sampleWord(t, base+para("\U00010d50")), "\U00010d50"},
		{"en-tête", zipData(t, header), "𠀀"},
		{"note", note, "𠀀"},
		{"tableau", table("Liste des fournitures pour les ateliers de poterie 𠀀"), "𠀀"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf := renduEssai(t, tc.data)
			pages := samplePages(t, pdf)
			i, e := Preflight("atelier.docx", tc.data)
			if e != nil {
				t.Fatal(e)
			}
			e = i.validate(t.Context(), pdf)
			t.Log(len(pages), e)

			if tc.name == "tableau" && len(pages) < 2 {
				t.Error("Le tableau doit couvrir plusieurs pages.")
			}
			if tc.letter == "" {
				t.Log(pages, i.note())
				if e != nil || pages[0] != "Atelier｜「cours」＿ école" && !strings.Contains(i.note(), "faute de police adaptée") {
					t.Error("Le bilan doit signaler les signes absents.")
				}
			} else if strings.Contains(strings.Join(pages, ""), tc.letter) {
				if e != nil {
					t.Error(e)
				}
			} else if e == nil || !strings.Contains(e.Error(), "caractère sans correspondance") || !strings.Contains(e.Error(), signCount(len(pages))) {
				t.Error("La perte doit être refusée et expliquée.")
			}
		})
	}
}

func TestMotDeLaReprise(t *testing.T) {
	for _, size := range []int{50, 2000} {
		var table strings.Builder
		table.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9000" w:type="dxa"/><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid><w:gridCol w:w="1500"/><w:gridCol w:w="7500"/></w:tblGrid>`)
		for n := 0; n <= size; n++ {
			a, b := fmt.Sprint(n), "Stock disponible en magasin"
			table.WriteString("<w:tr><w:trPr><w:cantSplit/>")
			switch n {
			case 0:
				table.WriteString("<w:tblHeader/>")
				a, b = "Approvisionnement", "Liste des fournitures pour les ateliers de poterie du premier trimestre"
			case 25:
				a = "trimestre"
			}
			table.WriteString("</w:trPr>")
			for _, cell := range []struct {
				width int
				text  string
			}{{1500, a}, {7500, b}} {
				fmt.Fprintf(&table, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr><w:p><w:r><w:t>%s</w:t></w:r></w:p></w:tc>`, cell.width, cell.text)
			}
			table.WriteString("</w:tr>")
		}
		data := sampleWord(t, table.String()+"</w:tbl><w:p/>")
		pdf := renduEssai(t, data)
		pages := samplePages(t, pdf)
		i, e := Preflight("poterie.docx", data)
		if e != nil {
			t.Fatal(e)
		}
		e = i.validate(t.Context(), pdf)
		t.Log(len(pages), e, i.note())
		if len(pages) < 2 || e != nil || !strings.Contains(i.note(), fmt.Sprintf("%d mots répétés", 13*(len(pages)-1))) || !strings.Contains(i.note(), "1 mot sur") {
			t.Fatal("La reprise doit laisser le mot de la ligne 25 disponible.")
		}
	}
}
