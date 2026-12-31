package main

import (
	"strings"
	"testing"

	"alchidocs/internal/run"
)

func wordDocumentRelation(kind, target string) [2]string {
	return [2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="r1" Type="` + docRel + kind + `" Target="` + target + `"/></Relationships>`}
}

func TestPasse7ProductionsWord(t *testing.T) {
	for _, tc := range []struct{ name, source, pdf, want string }{
		{"sommaire", `<p><fldSimple instr="TOC"><r><t>Prairie 1 Bois 1</t></r></fldSimple></p><p><pPr><pStyle val="Heading1"/></pPr><r><t>Prairie</t></r></p><p><pPr><pStyle val="Heading1"/></pPr><r><t>Bois</t></r></p>`, "Prairie 1 Bois 1 Prairie Bois", "sommaire"},
		{"liste", `<p><pPr><numPr><numId val="1"/></numPr></pPr><r><t>Écorce</t></r></p>`, "Écorce", "numérotation"},
		{"renvoi", `<p><bookmarkStart id="1" name="lac"/><r><t>Étang </t></r><bookmarkEnd id="1"/><fldSimple instr="REF lac"><r><t>Mer</t></r></fldSimple></p>`, "Étang Mer", "renvois"},
		{"date", `<p><fldSimple instr="DATE"><r><t>12 avril 2025</t></r></fldSimple></p>`, "12 avril 2025", "date"},
		{"code fractionné", `<p><r><fldChar fldCharType="begin"/><instrText> RE</instrText><instrText>F </instrText><instrText>actuel</instrText><fldChar fldCharType="separate"/><t>Atelier</t><fldChar fldCharType="end"/></r></p>`, "Atelier", "renvois"},
		{"calcul", `<p><fldSimple instr="= 4 + 8"><r><t>12</t></r></fldSimple></p>`, "12", "champs calculés"},
		{"imbrique", `<p><fldSimple instr="IF"><fldSimple instr="PAGEREF plan"><r><t>un</t></r></fldSimple></fldSimple></p>`, "un", "renvois"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := wordParts("")
			p[2][1] = strings.Replace(p[2][1], "<p><r><t></t></r></p>", tc.source, 1)
			if tc.name == "liste" {
				p = append(p, wordDocumentRelation("numbering", "numbering.xml"))
				p = append(p, [2]string{"word/numbering.xml", `<numbering xmlns="` + wordNS + `"><abstractNum abstractNumId="2"><lvl ilvl="0"><numFmt val="decimal"/><lvlText val="%1."/></lvl></abstractNum><num numId="1"><abstractNumId val="2"/></num></numbering>`})
			}
			i, e := Preflight("nature.docx", zipData(t, p))
			if e != nil {
				t.Fatal(e)
			}
			e = i.compare(t.Context(), i.text.String(), "", tc.pdf, 1, len(tc.pdf))
			n := i.note()
			if e != nil || !strings.Contains(n, run.WordNotice) || !strings.Contains(n, tc.want) || !strings.Contains(n, "non vérifi") || (run.Result{Made: []run.Made{{Office: []string{n}}}}).ExitCode() != 1 {
				t.Error(e, n)
			}
		})
	}
}

func TestPasse7Suites(t *testing.T) {
	var i inspection
	fin := strings.Repeat(" sable", 594)
	if e := i.compare(t.Context(), "a b c d e c"+fin, "", "c"+fin, 1, 600); e != nil || strings.Contains(i.note(), "Longueur des suites ambiguë") || !strings.Contains(i.note(), "5 mots sur 600") {
		t.Error(e, i.note())
	}
	if e := i.compare(t.Context(), fin, "lac mer rive\njet quai", fin, 1, 600); e != nil || !strings.Contains(i.note(), "5 mots sur 599") {
		t.Error(e, i.note())
	}
}

func TestPasse7SansCaracteres(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"Falaise", "texte hors zone"},
		{`</t><pict><textbox><txbxContent><p><r><t>Grès</t></r></p></txbxContent></textbox></pict><t>`, "zones de texte"},
		{`</t><drawing><blip/></drawing><t>`, "images seules"},
	} {
		i, e := Preflight("cote.docx", wordDocument(t, tc.source))
		if e != nil {
			t.Fatal(e)
		}
		if tc.want == "images seules" {
			e = i.unreadablePDF(1, 0)
		} else {
			e = i.compare(t.Context(), i.text.String(), "", "", 1, 0)
		}
		if e == nil || !strings.Contains(e.Error(), tc.want) || !strings.Contains(e.Error(), "0 caractères") {
			t.Error(tc.want, e)
		}
	}
}

type originCase struct {
	name, category, phrase string
	data                   []byte
}

func origins(t *testing.T) []originCase {
	t.Helper()
	var cases []originCase
	const ns = ` xmlns:w="` + wordNS + `"`
	add := func(name, category, phrase, body, file, part, kind string) {
		p := wordParts("")
		body = `<w:p><w:r><w:t>Repère</w:t></w:r></w:p>` + body
		p[2][1] = `<w:document` + ns + ` xmlns:r="` + strings.TrimSuffix(docRel, "/") + `" xmlns:a="` + openXML + `drawingml/2006/main" xmlns:wp="` + openXML + `drawingml/2006/wordprocessingDrawing"><w:body>` + strings.ReplaceAll(body, "@", phrase) + `</w:body></w:document>`
		if file != "" {
			p = append(p, [2]string{file, strings.ReplaceAll(part, "@", phrase)})
		}
		if file == "docProps/core.xml" {
			p[1][1] = strings.Replace(p[1][1], "</Relationships>", `<Relationship Id="titre" Type="`+relNS+`/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`, 1)
		} else if kind != "" {
			p = append(p, [2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="img" Type="` + docRel + kind + `" Target="` + strings.TrimPrefix(file, "word/") + `"/></Relationships>`})
		}
		cases = append(cases, originCase{name, category, phrase, zipData(t, p)})
	}
	const para = `<w:p><w:r><w:t>@</w:t></w:r></w:p>`
	add("code", "codes de champ", "Les galets roulent au bord du petit ruisseau", `<w:p><w:r><w:fldChar w:fldCharType="begin"/><w:instrText> IF 1 = 2 "@" "Lisse" </w:instrText><w:fldChar w:fldCharType="separate"/><w:t>Lisse</w:t><w:fldChar w:fldCharType="end"/></w:r></w:p>`, "", "", "")
	add("proprietes", "propriétés du document", "Le carnet bleu contient plusieurs croquis de jardins", "", "docProps/core.xml", `<cp:coreProperties xmlns:cp="`+openXML+`package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>@</dc:title></cp:coreProperties>`, "")
	add("entete", "en-tête ou pied de page non utilisé", "Chaque saison apporte une nouvelle couleur aux feuillages", "", "word/header1.xml", `<w:hdr`+ns+`>`+para+`</w:hdr>`, "header")
	add("pied", "en-tête ou pied de page non utilisé", "Les horaires changent durant la période des récoltes", "", "word/footer1.xml", `<w:ftr`+ns+`>`+para+`</w:ftr>`, "footer")
	add("image", "texte de remplacement", "Une mosaïque de carreaux verts entoure la fontaine", `<w:p><w:r><w:drawing><wp:inline><wp:extent cx="300000" cy="300000"/><wp:docPr id="2" name="Motif" descr="@"/><a:graphic><a:graphicData uri="`+openXML+`drawingml/2006/picture">`+picture+`</a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`, "word/media/motif.png", illustration(t), "image")
	const gloss = `<w:glossaryDocument` + ns + `><w:docParts><w:docPart><w:docPartPr><w:name w:val="Modele"/></w:docPartPr><w:docPartBody>`
	const end = `</w:docPartBody></w:docPart></w:docParts></w:glossaryDocument>`
	const template = "word/glossary/document.xml"
	add("reserve", "espace réservé", "Inscrire ici la durée prévue pour chaque étape", `<w:sdt><w:sdtPr><w:placeholder><w:docPart w:val="Modele"/></w:placeholder><w:showingPlcHdr/></w:sdtPr><w:sdtContent><w:p/></w:sdtContent></w:sdt>`, template, gloss+para+end, "glossaryDocument")
	add("reserveVisible", "espace réservé", "Préciser le nombre de paniers disponibles au marché", `<w:sdt><w:sdtPr><w:placeholder><w:docPart w:val="Modele"/></w:placeholder><w:showingPlcHdr/></w:sdtPr><w:sdtContent>`+para+`</w:sdtContent></w:sdt>`, template, gloss+para+end, "glossaryDocument")
	add("bloc", "bloc de construction", "Une large allée longe la serre des orchidées", "", template, gloss+para+end, "glossaryDocument")
	add("commentaire", "commentaire", "La bordure sera terminée avant les premières gelées", "", "word/comments.xml", `<w:comments`+ns+`><w:comment w:id="0">`+para+`</w:comment></w:comments>`, "comments")
	add("suppression", "texte supprimé ou masqué", "Quatre bancs en bois entourent la grande table", "", template, gloss+`<w:p><w:del><w:r><w:delText>@</w:delText></w:r></w:del></w:p>`+end, "glossaryDocument")
	add("masque", "texte supprimé ou masqué", "La bibliothèque propose des visites pendant les vacances", "", template, gloss+`<w:p><w:r><w:rPr><w:vanish/></w:rPr><w:t>@</w:t></w:r></w:p>`+end, "glossaryDocument")
	add("objet", "partie incorporée", "Plier le tissu puis tracer une ligne droite", "", "word/embeddings/notice.txt", "@", "package")
	add("inconnu", "introuvable dans le fichier", "Un sentier rejoint les dunes depuis le phare", "", "", "", "")
	return cases
}
func originByName(t *testing.T, name string) originCase {
	t.Helper()
	for _, tc := range origins(t) {
		if tc.name == name {
			return tc
		}
	}
	t.Fatal("exemple absent")
	return originCase{}
}

func TestPasse7Origines(t *testing.T) {
	for _, tc := range origins(t) {
		t.Run(tc.name, func(t *testing.T) {
			i, e := Preflight("livret.docx", tc.data)
			if e != nil {
				t.Fatal(e)
			}
			body := i.text.String()
			got := body + " " + tc.phrase
			e = i.compare(t.Context(), body, "", got, 1, len(got))
			if tc.name == "reserveVisible" {
				// Déjà présent dans le texte attendu : la reprise est admise.
				if e != nil || !strings.Contains(i.note(), "8 mots répétés par la mise en page") {
					t.Error(e, i.note())
				}
				// Contrôler aussi la catégorie indépendamment du seuil de refus.
				v := vocabulary{ids: make(map[string]uint32), remaining: []int{0}}
				var ids []uint32
				words(tc.phrase, func(w string) { ids = append(ids, v.id(w)) })
				if cat := i.origins(t.Context(), &v, [][]uint32{ids}); !strings.Contains(cat, tc.category) {
					t.Error(cat)
				}
				return
			}
			if e == nil || !strings.Contains(e.Error(), tc.category) || strings.Contains(e.Error(), strings.Fields(tc.phrase)[3]+" "+strings.Fields(tc.phrase)[4]) {
				t.Error(tc.category, e)
			}
		})
	}
}

func TestPasse7PlusieursSuites(t *testing.T) {
	property := originByName(t, "proprietes")
	comment := originByName(t, "commentaire")
	p := wordParts("Début milieu fin")
	p[1][1] = strings.Replace(p[1][1], "</Relationships>", `<Relationship Id="app" Type="`+docRel+`extended-properties" Target="docProps/app.xml"/></Relationships>`, 1)
	p = append(p, [2]string{"docProps/app.xml", "<titre>" + property.phrase + "</titre>"}, [2]string{"word/comments.xml", "<comments><comment><t>" + comment.phrase + "</t></comment></comments>"})
	i, e := Preflight("paysage.docx", zipData(t, p))
	if e != nil {
		t.Fatal(e)
	}
	for _, tail := range []string{"", " inattendu"} {
		got := "Début " + property.phrase + tail + " milieu " + comment.phrase + " fin"
		e = i.compare(t.Context(), i.text.String(), "", got, 1, len(got))
		if e == nil || !strings.Contains(e.Error(), "commentaire") || strings.Contains(e.Error(), "propriétés") != (tail == "") || strings.Contains(e.Error(), "introuvable") != (tail != "") {
			t.Error(e)
		}
	}
}

func TestPasse7Styles(t *testing.T) {
	for _, style := range []string{"SousTitre", "Normal"} {
		p := wordParts("Lecture")
		p = append(p, wordDocumentRelation("styles", "styles.xml"))
		p[2][1] = strings.Replace(p[2][1], "<p>", "<p><pPr><pStyle val=\""+style+"\"/></pPr>", 1)
		p = append(p, [2]string{"word/styles.xml", `<styles xmlns="` + wordNS + `"><style styleId="Titre"><pPr><numPr><numId val="1"/></numPr></pPr></style><style styleId="SousTitre"><basedOn val="Titre"/></style></styles>`})
		i, e := Preflight("styles.docx", zipData(t, p))
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(i.note(), "numérotation") != (style == "SousTitre") {
			t.Error(style, i.note())
		}
	}
}
