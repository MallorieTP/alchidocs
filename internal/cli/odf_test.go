package cli

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/run"
)

func TestODFCommande(t *testing.T) {
	root, in, out := dirs(t)
	src := filepath.Join(in, "atelier.pdf")
	put(t, src, samplePDF(reading, stockGrid, scanPage))
	for _, format := range []string{"odt", "ods"} {
		flag := "--" + format
		for _, other := range []string{"--excel", "--word", "--ods", "--odt", "--watch", "--ocr"} {
			if flag != other {
				if _, err := parse([]string{flag, other}); err == nil {
					t.Fatal(flag, other)
				}
			}
		}
		path := filepath.Join(out, "atelier."+format)
		put(t, path, []byte("ancien"))
		code, s, e := call(t, root, flag, "--in", src, "--out", out, "--pages=2", "--json")
		var result run.PDFResult
		if code != 0 || e != "" || json.Unmarshal([]byte(s), &result) != nil || len(result.Files) != 1 {
			t.Fatal(code, s, e)
		}
		f := result.Files[0]
		want := filepath.Join(out, "atelier (2)."+format)
		if f.Pages != 1 || f.DOCX != "" || f.XLSX != "" || format == "odt" && (f.ODT != want || f.Lines != 2 || f.ODS != "") || format == "ods" && (f.ODS != want || f.Tables != 1 || f.Rows != 2 || f.ODT != "") {
			t.Fatal(s)
		}
		z, err := zip.OpenReader(want)
		if err != nil {
			t.Fatal(err)
		}
		z.Close()
		if b, err := os.ReadFile(path); err != nil || string(b) != "ancien" {
			t.Fatal("écrasement")
		}
		code, s, e = call(t, root, flag, "--in", src, "--out", out, "--pages=3", "--json")
		// Le scan reste une image en ODT, il ne fournit aucun tableau ODS.
		if code != 1 || e != "" || strings.Contains(s, `"`+format+`":`) != (format == "odt") {
			t.Fatal(code, s, e)
		}
		code, s, e = call(t, root, flag, "--in", src, "--out", out, "--pages=2-3")
		next := "atelier (3).ods"
		if format == "odt" {
			next = "atelier (4).odt"
		}
		if code != 1 || e != "" || !strings.Contains(s, next) || !strings.Contains(s, "page 3") {
			t.Fatal(code, s, e)
		}
	}
}
