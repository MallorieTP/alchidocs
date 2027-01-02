package word

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"reflect"
	"strings"
	"testing"

	"alchidocs/internal/tableau"
)

const simple = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
const lattice = "10 10 200 80 re 110 10 m 110 90 l 10 50 m 210 50 l S "

func stream(body string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(body), body)
}

func buildPages(font string, extra []string, catalog, parent, resources, pageAttrs string, pages ...string) []byte {
	var kids strings.Builder
	objects := append([]string{"<< /Type /Catalog /Pages 2 0 R " + catalog + " >>", "", font}, extra...)
	for _, s := range pages {
		n := len(objects) + 1
		fmt.Fprintf(&kids, "%d 0 R ", n)
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R %s >>", n+1, pageAttrs), stream(s))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] /MediaBox [0 0 300 300] "+parent+" /Resources << "+resources+" /Font << /F 3 0 R >> >> >>", len(pages), kids.String())
	var b bytes.Buffer
	b.WriteString("%PDF-1.6\n")
	var offsets []int
	for i, o := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, n := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return b.Bytes()
}

func pdf(s ...string) []byte       { return buildPages(simple, nil, "", "", "", "", s...) }
func at(x, y int, s string) string { return fmt.Sprintf("BT /F 10 Tf %d %d Td (%s) Tj ET ", x, y, s) }

func convert(t testing.TB, b []byte) (Result, string) {
	t.Helper()
	r, e := Convert(t.Context(), b, Options{})
	if e != nil {
		t.Fatal(e)
	}
	doc := parts(t, r.DOCX)["word/document.xml"]
	compareODT(t, b, r, doc)
	return r, doc
}
func has(t testing.TB, doc string, parts ...string) {
	t.Helper()
	for _, s := range parts {
		if !strings.Contains(doc, s) {
			t.Errorf("absent %q", s)
		}
	}
}
func TestSections(t *testing.T) {
	var pages []string
	for i := 1; i <= 36; i++ {
		var body strings.Builder
		for j := 1; j <= 40; j++ {
			fmt.Fprintf(&body, "BT /F 5 Tf 10 %d Td (Stock %d / %d) Tj ET ", 296-j*7, i, j)
		}
		pages = append(pages, body.String())
	}
	b := pdf(pages...)
	r, doc := convert(t, b)
	if r.Pages != 36 || r.Lines != 1440 || len(r.Issues) > 0 || strings.Count(doc, "<w:sectPr>") != 36 {
		t.Fatal(r.Pages, r.Lines, r.Issues)
	}
	has(t, doc, "Stock 36 / 40")
	verify(t, b, r)
	again, _ := convert(t, b)
	if !reflect.DeepEqual(r, again) {
		t.Fatal("sortie variable")
	}
	sub, e := Convert(t.Context(), b, Options{Pages: []int{1, 36}})
	if e != nil || sub.Pages != 2 || sub.Lines != 80 {
		t.Fatal(e)
	}
	_, doc = convert(t, buildPages(simple, nil, "", "", "", "/CropBox [10 10 260 210]", at(40, 100, "Atelier")))
	has(t, doc, `<w:pgSz w:w="5000" w:h="4000" w:orient="landscape"`, `w:left="600"`)
}

func TestParagraphes(t *testing.T) {
	b := pdf(at(20, 250, "Releves de temperature") + at(20, 238, "Bibliotheque") + at(20, 210, "Releves de temperature") + at(20, 198, "A 12") + at(20, 165, "Stock") + at(230, 165, "16"))
	r, doc := convert(t, b)
	has(t, doc, `<w:tab w:val="left" w:pos="4600"/>`, "<w:tab/>", "<w:br/>", "Times New Roman")
	verify(t, b, r)
	n := strings.Count(doc, "<w:br/>")
	if r.Lines != 5 || n != 2 {
		t.Fatal(r.Lines, n)
	}
	b = pdf("BT /F 10 Tf 50 Tz 20 250 Td (Atelier) Tj ET")
	r, doc = convert(t, b)
	has(t, doc, `<w:sz w:val="17"/>`, `<w:w w:val="`)
	verify(t, b, r)
}
func TestColonnes(t *testing.T) {
	b := pdf(at(20, 260, "Atelier nord") + at(160, 260, "Entretien sud") + at(20, 248, "Stock initial") + at(160, 248, "Stock final"))
	r, doc := convert(t, b)
	if r.Lines != 4 || strings.Index(doc, "Stock initial") > strings.Index(doc, "Entretien sud") {
		t.Fatal("ordre des colonnes")
	}
	has(t, doc, "<w:framePr", `w:x="3200"`)
	verify(t, b, r)
}

func TestTableaux(t *testing.T) {
	body := lattice + at(20, 75, "Section") + at(20, 63, "jeunesse") + at(130, 75, "Livres") + at(20, 30, "Stock") + at(130, 30, "17")
	b := pdf(body, strings.Replace(body, "110 90", "110 50", 1))
	r, doc := convert(t, b)
	if strings.Count(doc, "<w:tbl>") != 2 || len(r.Issues) != 0 {
		t.Fatal(r.Issues)
	}
	has(t, doc, `<w:gridCol w:w="2000"/>`, `<w:trHeight w:val="790" w:hRule="exact"/>`, `<w:gridSpan w:val="2"/>`, "<w:tblBorders>")
	verify(t, b, r)
	r, doc = convert(t, pdf(lattice+at(107, 30, "37")))
	if strings.Contains(doc, "<w:tbl>") || len(r.Issues) != 0 {
		t.Fatal(r.Issues)
	}
	has(t, doc, "37", "<a:lnTo>")
}

func TestEncre(t *testing.T) {
	for _, font := range []string{strings.Replace(simple, "Helvetica", "Helvetica-BoldOblique", 1), strings.Replace(simple, "/Encoding", "/FontDescriptor << /Flags 64 /FontWeight 700 >> /Encoding", 1)} {
		b := buildPages(font, nil, "", "", "", "", "0 g 10 200 200 50 re f 1 g "+at(20, 220, "Entretien & stock")+at(20, 150, "Invisible")+" 0 0 1 rg "+at(20, 110, "Releve")+" BT /F 10 Tf 3 Tr 20 70 Td (Masque) Tj ET")
		r, doc := convert(t, b)
		if strings.Contains(doc, "Invisible") || strings.Contains(doc, "Masque") || r.Lines != 2 {
			t.Fatal(r.Lines)
		}
		has(t, doc, "<w:b/>", "<w:i/>", "FFFFFF", "0000FF", `<a:srgbClr val="000000"`, "Entretien &amp; stock")
		verify(t, b, r)
	}
}
func TestAlertes(t *testing.T) {
	b := buildPages(simple, nil, "/Outlines << /First << /Title (Stock) >> >>", "", "", "/Annots [<< /Subtype /Link >> << /Subtype /Link >> << /Subtype /Text >> << /Subtype /Widget >>]", at(20, 230, "Stock")+at(20, 200, "4\201\2018")+" 0 0 m 10 30 20 60 40 90 c S")
	r, doc := convert(t, b)
	has(t, doc, "4□□8")
	if len(r.Issues) != 6 {
		t.Fatal(r.Issues)
	}
	has(t, fmt.Sprint(r.Issues), "ligne 2", "signets", "champs", "liens", "notes", "dessin non repris")
	b = pdf("q 10 10 14 40 re W n " + at(20, 30, "7") + "Q " + at(130, 70, "5") + at(130, 70, "3"))
	r, doc = convert(t, b)
	has(t, doc, ">7<", ">5<", ">3<")
	has(t, fmt.Sprint(r.Issues), "découpe", "superposés")
}

func TestImages(t *testing.T) {
	var jpg bytes.Buffer
	if e := jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 2, 2)), nil); e != nil {
		t.Fatal(e)
	}
	img := strings.Replace(stream(jpg.String()), "<<", "<< /Type /XObject /Subtype /Image /ColorSpace /DeviceGray /Width 2 /Height 2 /BitsPerComponent 8 /Filter /DCTDecode", 1)
	pic := "q 60 0 0 50 20 90 cm /I Do Q "
	text := at(30, 100, "Plan")
	b := buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", pic+text, text+pic, "q 300 0 0 300 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /RGB ID \xff\x00\x00 EI Q")
	r, doc := convert(t, b)
	if r.Lines != 2 || len(r.Issues) == 0 {
		t.Fatal(r.Issues)
	}
	has(t, fmt.Sprint(r.Issues), "scannée")
	has(t, doc, `behindDoc="true"`, `behindDoc="false"`, "<wp:posOffset>254000</wp:posOffset>", "<w:framePr")
	files := parts(t, r.DOCX)
	if files["word/media/image1.jpg"] != jpg.String() {
		t.Fatal("JPEG modifié")
	}
	if _, e := png.Decode(strings.NewReader(files["word/media/image3.png"])); e != nil {
		t.Fatal(e)
	}
}

func TestErreurs(t *testing.T) {
	if ErrPages != tableau.ErrPages || ErrUnreadable != tableau.ErrUnreadable || ErrEncrypted != tableau.ErrEncrypted || ErrTooBig != tableau.ErrTooBig {
		t.Fatal("erreurs différentes")
	}
	for _, tt := range []struct {
		b     []byte
		pages []int
		err   error
	}{
		{nil, nil, ErrUnreadable}, {pdf(""), []int{1, 1}, ErrPages}, {pdf(""), []int{2}, ErrPages},
		{[]byte("%PDF-1.6 /Encrypt "), nil, ErrEncrypted}, {pdf(""), make([]int, 201), ErrTooBig},
		{pdf(at(30, 80, "Stock"), strings.Repeat("q ", 257)), nil, ErrTooBig},
	} {
		for _, convert := range []func(context.Context, []byte, Options) (Result, error){Convert, ConvertODT} {
			r, e := convert(t.Context(), tt.b, Options{tt.pages})
			if !errors.Is(e, tt.err) || !reflect.DeepEqual(r, Result{}) {
				t.Fatal(e, tt.err)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := ConvertODT(ctx, pdf(""), Options{}); e != context.Canceled {
		t.Fatal(e)
	}
	if _, e := Convert(ctx, pdf(""), Options{}); e != context.Canceled {
		t.Fatal(e)
	}
}

func FuzzConvert(f *testing.F) {
	f.Add([]byte("20 20 m 40 60 60 50 v 40 20 20 20 y h B"))
	f.Add([]byte("10 10 m 90 10 l 40 80 l h W n 30 30 8 8 re f"))
	f.Add([]byte("BT /F 10 Tf 0 1 -1 0 50 50 Tm (Stock) Tj ET"))
	f.Add([]byte(lattice + at(25, 70, "Stock")))
	f.Add([]byte(".8 g 10 50 200 40 re f 0 g .5 w " + lattice + "110.25 90 m 110.25 50 l S " + at(25, 70, "Stock")))
	f.Add([]byte("10 30 m 40 30 l S 70 30 m 40 30 l S 60 30 m 80 30 l S"))
	f.Add([]byte("BT /F 10 Tf 20 220 Td <8141> Tj ET"))
	f.Add([]byte("q 10 0 0 10 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q"))
	f.Add([]byte("q BI /W 8 /H 1 /BPC 1 /CS /G /F /CCF ID x EI x\xff EI Q " + at(20, 120, "Stock")))
	f.Add([]byte("110 60 m 110 80 l S BT /F 10 Tf 98.08 70 Td (10) Tj 12.72 0 Td (20) Tj ET"))
	f.Add([]byte("BT /F 10 Tf 20 240 Td (m) Tj /F 6 Tf 8.33 4 Td (2) Tj ET"))
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 4096 {
			return
		}
		r, e := Convert(t.Context(), pdf(string(body)), Options{})
		if e == nil {
			parts(t, r.DOCX)
		} else if r.DOCX != nil {
			t.Fatal("document partiel")
		}
	})
}

func TestGrisEtTransparence(t *testing.T) {
	base := func(data, attrs string) string {
		return strings.Replace(stream(data), "<<", "<< /Type /XObject /Subtype /Image /ColorSpace /DeviceGray /Width 2 /Height 1 /BitsPerComponent "+attrs, 1)
	}
	b := buildPages(simple, []string{base("\x80", "1 /SMask 5 0 R"), base("\xff\x80", "8")}, "", "", "/XObject << /I 4 0 R >>", "", at(20, 200, "Atelier")+"q 40 0 0 20 60 60 cm /I Do Q")
	r, _ := convert(t, b)
	pic, e := png.Decode(strings.NewReader(parts(t, r.DOCX)["word/media/image1.png"]))
	if e != nil || len(r.Issues) > 0 {
		t.Fatal(e, r.Issues)
	}
	gray, _, _, _ := pic.At(0, 0).RGBA()
	dark, _, _, alpha := pic.At(1, 0).RGBA()
	if gray != 65535 || dark != 0 || alpha != 32896 {
		t.Fatal(gray, dark, alpha)
	}
}

func TestTraits(t *testing.T) {
	r, doc := convert(t, pdf("10 10 200 80 re S "+at(15, 35, "Releve  16")))
	if len(r.Issues) != 0 {
		t.Fatal(r.Issues)
	}
	has(t, doc, `<wp:extent cx="2540000" cy="1"/>`, `<wp:extent cx="1" cy="1016000"/>`, `<wp:posOffset>2667000</wp:posOffset>`, "Releve  16")
}

func TestPoliceRefusee(t *testing.T) {
	b := buildPages("<< /Type /Font /Subtype /Type3 >>", nil, "", "", "", "", at(20, 220, "AB"))
	r, doc := convert(t, b)
	has(t, doc, "□□")
	has(t, fmt.Sprint(r.Issues), "ligne 1", "Type3")
}
