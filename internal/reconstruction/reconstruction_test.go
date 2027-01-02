package reconstruction

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
		t.Fatal(e)
	}
}
func jsonPut(t *testing.T, dir, name string, v any) {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	put(t, dir, name, b)
}
func mkSource(t *testing.T) (string, string) {
	t.Helper()
	d := t.TempDir()
	b := []byte("%PDF-1.4\nfixture synthétique, jamais analysée par le module\n%%EOF")
	put(t, d, "source.pdf", b)
	return d, digest(b)
}
func out(t *testing.T) string { return filepath.Join(t.TempDir(), "sortie-neuve") }
func read(t *testing.T, p string) []byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func partMap(t *testing.T, b []byte) map[string]string {
	t.Helper()
	r, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	out := map[string]string{}
	for _, p := range r.File {
		f, e := p.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(f)
		f.Close()
		if e != nil {
			t.Fatal(e)
		}
		out[p.Name] = string(b)
		if strings.HasSuffix(p.Name, ".xml") || strings.HasSuffix(p.Name, ".rels") {
			d := xml.NewDecoder(bytes.NewReader(b))
			for {
				_, e = d.Token()
				if e == io.EOF {
					break
				}
				if e != nil {
					t.Fatalf("XML %s: %v", p.Name, e)
				}
			}
			if strings.Contains(string(b), `TargetMode="External"`) || strings.Contains(string(b), "vbaProject") {
				t.Fatal("relation externe/macro")
			}
		}
	}
	return out
}
func pngPage(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if e := png.Encode(&b, im); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func makeText(t *testing.T, d, sha string, body []byte) Manifest {
	put(t, d, "page-001.txt", body)
	m := Manifest{"ocr", sha, []Page{{Number: 1, File: "page-001.txt", SHA256: digest(body)}}}
	jsonPut(t, d, "manifest.json", m)
	return m
}
func makeTables(t *testing.T, d, sha string, v string) Tables {
	m := Tables{"tables_verified", sha, 1, true, "Lecture exacte d'une fixture", []Table{{Page: 1, Rows: [][]Cell{{{"text", v}, {"number", "42"}}, {{"text", "PALLETES"}, {"number", "17"}}}}}}
	jsonPut(t, d, "manifest.json", m)
	return m
}
func TestDOCXTexteEditableEtNotice(t *testing.T) {
	d, sha := mkSource(t)
	makeText(t, d, sha, []byte("Échantillon & <texte>\r\n042\tZ"))
	o := out(t)
	if e := Run(d, "source.pdf", "manifest.json", "docx", o); e != nil {
		t.Fatal(e)
	}
	m := partMap(t, read(t, filepath.Join(o, "reconstruction-texte.docx")))
	body := m["word/document.xml"]
	for _, s := range []string{"OCR automatique", "Page source 1", "Échantillon &amp; &lt;texte&gt;", `<w:t xml:space="preserve">042</w:t>`, `<w:tab/>`} {
		if !strings.Contains(body, s) {
			t.Fatalf("absent: %s", s)
		}
	}
	if _, ok := m["word/vbaProject.bin"]; ok {
		t.Fatal("macro")
	}
	if digest(read(t, filepath.Join(d, "source.pdf"))) != sha {
		t.Fatal("source modifiée")
	}
}
func TestPPTXPagesDansOrdre(t *testing.T) {
	d, sha := mkSource(t)
	colors := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}}
	m := Manifest{Format: "png", SourceSHA256: sha}
	for i, c := range colors {
		name := []string{"page-001.png", "page-002.png", "page-003.png"}[i]
		b := pngPage(t, 64+i, 48, c)
		put(t, d, name, b)
		m.Pages = append(m.Pages, Page{i + 1, name, 64 + i, 48, digest(b)})
	}
	jsonPut(t, d, "manifest.json", m)
	o := out(t)
	if e := Run(d, "source.pdf", "manifest.json", "pptx", o); e != nil {
		t.Fatal(e)
	}
	parts := partMap(t, read(t, filepath.Join(o, "reconstruction-visuelle.pptx")))
	for i, c := range colors {
		k := string(rune('1' + i))
		if !strings.Contains(parts["ppt/slides/slide"+k+".xml"], "contenu non éditable") {
			t.Fatal("notice absente")
		}
		im, e := png.Decode(strings.NewReader(parts["ppt/media/page"+k+".png"]))
		if e != nil {
			t.Fatal(e)
		}
		if color.RGBAModel.Convert(im.At(0, 0)).(color.RGBA) != c {
			t.Fatal("ordre ou couleur incorrecte")
		}
	}
}
func TestXLSXTypesEtFormuleLitterale(t *testing.T) {
	d, sha := mkSource(t)
	makeTables(t, d, sha, "=1+1")
	o := out(t)
	if e := Run(d, "source.pdf", "manifest.json", "xlsx", o); e != nil {
		t.Fatal(e)
	}
	m := partMap(t, read(t, filepath.Join(o, "tableaux-verifies.xlsx")))
	s := m["xl/worksheets/sheet2.xml"]
	for _, v := range []string{`t="inlineStr"`, `=1+1`, `<v>42</v>`, `<v>17</v>`} {
		if !strings.Contains(s, v) {
			t.Fatal(v)
		}
	}
	if strings.Contains(s, "<f>") {
		t.Fatal("formule inventée")
	}
	if !strings.Contains(m["xl/worksheets/sheet1.xml"], "vérifiés") {
		t.Fatal("notice")
	}
}
func TestCSVExact(t *testing.T) {
	d, sha := mkSource(t)
	makeTables(t, d, sha, "TABLEAU FIC")
	o := out(t)
	if e := Run(d, "source.pdf", "manifest.json", "csv", o); e != nil {
		t.Fatal(e)
	}
	b := read(t, filepath.Join(o, "page-001-table-001.csv"))
	if !bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}) {
		t.Fatal("BOM UTF-8")
	}
	rows, e := csv.NewReader(bytes.NewReader(b[3:])).ReadAll()
	if e != nil || len(rows) != 2 || rows[0][0] != "TABLEAU FIC" || rows[0][1] != "42" || rows[1][1] != "17" {
		t.Fatal(rows, e)
	}
}
func TestRefusCSVFormule(t *testing.T) {
	for _, s := range []string{"=1+1", " +1+1", "\t@SUM(1)", "-2", "@A1", "\uFEFF=1", "＝1+1"} {
		t.Run(s, func(t *testing.T) {
			d, sha := mkSource(t)
			makeTables(t, d, sha, s)
			o := out(t)
			if e := Run(d, "source.pdf", "manifest.json", "csv", o); e == nil {
				t.Fatal("CSV dangereux accepté")
			}
			if _, e := os.Stat(o); !os.IsNotExist(e) {
				t.Fatal("sortie créée malgré refus")
			}
		})
	}
}
func TestRefusTableNonVerifiee(t *testing.T) {
	d, sha := mkSource(t)
	m := makeTables(t, d, sha, "A")
	m.Verified = false
	jsonPut(t, d, "manifest.json", m)
	if e := Run(d, "source.pdf", "manifest.json", "xlsx", out(t)); e == nil {
		t.Fatal("non vérifié accepté")
	}
}
func TestRefusNombreInvente(t *testing.T) {
	d, sha := mkSource(t)
	m := makeTables(t, d, sha, "A")
	m.Tables[0].Rows[0][1].Value = "1+2"
	jsonPut(t, d, "manifest.json", m)
	if e := Run(d, "source.pdf", "manifest.json", "xlsx", out(t)); e == nil {
		t.Fatal("type nombre incorrect accepté")
	}
}
func TestRefusTableNonRectangulaire(t *testing.T) {
	d, sha := mkSource(t)
	m := makeTables(t, d, sha, "A")
	m.Tables[0].Rows[1] = m.Tables[0].Rows[1][:1]
	jsonPut(t, d, "manifest.json", m)
	if e := Run(d, "source.pdf", "manifest.json", "xlsx", out(t)); e == nil {
		t.Fatal("case manquante imputée")
	}
}
func TestRefusSourceModifiee(t *testing.T) {
	d, sha := mkSource(t)
	makeText(t, d, sha, []byte("abc"))
	put(t, d, "source.pdf", []byte("%PDF-1.4 modifiée"))
	if e := Run(d, "source.pdf", "manifest.json", "docx", out(t)); e == nil {
		t.Fatal("source différente acceptée")
	}
}
func TestRefusPageModifiee(t *testing.T) {
	d, sha := mkSource(t)
	makeText(t, d, sha, []byte("abc"))
	put(t, d, "page-001.txt", []byte("altéré"))
	if e := Run(d, "source.pdf", "manifest.json", "docx", out(t)); e == nil {
		t.Fatal("page différente acceptée")
	}
}
func TestRefusTraversal(t *testing.T) {
	d, sha := mkSource(t)
	m := makeText(t, d, sha, []byte("abc"))
	m.Pages[0].File = "../secret.txt"
	jsonPut(t, d, "manifest.json", m)
	if e := Run(d, "source.pdf", "manifest.json", "docx", out(t)); e == nil {
		t.Fatal("traversal accepté")
	}
}
func TestRefusSortieExistante(t *testing.T) {
	d, sha := mkSource(t)
	makeText(t, d, sha, []byte("abc"))
	o := t.TempDir()
	put(t, o, "occupant.txt", []byte("à conserver"))
	if e := Run(d, "source.pdf", "manifest.json", "docx", o); e == nil {
		t.Fatal("sortie préexistante acceptée")
	}
	if string(read(t, filepath.Join(o, "occupant.txt"))) != "à conserver" {
		t.Fatal("fichier écrasé")
	}
}
func TestRefusTexteInvalide(t *testing.T) {
	d, sha := mkSource(t)
	makeText(t, d, sha, []byte{0xff, 0x04})
	if e := Run(d, "source.pdf", "manifest.json", "docx", out(t)); e == nil {
		t.Fatal("texte invalide accepté")
	}
}

// Chaque retour à la ligne ou tabulation devient une balise : un petit texte qui n'en contient
// que des milliers donnerait un document énorme. Le compte vaut pour toutes les pages réunies.
func TestLimiteLignesEtTabulations(t *testing.T) {
	const limit = 200_000
	half := strings.Repeat("\n", limit/2)
	for _, c := range []struct {
		name  string
		pages []string
		ok    bool
	}{
		{"à la limite", []string{half + strings.Repeat("\t", limit/2)}, true},
		{"fins de ligne Windows à la limite", []string{strings.Repeat("\r\n", limit)}, true},
		{"lignes", []string{strings.Repeat("\n", limit+1)}, false},
		{"retours chariot", []string{strings.Repeat("\r", limit+1)}, false},
		{"tabulations", []string{strings.Repeat("\t", limit+1)}, false},
		{"réparties sur deux pages", []string{half, half + "\t"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, sha := mkSource(t)
			m := Manifest{Format: "ocr", SourceSHA256: sha}
			for i, text := range c.pages {
				name := "page-" + string(rune('1'+i)) + ".txt"
				put(t, d, name, []byte(text))
				m.Pages = append(m.Pages, Page{Number: i + 1, File: name, SHA256: digest([]byte(text))})
			}
			jsonPut(t, d, "manifest.json", m)
			o := out(t)
			e := Run(d, "source.pdf", "manifest.json", "docx", o)
			if c.ok {
				if e != nil {
					t.Fatal(e)
				}
				return
			}
			if e == nil || !strings.Contains(e.Error(), "trop de sauts de ligne") {
				t.Fatalf("refus attendu, reçu : %v", e)
			}
			if _, e := os.Stat(o); !os.IsNotExist(e) {
				t.Fatal("sortie créée malgré le refus")
			}
		})
	}
}

func TestRefusOrdrePages(t *testing.T) {
	d, sha := mkSource(t)
	m := makeText(t, d, sha, []byte("abc"))
	m.Pages[0].Number = 2
	jsonPut(t, d, "manifest.json", m)
	if e := Run(d, "source.pdf", "manifest.json", "docx", out(t)); e == nil {
		t.Fatal("ordre incorrect accepté")
	}
}
func TestRefusDimensions(t *testing.T) {
	d, sha := mkSource(t)
	b := pngPage(t, 64, 48, color.RGBA{0, 0, 255, 255})
	put(t, d, "p.png", b)
	jsonPut(t, d, "manifest.json", Manifest{"png", sha, []Page{{1, "p.png", 65, 48, digest(b)}}})
	if e := Run(d, "source.pdf", "manifest.json", "pptx", out(t)); e == nil {
		t.Fatal("dimensions revendiquées acceptées")
	}
}
func TestManifestSortieVerifie(t *testing.T) {
	d, sha := mkSource(t)
	makeText(t, d, sha, []byte("abc"))
	o := out(t)
	if e := Run(d, "source.pdf", "manifest.json", "docx", o); e != nil {
		t.Fatal(e)
	}
	var r Report
	if e := json.Unmarshal(read(t, filepath.Join(o, "manifest-sortie.json")), &r); e != nil {
		t.Fatal(e)
	}
	if r.SourceSHA256 != sha || len(r.Outputs) != 1 || len(r.Warnings) != 1 || digest(read(t, filepath.Join(o, r.Outputs[0].Filename))) != r.Outputs[0].SHA256 {
		t.Fatal("manifest incohérent")
	}
}
func TestOCRInverseReelFormat(t *testing.T) {
	d, sha := mkSource(t)
	m := makeText(t, d, sha, []byte("abc"))
	m.Format = "ocr-txt"
	jsonPut(t, d, "manifest.json", m)
	o := out(t)
	if e := Run(d, "source.pdf", "manifest.json", "docx", o); e != nil {
		t.Fatal(e)
	}
	parts := partMap(t, read(t, filepath.Join(o, "reconstruction-texte.docx")))
	if !strings.Contains(parts["word/document.xml"], "OCR automatique") {
		t.Fatal("OCR non signalé")
	}
	var r Report
	if e := json.Unmarshal(read(t, filepath.Join(o, "manifest-sortie.json")), &r); e != nil || r.InputManifestSHA256 != digest(read(t, filepath.Join(d, "manifest.json"))) || r.Engine != "alchidocs-office-reconstruction-v0.3.0" {
		t.Fatal(r, e)
	}
}
func TestRefusSortieDansEntree(t *testing.T) {
	d, sha := mkSource(t)
	makeText(t, d, sha, []byte("abc"))
	o := filepath.Join(d, "sortie")
	if e := Run(d, "source.pdf", "manifest.json", "docx", o); e == nil {
		t.Fatal("sortie dans entrée acceptée")
	}
	if _, e := os.Stat(o); !os.IsNotExist(e) {
		t.Fatal("sortie créée")
	}
}
func TestRefusFormatDeclareDifferent(t *testing.T) {
	d, sha := mkSource(t)
	b := pngPage(t, 64, 48, color.RGBA{0, 0, 255, 255})
	put(t, d, "p.png", b)
	jsonPut(t, d, "manifest.json", Manifest{"jpeg", sha, []Page{{1, "p.png", 64, 48, digest(b)}}})
	if e := Run(d, "source.pdf", "manifest.json", "pptx", out(t)); e == nil {
		t.Fatal("format mensonger accepté")
	}
}
