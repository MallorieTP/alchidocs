package word

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestEssaiPPTX(t *testing.T) {
	dir := os.Getenv("ALCHIDOCS_ESSAI_PPTX")
	if dir == "" {
		t.Skip("essai local")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join("..", "..", dir)
	}
	out := filepath.Join("..", "..", ".banc", "sortie")
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, folder := range []string{dir, filepath.Join(dir, "pdf2")} {
		files, err := os.ReadDir(folder)
		if folder != dir && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			ext := filepath.Ext(file.Name())
			if !file.Type().IsRegular() || !strings.EqualFold(ext, ".pdf") {
				continue
			}
			count++
			t.Run(fmt.Sprintf("PDF-%d", count), func(t *testing.T) {
				info, err := file.Info()
				if err != nil || info.Size() > MaxBytes {
					t.Fatal("taille du PDF")
				}
				b, err := os.ReadFile(filepath.Join(folder, file.Name()))
				if err != nil {
					t.Fatal(err)
				}
				r, files := slides(t, b)
				name := strings.TrimSuffix(file.Name(), ext) + ".pptx"
				if err = os.WriteFile(filepath.Join(out, name), r.PPTX, 0644); err != nil {
					t.Fatal(err)
				}
				tables := 0
				for i := 1; i <= r.Pages; i++ {
					tables += strings.Count(files[fmt.Sprintf("ppt/slides/slide%d.xml", i)], "<a:tbl>")
				}
				t.Logf("%d pages, %d lignes, %d tableaux, %d alertes", r.Pages, r.Lines, tables, len(r.Issues))
			})
		}
	}
	if count == 0 {
		t.Fatal("aucun PDF")
	}
}

func slides(t testing.TB, b []byte) (Result, map[string]string) {
	t.Helper()
	r, err := ConvertPPTX(t.Context(), b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r, checkSlides(t, r)
}

func checkSlides(t testing.TB, r Result) map[string]string {
	t.Helper()
	files := xmlParts(t, r.PPTX)
	if r.Pages < 1 || r.ODT != nil || r.DOCX != nil {
		t.Fatal("résultat")
	}
	for _, name := range []string{"_rels/.rels", "ppt/presentation.xml", "ppt/" + masterPath, "ppt/" + layoutPath, "ppt/" + themePath} {
		if files[name] == "" {
			t.Fatal(name)
		}
	}
	if strings.Count(files["ppt/presentation.xml"], "<p:sldId ") != r.Pages {
		t.Fatal("nombre de diapositives")
	}
	for i := 1; i <= r.Pages; i++ {
		name := fmt.Sprintf("ppt/slides/slide%d.xml", i)
		if files[name] == "" || !strings.Contains(files["[Content_Types].xml"], "/"+name+`"`) {
			t.Fatal(name)
		}
	}
	for name, data := range files {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		var links struct {
			List []struct {
				ID     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
				Mode   string `xml:"TargetMode,attr"`
			} `xml:"Relationship"`
		}
		if err := xml.Unmarshal([]byte(data), &links); err != nil {
			t.Fatal(err)
		}
		base := path.Dir(path.Dir(name))
		refs := map[string]bool{}
		for _, v := range links.List {
			if v.ID == "" || refs[v.ID] || v.Target == "" {
				t.Fatal("relation", name)
			}
			refs[v.ID] = true
			if v.Mode != "External" && files[path.Join(base, v.Target)] == "" {
				t.Fatal("cible", v.Target)
			}
		}
		if name == "_rels/.rels" {
			continue
		}
		src := path.Join(base, strings.TrimSuffix(path.Base(name), ".rels"))
		if files[src] == "" {
			t.Fatal(src)
		}
		dec := xml.NewDecoder(strings.NewReader(files[src]))
		ids := map[string]bool{}
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			e, ok := tok.(xml.StartElement)
			if !ok {
				continue
			}
			for _, a := range e.Attr {
				if a.Name.Space == rel && !refs[a.Value] {
					t.Fatal("référence inconnue", src, a.Value)
				}
				if e.Name.Local == "cNvPr" && a.Name.Local == "id" {
					if a.Value == "" || ids[a.Value] {
						t.Fatal("identifiant", src, a.Value)
					}
					ids[a.Value] = true
				}
			}
		}
	}
	return files
}

const firstSlide = "ppt/slides/slide1.xml"

func TestPPTXTexte(t *testing.T) {
	b := buildPages(strings.Replace(simple, "Helvetica", "Times-BoldItalic", 1), nil, "", "", "", "/Annots [<< /Subtype /Link /Rect [20 248 45 260] /A << /S /URI /URI (https://example.org/a?x=1&y=2) >> >>]", "1 0 0 rg "+at(20, 250, "Stock")+at(20, 238, "Stock")+at(30, 180, "12")+at(120, 180, "34")+"BT /F 10 Tf 20 100 Td (m) Tj /F 6 Tf 4 Ts (2) Tj ET", at(20, 100, "Entretien"))
	r, f := slides(t, b)
	if r.Pages != 2 || r.Lines != 5 {
		t.Fatal(r.Pages, r.Lines)
	}
	has(t, f[firstSlide], `wrap="none"`, `<a:noAutofit/>`, `<a:spcPts val="1200"/>`, `<a:br/>`, `sz="1000" b="true" i="true"`, `val="FF0000"`, `typeface="Times New Roman"`, `baseline="38685"`, `<a:hlinkClick`, `>12<`, `>34<`)
	has(t, f["ppt/slides/_rels/slide1.xml.rels"], "x=1&amp;y=2")
	has(t, f["ppt/slides/slide2.xml"], ">Entretien<")
	again, _ := slides(t, b)
	if !bytes.Equal(r.PPTX, again.PPTX) {
		t.Fatal("sortie variable")
	}
}

func TestPPTXErreurs(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		ctx context.Context
		b   []byte
		o   Options
		err error
	}{
		{ctx, pdf(""), Options{}, context.Canceled},
		{t.Context(), nil, Options{}, ErrUnreadable},
		{t.Context(), pdf(""), Options{Pages: []int{2}}, ErrPages},
	} {
		r, err := ConvertPPTX(tc.ctx, tc.b, tc.o)
		if !errors.Is(err, tc.err) || r.PPTX != nil || r.Pages != 0 {
			t.Fatal(err)
		}
	}
}

func FuzzPPTX(f *testing.F) {
	f.Add([]byte(lattice + at(20, 70, "Stock") + at(120, 30, "12")))
	f.Add([]byte("BT /F 10 Tf 0 1 -1 0 50 50 Tm (Entretien) Tj ET"))
	f.Add([]byte("10 10 m 20 40 30 20 40 50 c S " + at(20, 80, "Temperature")))
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 4096 {
			return
		}
		r, err := ConvertPPTX(t.Context(), pdf(string(body)), Options{})
		if err == nil {
			checkSlides(t, r)
		} else if r.PPTX != nil {
			t.Fatal("sortie partielle")
		}
	})
}
