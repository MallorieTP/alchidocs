package pdfout

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"alchidocs/internal/imgload"
)

func deflate(data []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(data)
	w.Close()
	return b.Bytes()
}

// emptyPages fabrique un PDF valide de n pages vides, presque tout entier dans des flux
// compressés : quelques Mo pour un million d'objets. padding espaces de plus finissent
// chaque flux.
func emptyPages(n, padding int) []byte {
	const perStream = 100
	streams := (n + perStream - 1) / perStream
	firstPage := 3 + streams // 1 : catalogue ; 2 : liste des pages ; puis les flux d'objets
	var b, xref bytes.Buffer
	entry := func(kind byte, where uint32, index uint16) {
		xref.WriteByte(kind)
		binary.Write(&xref, binary.BigEndian, where)
		binary.Write(&xref, binary.BigEndian, index)
	}
	b.WriteString("%PDF-1.5\n%\xe2\xe3\xcf\xd3\n")
	entry(0, 0, 0xFFFF)
	object := func(num int, body string) {
		entry(1, uint32(b.Len()), 0)
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	object(1, "<</Type/Catalog/Pages 2 0 R>>")
	var kids bytes.Buffer
	for i := range n {
		fmt.Fprintf(&kids, "%d 0 R ", firstPage+i)
	}
	object(2, fmt.Sprintf("<</Type/Pages/MediaBox[0 0 9 9]/Count %d/Kids[%s]>>", n, kids.Bytes()))
	for s := range streams {
		var index, bodies bytes.Buffer
		count := min(perStream, n-s*perStream)
		for i := range count {
			fmt.Fprintf(&index, "%d %d ", firstPage+s*perStream+i, bodies.Len())
			bodies.WriteString("<</Type/Page/Parent 2 0 R>> ")
		}
		bodies.Write(bytes.Repeat([]byte{' '}, padding))
		data := deflate(append(index.Bytes(), bodies.Bytes()...))
		object(3+s, fmt.Sprintf("<</Type/ObjStm/N %d/First %d/Filter/FlateDecode/Length %d>>\nstream\n%s\nendstream", count, index.Len(), len(data), data))
	}
	for i := range n {
		entry(2, uint32(3+i/perStream), uint16(i%perStream))
	}
	last, start := firstPage+n, b.Len()
	entry(1, uint32(start), 0)
	data := deflate(xref.Bytes())
	fmt.Fprintf(&b, "%d 0 obj\n<</Type/XRef/Size %d/W[1 4 2]/Root 1 0 R/Filter/FlateDecode/Length %d>>\nstream\n%s\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n",
		last, last+1, len(data), data, start)
	return b.Bytes()
}

// scanPDF fabrique un PDF de numérisation : une image grise A4 à 300 points par pouce
// par page, compressée sans perte, avec une table d'objets ordinaire.
func scanPDF(pages int) []byte {
	const w, h = 2480, 3508
	img := deflate(bytes.Repeat([]byte{200, 201, 202, 203}, w*h/4))
	var b bytes.Buffer
	var offsets []int
	object := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 3+3*i)
	}
	object("<</Type/Catalog/Pages 2 0 R>>")
	object(fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", pages, kids))
	for i := range pages {
		n := 3 + 3*i
		object(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</XObject<</Im0 %d 0 R>>>>/Contents %d 0 R>>", n+1, n+2))
		object(fmt.Sprintf("<</Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/DeviceGray/BitsPerComponent 8/Filter/FlateDecode/Length %d>>\nstream\n%s\nendstream", w, h, len(img), img))
		const content = "q 595 0 0 842 0 0 cm /Im0 Do Q"
		object(fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(content), content))
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, start)
	return b.Bytes()
}

// pdfOf rend un PDF fait de ces objets, numérotés à partir de 1, avec une table ordinaire.
// Le premier est le catalogue.
func pdfOf(bodies ...string) []byte {
	var b, table bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	for i, body := range bodies {
		fmt.Fprintf(&table, "%010d 00000 n \n", b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	size, start := len(bodies)+1, b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n%strailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", size, table.Bytes(), size, start)
	return b.Bytes()
}

// tableOf rend un PDF d'une page et de n objets inutiles.
func tableOf(n int) []byte {
	return pdfOf(append([]string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Count 1/Kids[3 0 R]>>", "<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]>>"},
		slices.Repeat([]string{"0"}, n)...)...)
}

// samePage rend un PDF fait d'une seule page, citée n fois.
func samePage(n int) []byte {
	return pdfOf("<</Type/Catalog/Pages 2 0 R>>",
		fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", n, strings.Repeat("3 0 R ", n)),
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]>>")
}

// Un PDF d'un million de pages vides est refusé aussitôt, seul ou à réunir ; le même en
// petit passe : c'est bien le nombre d'objets, ou de pages, qui est refusé.
func TestBuildTropDObjets(t *testing.T) {
	for name, pdf := range map[string][]byte{"1 000 pages": emptyPages(1000, 0), "table ordinaire": tableOf(1000), "1 000 fois la même page": samePage(1000)} {
		if _, err := Build(context.Background(), []Source{{PDF: pdf}}, io.Discard); err != nil {
			t.Fatalf("%s : %v", name, err)
		}
	}
	bomb := emptyPages(1_000_000, 0)
	for name, sources := range map[string][]Source{
		"seul":            {{PDF: bomb}},
		"à réunir":        {source(t, "petit.jpg"), {PDF: bomb}},
		"table ordinaire": {{PDF: tableOf(maxObjects)}},
		"la même page":    {{PDF: samePage(maxObjects + 1)}},
	} {
		start := time.Now()
		_, err := Build(context.Background(), sources, io.Discard)
		if !errors.Is(err, ErrTooManyObjects) {
			t.Errorf("%s : %v", name, err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s : refusé en %v", name, d)
		}
	}
}

// La limite vaut aussi pour les numéros d'objet d'un PDF dont la table est à refaire : pour
// un seul objet au numéro géant, la réunion demanderait des dizaines de Go. L'essai s'en tient
// à cinq millions, que le programme supporte même sans ce contrôle.
func TestBuildNumeroDObjetGeant(t *testing.T) {
	photo := source(t, "petit.jpg")
	for number, ok := range map[int]bool{maxObjects - 1: true, maxObjects: false, 5_000_000: false, math.MaxInt64: false} {
		pdf := onePage("", withFont, letters)
		pdf = bytes.Replace(pdf, []byte("\n64 0 obj"), []byte(fmt.Sprintf("\n%d 0 obj", number)), 1)
		pdf = append(pdf[:bytes.LastIndex(pdf, []byte("startxref"))], "startxref\n7\n%%EOF\n"...)
		for order, sources := range map[string][]Source{"d'abord": {{PDF: pdf}, photo}, "ensuite": {photo, {PDF: pdf}}} {
			if n, err := Build(context.Background(), sources, io.Discard); ok && (err != nil || n != 2) || !ok && !errors.Is(err, ErrDamaged) {
				t.Errorf("numéro %d, %s : %d pages, %v", number, order, n, err)
			}
		}
	}
}

// Pour renuméroter une liste, pdfcpu prend plus de 200 fois sa place dans le fichier : trop
// longue, elle épuiserait la mémoire. Seul, le PDF est recopié.
func TestBuildListeGeante(t *testing.T) {
	photo := source(t, "petit.jpg")
	for zeros, ok := range map[int]bool{4 * maxObjects: true, 5*maxObjects + 1: false} {
		long := Source{PDF: onePage("", withFont, letters, "["+strings.Repeat("0 ", zeros)+"]")}
		if _, err := Build(context.Background(), []Source{long}, io.Discard); err != nil {
			t.Errorf("%d valeurs, seul : %v", zeros, err)
		}
		if n, err := Build(context.Background(), []Source{photo, long}, io.Discard); ok && (err != nil || n != 2) || !ok && !errors.Is(err, ErrDamaged) {
			t.Errorf("%d valeurs : %d pages, %v", zeros, n, err)
		}
	}
	// Et toutes les listes d'un PDF ensemble.
	c := checker{values: 50*maxObjects - 3}
	if list := (types.Array{types.Integer(0), types.Integer(0)}); !c.refs(list) || c.refs(list) {
		t.Errorf("%d valeurs en tout", c.values)
	}
}

// Un flux qui gonfle au-delà du plafond est refusé pour cela, sans être décompressé en
// entier. L'essai l'abaisse à 1 Mo : il ne prend rien de gros.
func TestPlafondDeDecompression(t *testing.T) {
	conf := configuration()
	if conf.Limits.MaxDecodeBytes != 64<<20 {
		t.Errorf("plafond de %d octets", conf.Limits.MaxDecodeBytes)
	}
	conf.Limits.MaxDecodeBytes = 1 << 20
	for padding, ok := range map[int]bool{0: true, 1<<20 - 1000: true, 1 << 20: false, 5 << 20: false} {
		_, err := api.PageCount(context.Background(), bytes.NewReader(emptyPages(1, padding)), conf)
		if ok && err != nil || !ok && (err == nil || !overLimit(err)) {
			t.Errorf("%d octets de plus : %v", padding, err)
		}
	}
}

// Une pièce jointe de plus de 200 000 octets a elle aussi une entrée /Size.
func TestDeclaresTooMany(t *testing.T) {
	for text, want := range map[string]bool{
		"9 0 obj<</Type/XRef/Size 200001/W[1 2 1]>>stream":        true,
		"9 0 obj<</Size 99999999999999999999 /Type /XRef>>stream": true,
		"9 0 obj<</Type/XRef/Size 200000>>stream":                 false,
		"8 0 obj<</Type/EmbeddedFile/Params<</Size 345678>>>>stream\nendstream endobj 9 0 obj<</Type/XRef/Size 12>>stream /Size 345678": false,
		"": false,
	} {
		if got := declaresTooMany([]byte(text)); got != want {
			t.Errorf("%s : %v", text, got)
		}
	}
}

// Un PDF de numérisation ordinaire reste accepté, seul ou réuni à une image.
func TestBuildNumerisation(t *testing.T) {
	photo, err := os.ReadFile("../../testdata/petit.jpg")
	if err != nil {
		t.Fatal(err)
	}
	pages := make([]imgload.Page, 40)
	for i := range pages {
		pages[i] = imgload.Page{Data: photo, Format: "jpeg", Width: 800, Height: 600}
	}
	var jpegs bytes.Buffer
	if _, err := Build(context.Background(), []Source{{Pages: pages}}, &jpegs); err != nil {
		t.Fatal(err)
	}
	for name, pdf := range map[string][]byte{"JPEG": jpegs.Bytes(), "sans perte": scanPDF(40)} {
		for _, sources := range [][]Source{{{PDF: pdf}}, {{PDF: pdf}, source(t, "petit.jpg")}} {
			if n, err := Build(context.Background(), sources, io.Discard); err != nil || n != 39+len(sources) {
				t.Errorf("%s, %d source(s) : %d pages, %v", name, len(sources), n, err)
			}
		}
	}
}

// Chaque table fait relire ses alentours : un fichier qui n'est fait que de cela est
// refusé après les 1 000 premières.
func TestTropDeTables(t *testing.T) {
	const table = "/Type/XRef "
	if declaresTooMany(bytes.Repeat([]byte(table), 1000)) {
		t.Error("1 000 tables : refusé")
	}
	if !declaresTooMany(bytes.Repeat([]byte(table), 1001)) {
		t.Error("1 001 tables : accepté")
	}
	hostile := bytes.Repeat([]byte(table), 300_000) // 3 Mo
	if _, err := Build(context.Background(), []Source{{PDF: hostile}}, io.Discard); !errors.Is(err, ErrTooManyObjects) {
		t.Errorf("3 Mo de tables : %v", err)
	}
}

// Un PDF coupé en route n'a plus sa marque de fin. pdfcpu le répare sans rien dire : il
// serait annoncé entier avec des pages en moins. Refusé, seul ou réuni.
func TestBuildPDFCoupe(t *testing.T) {
	whole, photo := scanPDF(3), source(t, "petit.jpg")
	check := func(name string, pdf []byte, ok bool) {
		t.Helper()
		for _, sources := range [][]Source{{{PDF: pdf}}, {{PDF: pdf}, photo}} {
			n, err := Build(context.Background(), sources, io.Discard)
			if ok && (err != nil || n != 2+len(sources)) || !ok && err == nil {
				t.Errorf("%s, %d source(s) : %d pages annoncées, %v", name, len(sources), n, err)
			}
		}
	}
	check("entier", whole, true)
	check("sans son dernier saut de ligne", whole[:len(whole)-1], true)
	check("suivi de quelques octets", append(bytes.Clone(whole), make([]byte, 1000)...), true)
	check("sans sa marque de fin", whole[:len(whole)-len("%%EOF\n")], false)
	object := []byte("endobj\n")
	for at, n := 0, 1; ; n++ {
		i := bytes.Index(whole[at:], object)
		if i < 0 {
			break
		}
		at += i + len(object)
		check(fmt.Sprintf("coupé après l'objet %d", n), whole[:at], false)
		check(fmt.Sprintf("coupé juste avant la fin de l'objet %d", n), whole[:at-len(object)-4], false)
	}
}
