package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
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
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<document xmlns="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><body><p><r><t>FICTIF</t></r></p></body></document>`},
	}, extra...)
}

func TestSafeSubset(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{"a.docx", zipData(t, officeFixture())}}

	for _, c := range cases {
		if _, e := Preflight(c.name, c.data); e != nil {
			t.Errorf("%s : %v", c.name, e)
		}
	}
}

func TestUnsafeZIP(t *testing.T) {
	rel := func(target string) string {
		return `<Relationships xmlns="` + relNS + `"><Relationship Id="photo" Type="` + docRel + `image" Target="` + target + `"/></Relationships>`
	}
	const relations = "word/_rels/document.xml.rels"
	const invalidPath = "chemin interdit ou en double dans l’archive"
	cases := []struct{ name, part, value, reason string }{
		{"external file", "word/extra.xml", `<x href="file:///C:/test"/>`, "référence extérieure"},
		{"média inconnu", "word/media/programme.exe", "fictif", "type de média non reconnu"},
		{"traversal", "../file", "x", invalidPath},
		{"external relative traversal", relations, rel("../../../file"), "relation externe ou cible absente"},
		{"external encoded", relations, rel("%66ile%3a%2f%2fexample"), "relation externe ou cible absente"},
		{"backslash", `word\test`, "x", invalidPath},
		{"case duplicate", "WORD/DOCUMENT.XML", "<x/>", invalidPath},
		{"DTD", "word/extra.xml", `<!DOCTYPE x><x/>`, "directive XML"},
		{"DDE", "word/extra.xml", "<instrText>DDEAUTO</instrText>", "champ DDE"},
		{"binaire", "word/autre.bin", "données", "élément binaire ou format interne non autorisé"},
	}
	if _, e := Preflight("a.docx", zipData(t, officeFixture())); e != nil {
		t.Fatal(e)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, e := Preflight("a.docx", zipData(t, officeFixture([2]string{c.part, c.value})))
			if !errors.Is(e, ErrUnsafe) || e.Error() != refused(c.reason).Error() {
				t.Fatal(e)
			}
		})
	}
}

func TestPlainGuards(t *testing.T) {
	for _, ext := range []string{"csv", "rtf", "txt"} {
		if _, e := Preflight("a."+ext, zipData(t, officeFixture())); e == nil || e.Error() != refused("format inconnu").Error() {
			t.Error(ext, e)
		}
	}
	if _, e := Preflight("a.docx", make([]byte, MaxInput+1)); !errors.Is(e, ErrLimit) {
		t.Fatal("quota non appliqué")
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

func TestLimites(t *testing.T) {
	entries := officeFixture()
	for len(entries) <= MaxEntries {
		entries = append(entries, [2]string{"a", ""})
	}
	if _, err := Preflight("a.docx", zipData(t, entries)); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	if _, err := Preflight("a.docx", zipData(t, officeFixture([2]string{"word/volume.xml", strings.Repeat("x", 500000)}))); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	if _, err := Preflight("a.xlsx", zipData(t, officeFixture())); !errors.Is(err, ErrUnsafe) {
		t.Fatal(err)
	}
	data := zipData(t, officeFixture())
	data[30] = 'x'
	if _, err := Preflight("a.docx", data); !errors.Is(err, ErrUnsafe) {
		t.Fatal(err)
	}
}

func TestLiens(t *testing.T) {
	for _, tc := range []struct {
		kind, target string
		ok           bool
	}{
		{"hyperlink", "https://example.invalid", true},
		{"image", "https://example.invalid", true},
		{"hyperlink", "file:document", true},
		{"attachedTemplate", "modele", true}, {"oleObject", "objet", true}, {"script", "actif", false},
	} {
		rel := `<Relationships xmlns="` + relNS + `"><Relationship Id="rel" Type="` + docRel + tc.kind + `" Target="` + tc.target + `" TargetMode="External"/></Relationships>`
		_, err := Preflight("a.docx", zipData(t, officeFixture([2]string{"word/_rels/document.xml.rels", rel})))
		if (err == nil) != tc.ok {
			t.Fatal(tc.kind, err)
		}
	}
}

func TestPartiesEcarteesDuRendu(t *testing.T) {
	parts := officeFixture([2]string{"word/vbaProject.bin", "inerte"}, [2]string{"word/activeX/activeX1.bin", "inerte"}, [2]string{"word/embeddings/objet.bin", "inerte"}, [2]string{"word/comments.xml", "<comments/>"})
	data := zipData(t, parts)
	original := bytes.Clone(data)
	i, e := Preflight("test.docm", data)
	if e != nil {
		t.Fatal(e)
	}
	b, e := i.renderInput(data)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(z.File) != 3 {
		t.Fatal("parties à écarter", e)
	}
	for j, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		if closeErr := r.Close(); err != nil || closeErr != nil || string(content) != parts[j][1] {
			t.Fatal("partie conservée altérée", f.Name, err, closeErr)
		}
		if f.Name != parts[j][0] {
			t.Fatal(f.Name)
		}
	}
	if len(data) <= len(b) || !bytes.Equal(data, original) {
		t.Fatal("original altéré")
	}
}

func TestPasse8Description(t *testing.T) {
	const head = `</t><drawing><docPr id="3" name='Bleu "vert"' descr='Ciel &amp; air' title="Midi" /></drawing><t>`
	parts := wordParts(head + "Toile")
	parts[2][1] = "\ufeff" + parts[2][1]
	parts = append(parts, [2]string{"docProps/core.xml", "<props/>"})
	data := zipData(t, parts)
	original := bytes.Clone(data)
	i, err := Preflight("toile.docx", data)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := i.renderInput(data)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(rendered), int64(len(rendered)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 3 || !bytes.Equal(data, original) || !strings.Contains(i.note(), "description") {
		t.Error("propriétés, intégrité ou avertissement", i.note())
	}
	r, err := z.File[2].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	content, err := io.ReadAll(r)
	want := strings.NewReplacer("Ciel &amp; air", "", "Midi", "").Replace(parts[2][1])
	if err != nil || string(content) != want {
		t.Error("XML attendu non obtenu", err)
	}
}
