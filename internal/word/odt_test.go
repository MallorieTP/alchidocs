package word

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"alchidocs/internal/tableau"
)

func checkODF(t testing.TB, b []byte, kind string) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	mime := "application/vnd.oasis.opendocument." + kind
	if len(z.File) == 0 || z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store || len(z.File[0].Extra) != 0 || !bytes.HasPrefix(b[38:], []byte(mime)) {
		t.Fatal("mimetype")
	}
	files := xmlParts(t, b)
	if files["mimetype"] != mime || files["content.xml"] == "" || files["styles.xml"] == "" {
		t.Fatal("partie manquante")
	}
	var manifest struct {
		Version string `xml:"version,attr"`
		Entries []struct {
			Path string `xml:"full-path,attr"`
			Type string `xml:"media-type,attr"`
		} `xml:"file-entry"`
	}
	if err = xml.Unmarshal([]byte(files["META-INF/manifest.xml"]), &manifest); err != nil || manifest.Version != "1.3" {
		t.Fatal("manifeste", err)
	}
	want := map[string]string{"/": mime}
	for name := range files {
		switch filepath.Ext(name) {
		case ".xml":
			if name != "META-INF/manifest.xml" {
				want[name] = "text/xml"
			}
		case ".jpg":
			want[name] = "image/jpeg"
		case ".png":
			want[name] = "image/png"
		default:
			if name != "mimetype" {
				t.Fatal(name)
			}
		}
	}
	for _, e := range manifest.Entries {
		if want[e.Path] != e.Type || e.Type == "" {
			t.Fatal(e)
		}
		delete(want, e.Path)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
	return files
}

// Les cadres sont rattachés à l'ancre de page. Comparer les lignes
// page par page, indépendamment de leur ordre de stockage dans le XML.
func pageTexts(t testing.TB, s string, odt bool) [][]string {
	t.Helper()
	var pages [][]string
	var page []string
	var buf strings.Builder
	inText := false
	endLine := func() {
		if buf.Len() != 0 {
			page = append(page, buf.String())
			buf.Reset()
		}
	}
	d := xml.NewDecoder(strings.NewReader(s))
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch v := token.(type) {
		case xml.StartElement:
			switch v.Name.Local {
			case "p":
				if odt {
					for _, a := range v.Attr {
						if a.Name.Local == "style-name" && strings.HasPrefix(a.Value, "Page") {
							if len(pages) > 0 {
								pages[len(pages)-1] = page
							}
							pages = append(pages, nil)
							page = nil
						}
					}
				}
			case "s":
				if odt {
					n, _ := strconv.Atoi(v.Attr[0].Value)
					buf.WriteString(strings.Repeat(" ", n))
				}
			case "t", "span":
				inText = true
			case "tab":
				if len(v.Attr) == 0 {
					buf.WriteByte('\t')
				}
			case "br", "line-break":
				endLine()
			}
		case xml.CharData:
			if inText {
				buf.Write(v)
			}
		case xml.EndElement:
			if v.Name.Local == "p" {
				endLine()
			}
			if v.Name.Local == "t" || v.Name.Local == "span" {
				inText = false
			}
			if !odt && v.Name.Local == "sectPr" {
				pages = append(pages, page)
				page = nil
			}
		}
	}
	if odt && len(pages) > 0 {
		pages[len(pages)-1] = page
	}
	for _, p := range pages {
		slices.Sort(p)
	}
	return pages
}

func compareODT(t testing.TB, b []byte, r Result, doc string) []byte {
	t.Helper()
	a, err := ConvertODT(t.Context(), b, Options{})
	if err != nil || a.Lines != r.Lines || a.Pages != r.Pages || !reflect.DeepEqual(a.Issues, r.Issues) {
		t.Fatalf("ODT %v, %d pages, %d lignes, alertes %v", err, a.Pages, a.Lines, a.Issues)
	}
	f := checkODF(t, a.ODT, "text")
	checkODTObjects(t, f)
	content := f["content.xml"]
	if !reflect.DeepEqual(pageTexts(t, doc, false), pageTexts(t, content, true)) {
		t.Fatal("texte différent par page")
	}
	if strings.Count(content, `fo:break-before="page"`) != r.Pages-1 || strings.Count(f["styles.xml"], "<style:master-page ") != r.Pages {
		t.Fatal("sauts de page")
	}
	// Dans un span tourné, plusieurs parties cliquables forment un seul lien.
	links := 0
	for span := range strings.SplitSeq(content, "</text:span>") {
		if strings.Contains(span, "<text:a ") {
			links++
		}
	}
	if strings.Count(content, "<draw:image ") != strings.Count(doc, "<pic:pic>") || links != strings.Count(doc, "<w:hyperlink ") || strings.Count(content, "<table:table ") != strings.Count(doc, "<w:tbl>") {
		t.Fatal("image, lien ou tableau perdu")
	}
	return a.ODT
}

func TestODT(t *testing.T) {
	b := pdf(at(15, 240, "Bibliotheque  <&>")+at(15, 228, "Entretien")+" 20 20 m 40 60 60 50 v 40 20 20 20 y h B 10 150 m 120 150 l S 10 190 20 20 re f", lattice+at(15, 70, "Stock")+at(115, 30, "12"), "BT /F 10 Tf 0 1 -1 0 50 50 Tm (Atelier) Tj ET")
	a, err := ConvertODT(t.Context(), b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := ConvertODT(t.Context(), b, Options{})
	if err != nil || !bytes.Equal(again.ODT, a.ODT) {
		t.Fatal("ODT instable", err)
	}
	files := checkODF(t, a.ODT, "text")
	checkODTObjects(t, files)
	has(t, files["styles.xml"], `fo:page-width="300.00pt"`, `fo:page-height="300.00pt"`)
	has(t, files["content.xml"], "draw:path ", "draw:line ", "draw:rect ", "draw:transform=", "style:row-height=", "fo:line-height=", "style:text-scale=", "fo:letter-spacing=", `<text:s text:c="2"/>`, "&lt;&amp;&gt;")
}

// Contrôler les objets du fichier livré, y compris les quatre coins après rotation.
func checkODTObjects(t testing.TB, files map[string]string) {
	t.Helper()
	var layouts struct {
		Pages []struct {
			Width  string `xml:"page-width,attr"`
			Height string `xml:"page-height,attr"`
		} `xml:"automatic-styles>page-layout>page-layout-properties"`
	}
	if err := xml.Unmarshal([]byte(files["styles.xml"]), &layouts); err != nil {
		t.Fatal(err)
	}
	points := func(s string) float64 {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "pt"), 64)
		if err != nil || !strings.HasSuffix(s, "pt") {
			t.Fatalf("mesure invalide %q", s)
		}
		return n
	}
	var width, height float64
	var anchor, style string
	frames, filled := map[string]bool{}, map[string]bool{}
	d := xml.NewDecoder(strings.NewReader(files["content.xml"]))
	for {
		token, err := d.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		v, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		a := map[string]string{}
		for _, att := range v.Attr {
			a[att.Name.Local] = att.Value
		}
		switch v.Name.Local {
		case "style":
			style = a["name"]
			frames[style] = a["parent-style-name"] == "Cadre"
		case "graphic-properties":
			if a["horizontal-rel"] != "page" || a["vertical-rel"] != "page" || a["wrap"] != "run-through" {
				t.Fatal("positionnement du dessin", style)
			}
			frames[style] = frames[style] && a["background-transparency"] == "100%"
			filled[style] = a["fill"] == "solid"
		case "p":
			anchor = a["style-name"]
			if strings.HasPrefix(anchor, "Page") {
				n, err := strconv.Atoi(strings.TrimPrefix(anchor, "Page"))
				if err != nil || n < 1 || n > len(layouts.Pages) {
					t.Fatal("ancre inconnue", anchor)
				}
				page := layouts.Pages[n-1]
				width, height = points(page.Width), points(page.Height)
			}
		case "frame", "path", "line", "rect":
			if !strings.HasPrefix(anchor, "Page") || a["anchor-type"] != "paragraph" {
				t.Fatal("objet sans ancre de page", v.Name.Local)
			}
			inside := func(x, y float64) {
				// Le format de page est arrondi au vingtième de point.
				if !(x >= -.026 && y >= -.026 && x <= width+.026 && y <= height+.026) {
					t.Fatalf("%s %s hors page à %.3f, %.3f (%g × %g)", anchor, v.Name.Local, x, y, width, height)
				}
			}
			if v.Name.Local == "line" {
				inside(points(a["x1"]), points(a["y1"]))
				inside(points(a["x2"]), points(a["y2"]))
				continue
			}
			if v.Name.Local == "path" && filled[a["style-name"]] {
				for _, path := range strings.Split(a["d"], "M")[1:] {
					if !strings.HasSuffix(path, "Z") {
						t.Fatal("surface ouverte", path)
					}
				}
			}
			var x, y, angle float64
			if tr := a["transform"]; tr != "" {
				if _, err := fmt.Sscanf(strings.ReplaceAll(tr, "pt", ""), "rotate (%f) translate (%f %f)", &angle, &x, &y); err != nil {
					t.Fatal(err)
				}
			} else {
				x, y = points(a["x"]), points(a["y"])
			}
			h := a["height"]
			if v.Name.Local == "frame" {
				var frame struct {
					Text *struct {
						Min string `xml:"min-height,attr"`
					} `xml:"text-box"`
				}
				if err := d.DecodeElement(&frame, &v); err != nil {
					t.Fatal(err)
				}
				if frame.Text != nil && angle == 0 {
					if !frames[a["style-name"]] {
						t.Fatal("cadre de texte sans parent transparent")
					}
					h = frame.Text.Min
				}
			}
			sin, cos := math.Sincos(-angle)
			for _, u := range []float64{0, points(a["width"])} {
				for _, v := range []float64{0, points(h)} {
					inside(x+u*cos-v*sin, y+u*sin+v*cos)
				}
			}
		}
	}
}

func TestODTCadres(t *testing.T) {
	// Deux lignes proches imposent des cadres, même pour le lien en bas de page.
	body := at(20, 250, "Atelier") + at(120, 246, "Stock") +
		"110 60 m 110 80 l S BT /F 10 Tf 98.08 70 Td (10) Tj 12.72 0 Td (20) Tj ET " +
		"20 40 m 60 40 l 50 50 l 65 40 l 50 30 l 60 40 l f " + at(20, 12, "Plan en ligne")
	b := buildPages(simple, nil, "", "", "", "/Annots [<< /Subtype /Link /Rect [20 10 90 21] /A << /S /URI /URI (https://example.org/plan) >> >>]", body)
	r, err := ConvertODT(t.Context(), b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	f := checkODF(t, r.ODT, "text")
	checkODTObjects(t, f)
	has(t, f["styles.xml"], `style:name="Cadre" style:family="graphic"`)
	has(t, f["content.xml"], "<draw:path ", "<draw:frame ", "<text:a ", ">Plan<", ">10<", "<text:tab/>", ">20<", `style:position="12.70pt"`)
}

func TestODTLienTourne(t *testing.T) {
	b := buildPages(simple, nil, "", "", "", "/Annots [<< /Subtype /Link /Rect [35 45 60 130] /A << /S /URI /URI (https://example.org/plan) >> >>]", "BT /F 10 Tf 0 1 -1 0 50 50 Tm (Plan en ligne) Tj ET")
	r, err := ConvertODT(t.Context(), b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	f := checkODF(t, r.ODT, "text")
	checkODTObjects(t, f)
	has(t, f["content.xml"], "draw:transform=", `xlink:href="https://example.org/plan">Plan en ligne</text:a></text:span>`)
}

func TestODTLienTourneEspaces(t *testing.T) {
	b := buildPages(simple, nil, "", "", "", "/Annots [<< /Subtype /Link /Rect [35 45 60 130] /A << /S /URI /URI (https://example.org/plan) >> >>]", "BT /F 10 Tf 0 1 -1 0 50 50 Tm (Plan  A   B) Tj ET")
	r, doc := convert(t, b)
	content := checkODF(t, compareODT(t, b, r, doc), "text")["content.xml"]
	const link = `xlink:href="https://example.org/plan">`
	has(t, content, "draw:transform=", link+"Plan</text:a>", link+"A</text:a>", link+"B</text:a>", `<text:s text:c="2"/>`, `<text:s text:c="3"/>`)
	if !reflect.DeepEqual(pageTexts(t, content, true), [][]string{{"Plan  A   B"}}) {
		t.Fatal("espaces perdus")
	}
}

func TestODTContourOuvert(t *testing.T) {
	r, err := ConvertODT(t.Context(), pdf("20 20 m 70 30 l 30 40 l B"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	f := checkODF(t, r.ODT, "text")
	checkODTObjects(t, f)
	has(t, f["content.xml"], `L 10000 0Z"/>`, `L 10000 0"/>`)
}

func TestODTApresTableau(t *testing.T) {
	b := pdf("q 1 0 0 1 0 100 cm "+lattice+at(15, 70, "Date")+at(115, 30, "12")+" Q "+at(20, 60, "Entretien"), at(20, 200, "Bibliotheque"))
	r, err := ConvertODT(t.Context(), b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	f := checkODF(t, r.ODT, "text")
	checkODTObjects(t, f)
	s := f["content.xml"]
	has(t, s, "<table:table ", ">Entretien<", ">Bibliotheque<")
	if strings.Count(s, "<draw:frame ") != 1 || strings.Index(s, ">Entretien<") > strings.Index(s, "</draw:frame>") {
		t.Fatal("le texte suivant dépend de la hauteur du tableau")
	}
}

func FuzzODT(f *testing.F) {
	f.Add([]byte("BT /0 10 Tf 0 1 01 0 0 0 cm(0)Tj ET"))
	f.Add([]byte("20 20 m 70 30 l 30 40 l B " + at(20, 10, "Stock")))
	f.Add([]byte("BT /F 10 Tf 0 1 -1 0 50 50 Tm (Atelier) Tj ET"))
	f.Add([]byte(lattice + at(15, 70, "Stock") + at(115, 30, "12")))
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 4096 {
			return
		}
		r, err := ConvertODT(t.Context(), pdf(string(body)), Options{})
		if err == nil {
			checkODTObjects(t, checkODF(t, r.ODT, "text"))
		} else if r.ODT != nil {
			t.Fatal("document partiel")
		}
	})
}

func TestODFGrille(t *testing.T) {
	b := pdf(lattice + at(15, 70, "Date") + at(115, 70, "Taux") + at(15, 30, "01/03/1900") + at(175, 30, "12 %"))
	a, err := tableau.Extract(t.Context(), b, tableau.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ods, err := tableau.ODS(a.Tables)
	if err != nil {
		t.Fatal(err)
	}
	f := checkODF(t, ods, "spreadsheet")
	has(t, f["content.xml"], `office:date-value="1900-03-01"`, `office:value-type="percentage" office:value="0.12"`)
}

func TestEssaiODF(t *testing.T) {
	dir := os.Getenv("ALCHIDOCS_ESSAI_ODF")
	if dir == "" {
		t.Skip("banc local non demandé")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join("..", "..", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join("..", "..", ".banc", "sortie")
	if err = os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if !entry.Type().IsRegular() || !strings.EqualFold(ext, ".pdf") {
			continue
		}
		count++
		t.Run(fmt.Sprintf("PDF-%d", count), func(t *testing.T) {
			info, err := entry.Info()
			if err != nil || info.Size() > MaxBytes {
				t.Fatal("PDF trop volumineux ou inaccessible")
			}
			pdf, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			base := filepath.Join(out, strings.TrimSuffix(entry.Name(), ext))
			r, err := Convert(t.Context(), pdf, Options{})
			if err != nil {
				t.Error(err)
			} else if r.Lines != 0 {
				data := compareODT(t, pdf, r, parts(t, r.DOCX)["word/document.xml"])
				if err = os.WriteFile(base+".odt", data, 0644); err != nil {
					t.Fatal(err)
				}
			}
			a, err := tableau.Extract(t.Context(), pdf, tableau.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d pages, %d lignes, %d tableaux, alertes texte %d / tableaux %d", r.Pages, r.Lines, len(a.Tables), len(r.Issues), len(a.Issues))
			if len(a.Tables) == 0 {
				return
			}
			data, err := tableau.ODS(a.Tables)
			if err != nil {
				t.Fatal(err)
			}
			checkODF(t, data, "spreadsheet")
			if err = os.WriteFile(base+".ods", data, 0644); err != nil {
				t.Fatal(err)
			}
		})
	}
	if count == 0 {
		t.Fatal("aucun PDF")
	}
}
