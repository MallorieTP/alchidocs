package cli

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"alchidocs/internal/run"
	"alchidocs/internal/tableau"
)

// Le nombre vient après la case vide. La seconde page n’a pas de quadrillage.
const stockGrid = "10 10 270 80 re 100 10 m 100 90 l 190 10 m 190 90 l 10 50 m 280 50 l S " +
	"BT /F 10 Tf 15 70 Td (Stock) Tj 90 0 Td (Lot) Tj 90 0 Td (Quantit\\351) Tj ET " +
	"BT /F 10 Tf 15 30 Td (Vis) Tj 180 0 Td (16) Tj ET"

func stockPDF() []byte {
	return samplePDF(stockGrid, "BT /F 10 Tf 15 70 Td (Notes) Tj ET")
}

func samplePDF(pages ...string) []byte {
	return samplePDFBoxes(nil, pages...)
}

func samplePDFBoxes(boxes map[int]string, pages ...string) []byte {
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"}
	var kids strings.Builder
	for i, body := range pages {
		n := len(objects) + 1
		fmt.Fprintf(&kids, "%d 0 R ", n)
		extra := ""
		if box := boxes[i+1]; box != "" {
			extra = " /MediaBox [" + box + "]"
		}
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R%s >>", n+1, extra), fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(body), body))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] /MediaBox [0 0 300 300] /Resources << /Font << /F 3 0 R >> >> >>", len(pages), kids.String())
	var b bytes.Buffer
	b.WriteString("%PDF-1.6\n")
	var offsets []int
	for i, obj := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return b.Bytes()
}

func TestExcelDeBoutEnBout(t *testing.T) {
	root, in, out := dirs(t)
	pdf := filepath.Join(in, "stock.pdf")
	original := stockPDF()
	put(t, pdf, original)
	occupied := filepath.Join(out, "stock.xlsx")
	put(t, occupied, []byte("ancien"))
	for i, pages := range []string{"1", "1-2"} {
		code, s, e := call(t, root, "--excel", "--in", pdf, "--out", out, "--pages", pages, "--json")
		var res run.PDFResult
		if code != i || e != "" || json.Unmarshal([]byte(s), &res) != nil || len(res.Files) != 1 {
			t.Fatal(code, s, e)
		}
		f := res.Files[0]
		want := filepath.Join(out, fmt.Sprintf("stock (%d).xlsx", i+2))
		if f.PDF != pdf || f.XLSX != want || f.Pages != i+1 || f.Tables != 1 || f.Rows != 2 || f.Issues == nil || len(f.Issues) != i {
			t.Fatal(s)
		}
		if i == 1 && f.Issues[0] != (tableau.Issue{Page: 2, Reason: "aucun tableau détecté"}) {
			t.Fatal(s)
		}
		checkStock(t, want)
	}
	for path, want := range map[string][]byte{pdf: original, occupied: []byte("ancien")} {
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatal("fichier remplacé", path, err)
		}
	}
}

func checkStock(t *testing.T, path string) {
	t.Helper()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	sheet, err := z.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer sheet.Close()
	type cell struct {
		Ref    string `xml:"r,attr"`
		Kind   string `xml:"t,attr"`
		Text   string `xml:"is>t"`
		Number string `xml:"v"`
	}
	var got struct {
		Cells []cell `xml:"sheetData>row>c"`
	}
	if err := xml.NewDecoder(sheet).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := []cell{
		{"A1", "inlineStr", "Stock", ""}, {"B1", "inlineStr", "Lot", ""}, {"C1", "inlineStr", "Quantité", ""},
		{"A2", "inlineStr", "Vis", ""}, {"B2", "", "", ""}, {"C2", "n", "", "16"},
	}
	if !slices.Equal(got.Cells, want) {
		t.Fatalf("cases lues %+v, attendues %+v", got.Cells, want)
	}
}
