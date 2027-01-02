package word

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/lecture"
)

func xmlParts(t testing.TB, b []byte) map[string]string {
	t.Helper()
	r, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	out := map[string]string{}
	for _, f := range r.File {
		src, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(src)
		src.Close()
		if e != nil {
			t.Fatal(e)
		}
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			if e = xml.Unmarshal(data, new(any)); e != nil {
				t.Fatal(f.Name, e)
			}
		}
		if _, ok := out[f.Name]; ok {
			t.Fatal("pièce dupliquée", f.Name)
		}
		out[f.Name] = string(data)
	}
	return out
}

func parts(t testing.TB, b []byte) map[string]string {
	t.Helper()
	out := xmlParts(t, b)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml", "word/_rels/document.xml.rels"} {
		if out[name] == "" {
			t.Fatal(name)
		}
	}
	checkPackage(t, out)
	return out
}

type val struct {
	N int `xml:"val,attr"`
}
type size struct {
	W int `xml:"w,attr"`
}
type para struct {
	Space struct {
		Before int    `xml:"before,attr"`
		Line   int    `xml:"line,attr"`
		Rule   string `xml:"lineRule,attr"`
	} `xml:"pPr>spacing"`
	Ind struct {
		Left  int `xml:"left,attr"`
		Right int `xml:"right,attr"`
	} `xml:"pPr>ind"`
	Frame *struct {
		X int `xml:"x,attr"`
		Y int `xml:"y,attr"`
		W int `xml:"w,attr"`
	} `xml:"pPr>framePr"`
	Tabs []struct {
		Pos int `xml:"pos,attr"`
	} `xml:"pPr>tabs>tab"`
	Sect *size `xml:"pPr>sectPr>pgSz"`
	Runs []struct {
		Text    string    `xml:"t"`
		Tab     *struct{} `xml:"tab"`
		Break   *struct{} `xml:"br"`
		Bold    *struct{} `xml:"rPr>b"`
		Italic  *struct{} `xml:"rPr>i"`
		Spacing val       `xml:"rPr>spacing"`
		Scale   val       `xml:"rPr>w"`
		Size    val       `xml:"rPr>sz"`
	} `xml:"r"`
}
type borderXML struct {
	Size int `xml:"sz,attr"`
}
type tableXML struct {
	Ind  size `xml:"tblPr>tblInd"`
	Rows []struct {
		Height val `xml:"trPr>trHeight"`
		Cells  []struct {
			Width  size      `xml:"tcPr>tcW"`
			Top    borderXML `xml:"tcPr>tcBorders>top"`
			Bottom borderXML `xml:"tcPr>tcBorders>bottom"`
			Paras  []para    `xml:"p"`
		} `xml:"tc"`
	} `xml:"tr"`
}

type sample struct {
	x, y, end float64
	text      string
}
type simulation struct {
	t                testing.TB
	lines            []sample
	pageWidth, limit int
}

// Rejouer les retraits, les tabulations, les interlignes et les largeurs du XML.
func (s *simulation) paragraph(p para, x, y, right int) int {
	if p.Space.Rule != "exact" || p.Space.Line <= 0 {
		s.t.Fatal("interligne")
	}
	initial := y
	if f := p.Frame; f != nil {
		x, y, right = f.X, f.Y, f.X+f.W
	}
	right -= p.Ind.Right
	y += p.Space.Before
	left := x + p.Ind.Left
	pos := float64(left) / 20
	tab := 0
	text := ""
	flush := func() {
		if text != "" {
			if pos > float64(right)/20+.1 {
				s.t.Errorf("dépassement horizontal de %.2f pt", pos-float64(right)/20)
			}
			s.lines = append(s.lines, sample{float64(left) / 20, (float64(y) + .8*float64(p.Space.Line)) / 20, pos, text})
		}
		text = ""
	}
	meter := page{writer: &writer{ctx: context.Background()}}
	for _, r := range p.Runs {
		if r.Tab != nil {
			flush()
			left = x + p.Tabs[tab].Pos
			tab++
			pos = float64(left) / 20
			continue
		}
		if r.Break != nil {
			flush()
			y += p.Space.Line
			pos = float64(left) / 20
			continue
		}
		if r.Text == "" {
			continue
		}
		w := meter.width(style{r.Size.N, 0, r.Bold != nil, r.Italic != nil}, r.Text)
		pos += w*float64(r.Scale.N)/100 + float64((len([]rune(r.Text))-1)*r.Spacing.N)/20
		text += r.Text
	}
	flush()
	if p.Frame != nil {
		return initial
	}
	return y + p.Space.Line
}

func (s *simulation) replay(d *xml.Decoder) {
	y := 0
	for {
		tok, e := d.Token()
		if e != nil {
			s.t.Fatal(e)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "p":
			var p para
			if e = d.DecodeElement(&p, &start); e != nil {
				s.t.Fatal(e)
			}
			y = s.paragraph(p, 0, y, s.pageWidth)
			if p.Sect != nil {
				if p.Sect.W != s.pageWidth {
					s.t.Fatal("largeur de section")
				}
				s.limit = y
				return
			}
		case "tbl":
			var table tableXML
			if e = d.DecodeElement(&table, &start); e != nil {
				s.t.Fatal(e)
			}
			for i, row := range table.Rows {
				topBorder, bottomBorder := 0, 0
				for _, c := range row.Cells {
					topBorder = max(topBorder, c.Top.Size)
					bottomBorder = max(bottomBorder, c.Bottom.Size)
				}
				offset := int(math.Round(1.25 * float64(topBorder)))
				x := table.Ind.W
				for _, c := range row.Cells {
					top := y + offset
					for _, p := range c.Paras {
						top = s.paragraph(p, x, top, x+c.Width.W)
					}
					x += c.Width.W
				}
				y += row.Height.N
				if i == 0 {
					y += offset
				}
				if i == len(table.Rows)-1 {
					y += int(math.Round(1.25 * float64(bottomBorder)))
				}
			}
		case "sectPr":
			s.limit = y
			return
		}
	}
}

func verify(t testing.TB, b []byte, r Result, expected ...string) int {
	t.Helper()
	doc := parts(t, r.DOCX)["word/document.xml"]
	if strings.Count(doc, "<w:sectPr>") != r.Pages {
		t.Fatal("sections")
	}
	dec := xml.NewDecoder(strings.NewReader(doc))
	count := 0
	err := lecture.Read(t.Context(), b, lecture.Options{}, true, func(n int, a *lecture.Drawing, last bool) {
		s := simulation{t: t, pageWidth: tw(a.Width)}
		s.replay(dec)
		if s.limit > tw(a.Height) {
			t.Errorf("page %d trop haute", n)
		}
		count += len(s.lines)
		chars, _, _ := a.Project(false)
		// Comparer chaque signe visible avec le fragment le plus proche à sa gauche.
		by := make([][]glyph, len(s.lines))
		for _, c := range chars {
			best := -1
			for i, l := range s.lines {
				if math.Abs(l.y-c.Y) <= 2 && l.x <= c.X+.25 && (best < 0 || l.x > s.lines[best].x) {
					best = i
				}
			}
			if best < 0 {
				t.Errorf("page %d signe absent à %.1f %.1f", n, c.X, c.Y)
				return
			}
			by[best] = append(by[best], c)
		}
		for i, g := range by {
			l := s.lines[i]
			if len(g) == 0 {
				t.Errorf("page %d fragment ajouté à %.1f %.1f", n, l.x, l.y)
				return
			}
			rows(g)
			var text strings.Builder
			for j, c := range g {
				if j > 0 {
					prev := g[j-1]
					gap := c.X - prev.End
					if prev.Run == c.Run || math.Abs(gap-prev.Spacing) < 1e-6 {
						gap -= prev.Spacing
					}
					if c.Spaced || prev.SpaceAfter || gap > .19*min(c.Em, prev.Em) {
						text.WriteString(strings.Repeat(" ", max(1, c.Spaces)))
					}
				}
				if c.Text == "" {
					text.WriteRune('□')
				} else {
					text.WriteString(c.Text)
				}
			}
			want := text.String()
			if len(expected) > 0 {
				want, expected = expected[0], expected[1:]
			}
			if math.Abs(g[0].X-l.x) > 2 || want != l.text {
				t.Errorf("page %d texte ou départ différent à %.1f %.1f", n, l.x, l.y)
				return
			}
			if end := g[len(g)-1].End; math.Abs(end-l.end) > max(2, .07*(end-l.x)) {
				t.Errorf("page %d largeur à %.1f %.1f, fin %.1f attendue %.1f", n, l.x, l.y, l.end, end)
				return
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(expected) != 0 {
		t.Error("texte attendu absent", expected)
	}
	return count
}

func TestEssaiWord(t *testing.T) {
	dir := os.Getenv("ALCHIDOCS_ESSAI_WORD")
	if dir == "" {
		t.Skip("essai local")
	}
	out := filepath.Join("..", "..", ".banc", "sortie")
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		ext := filepath.Ext(file.Name())
		if !strings.EqualFold(ext, ".pdf") || !file.Type().IsRegular() {
			continue
		}
		t.Run(file.Name(), func(t *testing.T) {
			info, e := file.Info()
			if e != nil || info.Size() > MaxBytes {
				t.Fatal("taille du PDF")
			}
			b, e := os.ReadFile(filepath.Join(dir, file.Name()))
			if e != nil {
				t.Fatal(e)
			}
			r, e := Convert(t.Context(), b, Options{})
			if e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(out, strings.TrimSuffix(file.Name(), ext)+".docx")
			if e = os.WriteFile(path, r.DOCX, 0644); e != nil {
				t.Fatal(e)
			}
			n := verify(t, b, r)
			fmt.Printf("%s · %d pages, %d lignes, %d fragments, %d alertes %v\n", file.Name(), r.Pages, r.Lines, n, len(r.Issues), r.Issues[:min(3, len(r.Issues))])
		})
	}
}
