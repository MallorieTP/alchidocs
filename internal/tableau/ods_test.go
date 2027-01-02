package tableau

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

// Relire les cases dans l'ordre, y compris les emplacements couverts.
func checkODS(t *testing.T, tables []Table) map[string]string {
	t.Helper()
	data, err := ODS(tables)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ODS(tables)
	if err != nil || !bytes.Equal(again, data) {
		t.Fatal("ODS instable", err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(f.Name, ".xml") {
			if err = xml.Unmarshal(b, new(any)); err != nil {
				t.Fatal(f.Name, err)
			}
		}
		files[f.Name] = string(b)
	}
	var doc struct {
		Tables []struct {
			Rows []struct {
				Cells []struct {
					XMLName xml.Name
					Kind    string  `xml:"value-type,attr"`
					Number  string  `xml:"value,attr"`
					Date    string  `xml:"date-value,attr"`
					Text    string  `xml:"string-value,attr"`
					Formula *string `xml:"formula,attr"`
				} `xml:",any"`
			} `xml:"table-row"`
		} `xml:"body>spreadsheet>table"`
	}
	if err = xml.Unmarshal([]byte(files["content.xml"]), &doc); err != nil || len(doc.Tables) != len(tables) {
		t.Fatal("feuilles", err)
	}
	for k, a := range tables {
		rows := doc.Tables[k].Rows
		if len(rows) != len(a.Rows) {
			t.Fatal("rangées")
		}
		for i, row := range a.Rows {
			if len(rows[i].Cells) != len(row) {
				t.Fatal("colonnes")
			}
			for j, c := range row {
				got := rows[i].Cells[j]
				kind, v := "", ""
				switch c.Kind {
				case Text:
					kind, v = "string", c.Text
				case Date:
					kind, v = "date", c.Date.Format("2006-01-02")
				case Number:
					kind, v = "float", c.Number
					if c.Percent {
						kind, v = "percentage", percent(c.Number)
					}
				}
				if got.Formula != nil || got.Kind != kind || got.Number+got.Date+got.Text != v || got.XMLName.Local == "covered-table-cell" && c.Kind != Empty {
					t.Fatal(k, ref(i, j), got, kind, v)
				}
			}
		}
	}
	return files
}

func TestODS(t *testing.T) {
	a := Table{Rows: [][]Cell{
		{{Kind: Text, Text: "Effectifs de bibliothèque"}, {}, {}},
		{{}, {Kind: Text, Text: "=2+3\n<&  "}, {Kind: Number, Number: "-0.05", Percent: true, Decimals: 2}},
		{{Kind: Text, Text: "_x0041_"}, {Kind: Text, Text: "007"}, {Kind: Number, Number: "1169.28", Grouped: true, Decimals: 2}},
	}, Header: 1, Merges: []Merge{{0, 0, 1, 3}}}
	f := checkODS(t, []Table{a, column("2024-02-29")})
	for name, items := range map[string][]string{
		"content.xml":           {`office:value="-0.0005"`, `office:date-value="2024-02-29"`, `table:number-columns-spanned="3"`, "<table:covered-table-cell/>", "<text:line-break/>", `text:c="2"`},
		"styles.xml":            {`number:language="fr"`, `number:country="FR"`, `number:decimal-places="2"`, `number:grouping="true"`, `fo:font-weight="bold"`, `fo:border=`, `fo:wrap-option="wrap"`},
		"settings.xml":          {"VerticalSplitMode", "VerticalSplitPosition", `config:name="Tableau 1"`},
		"META-INF/manifest.xml": {"settings.xml", "styles.xml", "content.xml"},
	} {
		for _, item := range items {
			if !strings.Contains(f[name], item) {
				t.Error(name, item)
			}
		}
	}
}
