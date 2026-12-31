package office

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func zipData(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, e := range entries {
		f, err := w.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func officeFixture(extra ...[2]string) [][2]string {
	return append([][2]string{
		{"[Content_Types].xml", `<Types><Override ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"word/document.xml", `<document><t>FICTIF</t></document>`},
	}, extra...)
}
func TestUnavailable(t *testing.T) {
	if !errors.Is(ConversionDisponible(), ErrIsolationRequired) {
		t.Fatal("exécution production ouverte sans sandbox")
	}
}
func TestPlans(t *testing.T) {
	for _, name := range []string{"a.docx", "a.xlsx", "a.pptx", "a.odt", "a.ods", "a.odp", "a.txt", "a.rtf", "a.csv"} {
		p, e := PlanFor(name)
		if e != nil || p.PDFFilter == "" {
			t.Fatalf("%s : %v", name, e)
		}
	}
	for _, name := range []string{"a.pdf", "a.doc", "a.xls", "a.ppt", "a.docm", "a.xlsm", "a.pptm", "a.exe"} {
		if _, e := PlanFor(name); !errors.Is(e, ErrUnsupported) {
			t.Fatalf("format %s : %v", name, e)
		}
	}
}
func TestSafeSubset(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{"a.docx", zipData(t, officeFixture())},
		{"a.odt", zipData(t, [][2]string{{"mimetype", "application/vnd.oasis.opendocument.text"}, {"content.xml", "<document><p>Échéance</p></document>"}})},
		{"a.txt", []byte("Échéance fictive")},
		{"a.rtf", []byte(`{\rtf1\ansi Test}`)},
		{"a.csv", []byte("Nom,Articles\nFictif,12\n")},
	}
	for _, c := range cases {
		if _, e := Preflight(c.name, c.data); e != nil {
			t.Errorf("%s : %v", c.name, e)
		}
	}
}
func TestUnsafeZIP(t *testing.T) {
	cases := []struct {
		name    string
		entries [][2]string
	}{
		{"macro", officeFixture([2]string{"word/vbaProject.bin", "x"})},
		{"external link", officeFixture([2]string{"word/_rels/document.xml.rels", `<Relationships><Relationship TargetMode="External" Target="https://invalid.example"/></Relationships>`})},
		{"external file", officeFixture([2]string{"word/extra.xml", `<x href="file:///C:/test"/></x>`})},
		{"traversal", officeFixture([2]string{"../file", "x"})},
		{"external relative traversal", officeFixture([2]string{"word/_rels/document.xml.rels", `<Relationships><Relationship Target="../../../file"/></Relationships>`})},
		{"external encoded", officeFixture([2]string{"word/_rels/document.xml.rels", `<Relationships><Relationship Target="%66ile%3a%2f%2fexample"/></Relationships>`})},
		{"backslash", officeFixture([2]string{"word\\test", "x"})},
		{"case duplicate", officeFixture([2]string{"WORD/DOCUMENT.XML", "<x/>"})},
		{"DTD", officeFixture([2]string{"word/extra.xml", `<!DOCTYPE x [<!ENTITY z SYSTEM "file:///test">]><x/>`})},
		{"formule", officeFixture([2]string{"word/extra.xml", `<f>WEBSERVICE("https://invalid.example")</f>`})},
		{"OLE", officeFixture([2]string{"word/embeddings/a.bin", "x"})},
		{"DDE", officeFixture([2]string{"word/extra.xml", `<instrText>DDEAUTO cmd test</instrText>`})},
		{"document wrong", [][2]string{{"mimetype", "application/vnd.oasis.opendocument.text"}, {"content.xml", "<x/>"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, e := Preflight("a.docx", zipData(t, c.entries)); e == nil {
				t.Fatal("accepté")
			}
		})
	}
}
func TestPlainGuards(t *testing.T) {
	for _, c := range []struct{ name, data string }{{"a.csv", "name\n=1+1"}, {"a.csv", "name\n@SUM(A1)"}, {"a.csv", "name\n +1"}, {"a.csv", "name\n\"unterminated"}, {"a.rtf", `{\rtf1\object\objdata 01}`}, {"a.txt", "a\x00b"}, {"a.rtf", "fake"}} {
		if _, e := Preflight(c.name, []byte(c.data)); e == nil {
			t.Errorf("accepté : %s", c.name)
		}
	}
	if _, e := Preflight("a.txt", make([]byte, MaxInput+1)); !errors.Is(e, ErrLimit) {
		t.Fatal("quota non appliqué")
	}
}
func TestArguments(t *testing.T) {
	p, _ := PlanFor("a.txt")
	d := t.TempDir()
	input := filepath.Join(d, "a.txt")
	out := filepath.Join(d, "out")
	a, e := fixtureArgs(p, "file:///temp/profile", input, out)
	if e != nil {
		t.Fatal(e)
	}
	joined := strings.Join(a, " ")
	for _, needle := range []string{"-env:UserInstallation=file:///temp/profile", "--headless", "--norestore", "--infilter=Text (encoded):UTF8,LF", "writer_pdf_Export", "ExportFormFields", "IsAddStream", "SelectPdfVersion"} {
		if !strings.Contains(joined, needle) {
			t.Errorf("option absente %s", needle)
		}
	}
	if _, e := fixtureArgs(p, "http://invalid.example", input, out); e == nil {
		t.Fatal("profile réseau accepté")
	}
	if !strings.Contains(profileRegistry, "<value>3</value>") {
		t.Fatal("niveau macro")
	}
}
func TestFixturesFromSibling(t *testing.T) {
	// Utiliser uniquement des fichiers d’essai synthétiques.
	dir := os.Getenv("ALCHIDOCS_SYNTHETIC_OFFICE_FIXTURES")
	if dir == "" {
		t.Skip("banc synthétique distinct non fourni")
	}
	for _, n := range []string{"fixture-odt.docx", "fixture-odt.odt", "fixture-ods.xlsx", "fixture-ods.ods"} {
		b, e := os.ReadFile(filepath.Join(dir, n))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = Preflight(n, b); e != nil {
			t.Errorf("%s : %v", n, e)
		}
	}
}

func TestSymlinkArchive(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, entry := range officeFixture() {
		f, _ := w.Create(entry[0])
		f.Write([]byte(entry[1]))
	}
	h := &zip.FileHeader{Name: "word/unsafe-link"}
	h.SetMode(os.ModeSymlink | 0777)
	f, e := w.CreateHeader(h)
	if e != nil {
		t.Fatal(e)
	}
	f.Write([]byte("../../file"))
	w.Close()
	if _, e := Preflight("a.docx", b.Bytes()); !errors.Is(e, ErrUnsafe) {
		t.Fatal("lien symbolique accepté")
	}
}
