package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Garder une vraie police du moteur et varier seulement le contenu de la page.
func pageEssai(t *testing.T, pdf []byte, op string) []byte {
	t.Helper()
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	doc, err := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf), conf)
	if err != nil {
		t.Fatal(err)
	}
	d, _, a, err := doc.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	fonts, err := doc.DereferenceDict(a.Resources["Font"])
	if err != nil || len(fonts) != 1 {
		t.Fatal("Une seule police est attendue.", err)
	}
	for key := range fonts {
		op = strings.ReplaceAll(op, "/Test", "/"+key)
	}
	s, err := doc.NewStreamDictForBuf([]byte(op))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Encode(); err != nil {
		t.Fatal(err)
	}
	ref, err := doc.IndRefForNewObject(*s)
	if err != nil {
		t.Fatal(err)
	}
	d["Contents"] = *ref
	var b bytes.Buffer
	if err = api.WriteContext(t.Context(), doc, &b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCausesLecture(t *testing.T) {
	data := wordDocument(t, "Consultation")
	i, err := Preflight("soins.docx", data)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := exchange(t.Context(), target(t), data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pdf[0] == fontWarning {
		pdf = pdf[1:]
	}
	const font = "BT\n/Test 11 Tf\n"
	const structure = "structure de page inattendue"
	for _, tc := range []struct {
		name string
		file []byte
		want string
	}{
		{"vide", pageEssai(t, pdf, "q\nQ\n"), "aucun texte"},
		{"flux_vide", pageEssai(t, pdf, ""), "aucun texte"},
		{"police", withoutUnicode(t, pdf), "police sans correspondance de caractères"},
		{"caractère", pageEssai(t, pdf, font+"<FFFF> Tj\nET\n"), "caractère sans correspondance"},
		{"code_zéro", pageEssai(t, pdf, font+"<0000> Tj\nET\n"), "caractère sans correspondance"},
		{"octet", pageEssai(t, pdf, font+"<01> Tj\nET\n"), structure},
		{"opérateur", pageEssai(t, pdf, font+"<0001> '\nET\n"), structure},
		{"opérateur_inconnu", pageEssai(t, pdf, font+"[(AB)] XX\nET\n"), structure},
		{"sans_police", pageEssai(t, pdf, "BT\n<0001> Tj\nET\n"), structure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := i.validate(t.Context(), tc.file)
			t.Log(e)
			if e == nil || !strings.Contains(e.Error(), tc.want) || !strings.Contains(e.Error(), "0 caractères extraits") || strings.Contains(e.Error(), "Consultation") {
				t.Error("Le diagnostic est absent ou imprécis.")
			}
		})
	}
}
