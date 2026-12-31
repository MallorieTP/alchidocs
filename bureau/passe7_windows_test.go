package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func TestPasse7Moteur(t *testing.T) {
	for _, tc := range origins(t) {
		t.Run(tc.name, func(t *testing.T) {
			pdf, e := exchange(t.Context(), target(t), tc.data, nil)
			if e != nil {
				t.Fatal(e)
			}
			if pdf[0] == fontWarning {
				pdf = pdf[1:]
			}
			norm := func(s string) string {
				var b strings.Builder
				words(s, func(w string) { b.WriteString(w) })
				return b.String()
			}
			check := func(s string) bool {
				if !strings.Contains(norm(s), "repere") {
					t.Fatal("repère absent")
				}
				return strings.Contains(norm(s), norm(tc.phrase))
			}
			printed := check(pdfText(t, pdf))
			checkOtherObjects(t, pdf, tc.phrase)
			if tc.name == "reserveVisible" {
				i, e := Preflight("paniers.docx", tc.data)
				if e != nil {
					t.Fatal(e)
				}
				if e = i.validate(t.Context(), pdf); e != nil || len(i.warnings) != 0 {
					t.Error("espace déjà présent dans le texte attendu", e)
				}
			}
			t.Logf("suite imprimée = %t", printed)
			if _, e := exec.LookPath("pdftotext"); e == nil {
				file := filepath.Join(t.TempDir(), "essai.pdf")
				if e := os.WriteFile(file, pdf, 0600); e != nil {
					t.Fatal(e)
				}
				cmd := exec.CommandContext(t.Context(), "pdftotext", "-layout", "-enc", "UTF-8", file, "-")
				out, e := cmd.Output()
				if e != nil || check(string(out)) != printed {
					t.Fatal("lecture indépendante divergente", e)
				}
				t.Log("lecture indépendante concordante")
			} else {
				t.Log("pdftotext absent, lecture indépendante non effectuée")
			}
			if printed != (tc.name == "reserveVisible") {
				t.Error("rendu inattendu du texte annexe")
			}
		})
	}
}

func TestPasse7RefusPDFProduit(t *testing.T) {
	tc := originByName(t, "proprietes")
	pdf, _ := verifiedDocument(t, "fiche.docx", wordDocument(t, "Repère "+tc.phrase))
	out, note, reason, e := prepare(t.Context(), "livret.docx", tc.data, func(context.Context, []byte) ([]byte, error) { return pdf, nil })
	if e != nil || len(out) != 0 || note != "" || !strings.Contains(reason, tc.category) || !strings.Contains(reason, "8 à la suite") || strings.Contains(reason, "carnet") {
		t.Error(e, reason)
	}
}

// Hors texte dessiné : rechercher la phrase témoin dans les chaînes PDF
// (y compris les annotations et destinations) et dans les flux décodés.
// Les codes de glyphes sont contrôlés séparément par les deux lecteurs.
func checkOtherObjects(t *testing.T, pdf []byte, phrase string) {
	t.Helper()
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	doc, err := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf), conf)
	if err != nil {
		t.Fatal(err)
	}
	stringsRead, streams := 0, 0
	var key string
	check := func(s string, err error) {
		if err != nil {
			t.Fatal(err)
		}
		stringsRead++
		if strings.Contains(s, phrase) {
			t.Error("phrase présente hors texte dessiné", key)
		}
	}
	var visit func(types.Object)
	visit = func(o types.Object) {
		switch v := o.(type) {
		case types.StringLiteral:
			check(types.StringLiteralToString(v))
		case types.HexLiteral:
			check(types.HexLiteralToString(v))
		case types.Array:
			for _, item := range v {
				visit(item)
			}
		case types.Dict:
			for k, item := range v {
				key = k
				visit(item)
			}
		case types.StreamDict:
			visit(v.Dict)
			if err := v.Decode(); err != nil {
				t.Fatal(err)
			}
			streams++
			if bytes.Contains(v.Content, []byte(phrase)) || bytes.Contains(v.Content, []byte(types.EncodeUTF16String(phrase))[2:]) {
				t.Error("phrase dans un flux décodé", v.Dict["Type"])
			}
		}
	}
	for _, entry := range doc.Table {
		if !entry.Free {
			visit(entry.Object)
		}
	}
	if streams == 0 {
		t.Fatal("aucun flux examiné")
	}
	t.Logf("Hors texte : %d chaînes, %d flux décodés", stringsRead, streams)
}
