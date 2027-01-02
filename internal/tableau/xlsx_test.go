package tableau

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"reflect"
	"strings"
	"testing"
)

func column(values ...string) Table {
	var a Table
	for _, s := range values {
		a.Rows = append(a.Rows, []Cell{{Kind: Text, Text: s}})
	}
	classify(context.Background(), &a)
	return a
}

func TestNumbers(t *testing.T) {
	for s, want := range map[string]string{
		"1 169,28": "1169.28", "1.169,28": "1169.28", "1,169.28": "1169.28", "-12,5": "-12.5",
		"1\u00a0169,28": "1169.28", "1\u202f169,28": "1169.28", "1\u2009169,28": "1169.28", "12 %": "12", "0.125": "0.125", "1,123,456": "1123456",
		"1,234": "", "1.234": "", "(12,50)": "", "12,50 €": "", "12 34": "", "12.3,4": "", "00451": "", "2356789012345678": "", "2E3": "", "=6+3": "",
	} {
		c := column(s).Rows[0][0]
		if c.Text != s || c.Number != want || (want == "") != (c.Kind == Text) {
			t.Errorf("%q : %+v", s, c)
		}
	}
	for _, tt := range []struct{ a, b, want string }{
		{"1,234", "12,50", "1.234"}, {"1.234", "12,50", "1234"}, {"1,234", "12.50", "1234"}, {"1.234", "12.50", "1.234"},
		{"75000", "00451", ""}, {"12", "1234567890123456", ""}, {"12", "A-12", ""}, {"12", "01 02 03 04 05", ""},
	} {
		if got := column(tt.a, tt.b).Rows[0][0].Number; got != tt.want {
			t.Errorf("%+v lu %q", tt, got)
		}
	}
}

func TestDates(t *testing.T) {
	a := column("03/04/2026", "2024-02-29", "1900-03-01", "9999-12-31")
	for i, v := range []string{"2026-04-03", "2024-02-29", "1900-03-01", "9999-12-31"} {
		c := a.Rows[i][0]
		if c.Kind != Date || c.Date.Format("2006-01-02") != v {
			t.Fatal(c)
		}
	}
	for _, s := range []string{"02/14/2026", "29/02/1900", "2025-02-29", "1900-02-28"} {
		for _, row := range column(s, "03/04/2026").Rows {
			if row[0].Kind != Text {
				t.Fatal(s, row)
			}
		}
	}
}

func parts(t *testing.T, b []byte) map[string]string {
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
		var v any
		if e := xml.Unmarshal(data, &v); e != nil {
			t.Fatal(f.Name, e)
		}
		out[f.Name] = string(data)
	}
	return out
}

func TestWorkbook(t *testing.T) {
	a := one(t, pdf(lattice+at(15, 70, "Date")+at(115, 70, "Taux")+at(15, 30, "01/03/1900")+at(175, 30, "12 %")))
	b := column("1 169,28", "-0,05 %", "=2+3\n<&")
	for i := range b.Rows {
		b.Rows[i] = append(b.Rows[i], Cell{})
	}
	b.Merges = []Merge{{2, 0, 1, 2}}
	tables := []Table{a, b}
	checkODS(t, tables)
	data, e := XLSX(tables)
	if e != nil {
		t.Fatal(e)
	}
	again, e := XLSX(tables)
	if e != nil || !bytes.Equal(data, again) {
		t.Fatal("sortie instable")
	}
	files := parts(t, data)
	if len(files) != 7 {
		t.Fatal(len(files))
	}
	for file, items := range map[string][]string{
		"xl/workbook.xml":          {"Tableau 1", "Tableau 2"},
		"xl/worksheets/sheet1.xml": {`state="frozen"`, `topLeftCell="A2"`},
		"xl/worksheets/sheet2.xml": {`ref="A3:B3"`},
		"xl/styles.xml":            {"<b/>", "dd/mm/yyyy", "#,##0.00", "0.00%", `horizontal="right"`, `wrapText="1"`},
	} {
		for _, needle := range items {
			if !strings.Contains(files[file], needle) {
				t.Errorf("%s : %s absent", file, needle)
			}
		}
	}
	for id, want := range map[string]map[string]string{
		"1": {"A1": "inlineStr:Date", "B1": "inlineStr:Taux", "A2": "n:61", "B2": "n:0.12"},
		"2": {"A1": "n:1169.28", "A2": "n:-0.0005", "A3": "inlineStr:=2+3\n<&", "B1": ":", "B2": ":", "B3": ":"},
	} {
		got := readCells(t, files["xl/worksheets/sheet"+id+".xml"])
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("feuille %s : %+v", id, got)
		}
	}
}

func readCells(t *testing.T, data string) map[string]string {
	t.Helper()
	var sheet struct {
		Cells []struct {
			Ref     string  `xml:"r,attr"`
			Type    string  `xml:"t,attr"`
			Value   string  `xml:"v"`
			Text    string  `xml:"is>t"`
			Formula *string `xml:"f"`
		} `xml:"sheetData>row>c"`
	}
	if e := xml.Unmarshal([]byte(data), &sheet); e != nil {
		t.Fatal(e)
	}
	got := map[string]string{}
	for _, c := range sheet.Cells {
		if c.Formula != nil {
			t.Fatal("formule")
		}
		got[c.Ref] = c.Type + ":" + c.Value + c.Text
	}
	if len(sheet.Cells) != len(got) {
		t.Fatal("adresse en double")
	}
	return got
}

func TestLimits(t *testing.T) {
	for _, encode := range []func([]Table) ([]byte, error){XLSX, ODS} {
		for _, s := range []string{"\x01", "\xff", "\ufffe", strings.Repeat("x", 32768), strings.Repeat("🌡", 16384)} {
			if _, e := encode([]Table{column(s)}); e == nil {
				t.Fatal("texte invalide accepté")
			}
		}
		if _, e := encode([]Table{column(strings.Repeat("x", 32767))}); e != nil {
			t.Fatal(e)
		}
		for _, a := range []Table{
			{Rows: [][]Cell{make([]Cell, 16385)}},
			{Rows: make([][]Cell, 1048577)},
			{Rows: [][]Cell{{{Kind: Number, Number: "1<2"}}}},
			{Rows: [][]Cell{{{}, {Kind: Text, Text: "12"}}}, Merges: []Merge{{0, 0, 1, 2}}},
		} {
			if _, e := encode([]Table{a}); e == nil {
				t.Fatal("classeur invalide accepté")
			}
		}
	}
	if ref(1048575, 16383) != "XFD1048576" {
		t.Fatal("adresse limite")
	}
}
