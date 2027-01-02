package tableau

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	mainNS   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relNS    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	relStart = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	mime     = "application/vnd.openxmlformats-officedocument.spreadsheetml."
)

var invalid = errors.New("contenu incompatible avec Excel")
var literalEscape = regexp.MustCompile("_x[0-9a-fA-F]{4}_")

func validText(s string) bool {
	if len(s) > 4*32767 || !utf8.ValidString(s) {
		return false
	}
	n := 0
	for _, r := range s {
		if r < 32 && r != '\t' && r != '\n' && r != '\r' || r == 0xfffe || r == 0xffff {
			return false
		}
		n++
		if r > 65535 {
			n++
		}
	}
	return n <= 32767
}

// Déplacer le point de deux rangs sans arrondir les derniers chiffres.
func percent(s string) string {
	sign := ""
	if s[0] == '-' {
		s = s[1:]
		sign = "-"
	}
	w, f, _ := strings.Cut(s, ".")
	w = "00" + w
	i := len(w) - 2
	return sign + strings.TrimLeft(w[:i-1], "0") + w[i-1:i] + "." + w[i:] + f
}

func ref(row, col int) string {
	s := ""
	for i := col + 1; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s + strconv.Itoa(row+1)
}

type style struct {
	format            string
	bold, right, wrap bool
}

type styles struct {
	ids  map[style]int
	list []style
}

func (s *styles) id(v style) int {
	if id, ok := s.ids[v]; ok {
		return id
	}
	id := len(s.list)
	s.ids[v] = id
	s.list = append(s.list, v)
	return id
}

func (s *styles) xml() string {
	var formats, xf strings.Builder
	nums := map[string]int{"": 0}
	for _, v := range s.list {
		id, ok := nums[v.format]
		if !ok {
			id = 163 + len(nums)
			nums[v.format] = id
			fmt.Fprintf(&formats, `<numFmt numFmtId="%d" formatCode="%s"/>`, id, v.format)
		}
		font, align, wrap := 0, "left", 0
		if v.bold {
			font = 1
		}
		if v.right {
			align = "right"
		}
		if v.wrap {
			wrap = 1
		}
		fmt.Fprintf(&xf, `<xf numFmtId="%d" fontId="%d" fillId="0" borderId="1" xfId="0" applyBorder="1" applyFont="1" applyNumberFormat="1" applyAlignment="1"><alignment horizontal="%s" wrapText="%d" vertical="top"/></xf>`, id, font, align, wrap)
	}
	return fmt.Sprintf(`<styleSheet xmlns="%s"><numFmts count="%d">%s</numFmts><fonts count="2"><font><sz val="10"/><name val="Arial"/></font><font><b/><sz val="10"/><name val="Arial"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="2"><border/><border><left style="thin"/><right style="thin"/><top style="thin"/><bottom style="thin"/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="%d">%s</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`, mainNS, len(nums)-1, formats.String(), len(s.list), xf.String())
}

func value(c Cell) (string, string, error) {
	switch c.Kind {
	case Text:
		return c.Text, "", nil
	case Number:
		if len(c.Number) > 17 || !decimal.MatchString(c.Number) || c.Decimals < 0 || c.Decimals > 15 {
			return "", "", invalid
		}
		w, f, _ := strings.Cut(strings.TrimPrefix(c.Number, "-"), ".")
		if len(w)+len(f) > 15 || len(f) > c.Decimals || len(w) > 1 && w[0] == '0' {
			return "", "", invalid
		}
		format := "0"
		if c.Grouped {
			format = "#,##0"
		}
		if c.Decimals > 0 {
			format += "." + strings.Repeat("0", c.Decimals)
		}
		if c.Percent {
			return percent(c.Number), format + "%", nil
		}
		return c.Number, format, nil
	case Date:
		y, m, d := c.Date.Date()
		if y > 9999 || y < 1900 || y == 1900 && m < 3 {
			return "", "", invalid
		}
		// Le calendrier Excel inclut un 29 février 1900 fictif.
		days := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix()/86400 + 25569
		return strconv.FormatInt(days, 10), "dd/mm/yyyy", nil
	}
	return "", "", invalid
}

func dimensions(t Table, cells, total *int) ([]int, error) {
	rows := len(t.Rows)
	if rows == 0 || rows > 1048576 || t.Header < 0 || t.Header > rows {
		return nil, invalid
	}
	cols := len(t.Rows[0])
	if cols < 1 || cols > 16384 || rows > (maxCells-*cells)/cols || len(t.Merges) > rows*cols {
		return nil, ErrTooBig
	}
	*cells += rows * cols
	widths := make([]int, cols)
	for _, row := range t.Rows {
		if len(row) != cols {
			return nil, invalid
		}
		for j, c := range row {
			*total += len(c.Text)
			if *total > 16<<20 {
				return nil, ErrTooBig
			}
			if !validText(c.Text) || c.Kind == Empty && (c.Text != "" || c.Number != "") {
				return nil, invalid
			}
			for line := range strings.SplitSeq(c.Text, "\n") {
				widths[j] = max(widths[j], utf8.RuneCountInString(line)+3)
			}
		}
	}
	if len(t.Merges) > 0 {
		seen := make([]bool, rows*cols)
		for _, m := range t.Merges {
			if m.Row < 0 || m.Col < 0 || m.Rows < 1 || m.Cols < 1 || m.Rows > rows-m.Row || m.Cols > cols-m.Col || m.Rows*m.Cols == 1 {
				return nil, invalid
			}
			for i := m.Row; i < m.Row+m.Rows; i++ {
				for j := m.Col; j < m.Col+m.Cols; j++ {
					if seen[i*cols+j] || (i != m.Row || j != m.Col) && t.Rows[i][j].Kind != Empty {
						return nil, invalid
					}
					seen[i*cols+j] = true
				}
			}
		}
	}
	return widths, nil
}

func sheet(t Table, s *styles, cells, total *int) (string, error) {
	widths, err := dimensions(t, cells, total)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<worksheet xmlns="%s"><sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`, mainNS)
	if t.Header > 0 {
		fmt.Fprintf(&b, `<sheetViews><sheetView workbookViewId="0"><pane ySplit="%d" topLeftCell="A%d" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`, t.Header, t.Header+1)
	}
	b.WriteString("<cols>")
	for j, w := range widths {
		fmt.Fprintf(&b, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, j+1, j+1, min(100, max(13, w)))
	}
	b.WriteString("</cols><sheetData>")
	for i, row := range t.Rows {
		fmt.Fprintf(&b, `<row r="%d">`, i+1)
		for j, c := range row {
			if c.Kind == Empty { // vide, mais quadrillée comme dans le PDF
				fmt.Fprintf(&b, `<c r="%s" s="%d"/>`, ref(i, j), s.id(style{}))
				continue
			}
			v, f, err := value(c)
			if err != nil {
				return "", err
			}
			id := s.id(style{f, i < t.Header, c.Right, strings.Contains(c.Text, "\n")})
			fmt.Fprintf(&b, `<c r="%s" s="%d" `, ref(i, j), id)
			if c.Kind == Text {
				b.WriteString(`t="inlineStr"><is><t xml:space="preserve">`)
				v = literalEscape.ReplaceAllStringFunc(v, func(x string) string { return "_x005F_" + x[1:] })
				if err := xml.EscapeText(&b, []byte(v)); err != nil {
					return "", err
				}
				b.WriteString("</t></is></c>")
			} else {
				b.WriteString(`t="n"><v>` + v + "</v></c>")
			}
		}
		b.WriteString("</row>")
	}
	b.WriteString("</sheetData>")
	if len(t.Merges) > 0 {
		fmt.Fprintf(&b, `<mergeCells count="%d">`, len(t.Merges))
		for _, m := range t.Merges {
			fmt.Fprintf(&b, `<mergeCell ref="%s:%s"/>`, ref(m.Row, m.Col), ref(m.Row+m.Rows-1, m.Col+m.Cols-1))
		}
		b.WriteString("</mergeCells>")
	}
	// À l'impression, toutes les colonnes tiennent sur la largeur d'une page.
	b.WriteString(`<pageSetup paperSize="9" fitToWidth="1" fitToHeight="0"/></worksheet>`)
	return b.String(), nil
}

func checkSheets(tables []Table) error {
	if len(tables) == 0 {
		return invalid
	}
	if len(tables) > 4096 {
		return ErrTooBig
	}
	return nil
}

// XLSX produit les feuilles dans l’ordre des tableaux, sans formule ni lien externe.
func XLSX(tables []Table) ([]byte, error) {
	if err := checkSheets(tables); err != nil {
		return nil, err
	}
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	write := func(name, body string) error {
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write([]byte(body))
		}
		return err
	}
	var types, book, links strings.Builder
	types.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`)
	override := func(path, kind string) {
		fmt.Fprintf(&types, `<Override PartName="/xl/%s" ContentType="%s%s+xml"/>`, path, mime, kind)
	}
	override("workbook.xml", "sheet.main")
	override("styles.xml", "styles")
	fmt.Fprintf(&book, `<workbook xmlns="%s" xmlns:r="%s"><bookViews><workbookView/></bookViews><sheets>`, mainNS, relNS)
	links.WriteString(relStart)
	link := func(id, kind, path string) string {
		return fmt.Sprintf(`<Relationship Id="rId%s" Type="%s/%s" Target="%s"/>`, id, relNS, kind, path)
	}
	links.WriteString(link("Styles", "styles", "styles.xml"))
	s := styles{ids: map[style]int{}}
	s.id(style{})
	cells, total := 0, 0
	for i, t := range tables {
		body, err := sheet(t, &s, &cells, &total)
		if err != nil {
			return nil, err
		}
		n := strconv.Itoa(i + 1)
		path := "worksheets/sheet" + n + ".xml"
		fmt.Fprintf(&book, `<sheet name="Tableau %s" sheetId="%s" r:id="rId%s"/>`, n, n, n)
		override(path, "worksheet")
		links.WriteString(link(n, "worksheet", path))
		if err := write("xl/"+path, body); err != nil {
			return nil, err
		}
	}
	for _, part := range [][2]string{
		{"[Content_Types].xml", types.String() + "</Types>"},
		{"_rels/.rels", relStart + link("1", "officeDocument", "xl/workbook.xml") + "</Relationships>"},
		{"xl/workbook.xml", book.String() + "</sheets></workbook>"},
		{"xl/_rels/workbook.xml.rels", links.String() + "</Relationships>"},
		{"xl/styles.xml", s.xml()},
	} {
		if err := write(part[0], part[1]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}
