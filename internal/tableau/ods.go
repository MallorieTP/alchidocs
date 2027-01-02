package tableau

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"alchidocs/internal/odf"
)

// ODS partage avec XLSX les bornes, le contrôle des fusions et la valeur exacte.
func ODS(tables []Table) ([]byte, error) {
	if err := checkSheets(tables); err != nil {
		return nil, err
	}
	p, err := odf.New("spreadsheet")
	if err != nil {
		return nil, err
	}
	widths := make([][]int, len(tables))
	cells, total := 0, 0
	var used [101]bool
	for i, t := range tables {
		widths[i], err = dimensions(t, &cells, &total)
		if err != nil {
			return nil, err
		}
		for j, w := range widths[i] {
			w = min(100, max(13, w))
			widths[i][j] = w
			used[w] = true
		}
	}
	// Écrire les rangées au fil de l'eau, même avec un demi-million de cases.
	dst, err := p.Create("content.xml", "text/xml")
	if err != nil {
		return nil, err
	}
	w := bufio.NewWriter(dst)
	w.WriteString(`<office:document-content` + odf.NS + `><office:automatic-styles>`)
	for i, ok := range used {
		if ok {
			fmt.Fprintf(w, `<style:style style:name="W%d" style:family="table-column"><style:table-column-properties style:column-width="%dpt"/></style:style>`, i, i*6)
		}
	}
	w.WriteString(`</office:automatic-styles><office:body><office:spreadsheet>`)
	styles := styles{ids: map[style]int{}}
	var settings strings.Builder
	settings.WriteString(`<office:document-settings` + odf.NS + `><office:settings><config:config-item-set config:name="ooo:view-settings" xmlns:ooo="http://openoffice.org/2004/office"><config:config-item-map-indexed config:name="Views"><config:config-item-map-entry><config:config-item config:name="ViewId" config:type="string">view1</config:config-item><config:config-item-map-named config:name="Tables">`)
	for i, t := range tables {
		name := fmt.Sprintf("Tableau %d", i+1)
		fmt.Fprintf(w, `<table:table table:name="%s">`, name)
		for _, width := range widths[i] {
			fmt.Fprintf(w, `<table:table-column table:style-name="W%d"/>`, width)
		}
		if t.Header > 0 {
			// Calc mémorise le gel des volets dans les réglages de la vue.
			fmt.Fprintf(&settings, `<config:config-item-map-entry config:name="%s"><config:config-item config:name="VerticalSplitMode" config:type="short">2</config:config-item><config:config-item config:name="VerticalSplitPosition" config:type="int">%d</config:config-item><config:config-item config:name="PositionBottom" config:type="int">%d</config:config-item><config:config-item config:name="ActiveSplitRange" config:type="short">2</config:config-item></config:config-item-map-entry>`, name, t.Header, t.Header)
		}
		if err := odsRows(w, t, &styles); err != nil {
			return nil, err
		}
		w.WriteString("</table:table>")
	}
	w.WriteString("</office:spreadsheet></office:body></office:document-content>")
	if err = w.Flush(); err != nil {
		return nil, err
	}
	settings.WriteString(`</config:config-item-map-named></config:config-item-map-entry></config:config-item-map-indexed></config:config-item-set></office:settings></office:document-settings>`)
	if err = p.Add("settings.xml", "text/xml", []byte(settings.String())); err != nil {
		return nil, err
	}
	if err = p.Add("styles.xml", "text/xml", []byte(styles.ods())); err != nil {
		return nil, err
	}
	return p.Finish()
}

func odsRows(w io.Writer, t Table, s *styles) error {
	cols := len(t.Rows[0])
	spans := make(map[int]Merge)
	covered := make([]bool, len(t.Rows)*cols)
	for _, m := range t.Merges {
		id := m.Row*cols + m.Col
		spans[id] = m
		for y := range m.Rows {
			for x := range m.Cols {
				covered[id+y*cols+x] = x+y != 0
			}
		}
	}
	for i, row := range t.Rows {
		io.WriteString(w, "<table:table-row>")
		for j, c := range row {
			id := i*cols + j
			if covered[id] {
				io.WriteString(w, "<table:covered-table-cell/>")
				continue
			}
			var v, f string
			if c.Kind != Empty {
				var err error
				v, f, err = value(c)
				if err != nil {
					return err
				}
			}
			idx := s.id(style{f, i < t.Header, c.Right, strings.ContainsAny(c.Text, "\r\n")})
			fmt.Fprintf(w, `<table:table-cell table:style-name="C%d"`, idx)
			if m, ok := spans[id]; ok {
				fmt.Fprintf(w, ` table:number-columns-spanned="%d" table:number-rows-spanned="%d"`, m.Cols, m.Rows)
			}
			switch c.Kind {
			case Empty:
				io.WriteString(w, "/>")
				continue
			case Date:
				fmt.Fprintf(w, ` office:value-type="date" office:date-value="%s"`, c.Date.Format("2006-01-02"))
			case Number:
				kind := "float"
				if c.Percent {
					kind = "percentage"
				}
				fmt.Fprintf(w, ` office:value-type="%s" office:value="%s"`, kind, v)
			case Text:
				io.WriteString(w, ` office:value-type="string" office:string-value="`)
				xml.EscapeText(w, []byte(c.Text))
				io.WriteString(w, `"`)
			}
			io.WriteString(w, "><text:p>")
			odf.Text(w, c.Text)
			io.WriteString(w, "</text:p></table:table-cell>")
		}
		io.WriteString(w, "</table:table-row>")
	}
	return nil
}

func (s *styles) ods() string {
	var b strings.Builder
	b.WriteString(`<office:document-styles` + odf.NS + `><office:styles>`)
	for i, v := range s.list {
		data := ""
		if v.format != "" {
			data = fmt.Sprintf(` style:data-style-name="N%d"`, i)
			locale := fmt.Sprintf(`style:name="N%d" number:language="fr" number:country="FR"`, i)
			if v.format == "dd/mm/yyyy" {
				fmt.Fprintf(&b, `<number:date-style %s><number:day number:style="long"/><number:text>/</number:text><number:month number:style="long"/><number:text>/</number:text><number:year number:style="long"/></number:date-style>`, locale)
			} else {
				kind, suffix := "number", ""
				if strings.HasSuffix(v.format, "%") {
					kind, suffix = "percentage", `<number:text> %</number:text>`
				}
				_, fraction, _ := strings.Cut(strings.TrimSuffix(v.format, "%"), ".")
				fmt.Fprintf(&b, `<number:%s-style %s><number:number number:min-integer-digits="1" number:decimal-places="%d" number:min-decimal-places="%d" number:grouping="%t"/>%s</number:%s-style>`, kind, locale, len(fraction), len(fraction), strings.HasPrefix(v.format, "#"), suffix, kind)
			}
		}
		align, weight, wrap := "start", "normal", "no-wrap"
		if v.right {
			align = "end"
		}
		if v.bold {
			weight = "bold"
		}
		if v.wrap {
			wrap = "wrap"
		}
		fmt.Fprintf(&b, `<style:style style:name="C%d" style:family="table-cell"%s><style:table-cell-properties fo:border="0.5pt solid #000000" style:vertical-align="top" fo:wrap-option="%s"/><style:paragraph-properties fo:text-align="%s"/><style:text-properties fo:font-weight="%s" fo:font-size="10pt"/></style:style>`, i, data, wrap, align, weight)
	}
	b.WriteString("</office:styles></office:document-styles>")
	return b.String()
}
