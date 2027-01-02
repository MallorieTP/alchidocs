package tableau

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestPolices(t *testing.T) {
	for _, tt := range []struct{ font, hex, want string }{
		{simple, "418042", "A€B"},
		{"<< /Type /Font /Subtype /TrueType /BaseFont /Courier /Encoding /MacRomanEncoding >>", "418e42", "AéB"},
		{"<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding /StandardEncoding >>", "413142", "A1B"},
		{"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding << /Differences [65 /eacute /one /uni0043] >> /FirstChar 65 /LastChar 67 /Widths [600 500 600] >>", "414243", "é1C"},
	} {
		b := makePDF(tt.font, nil, lattice+"BT /F 10 Tf 15 30 Td <"+tt.hex+"> Tj ET")
		check(t, one(t, b), "|", tt.want+"|")
	}
}

func TestCMaps(t *testing.T) {
	const head = "<< /Type /Font /Subtype /Type0 /DescendantFonts [<< /DW 500 /W [1 [400 500] 3 4 600] >>] /ToUnicode 4 0 R /Encoding "
	for n := 1; n <= 4; n++ {
		hex := func(i int) string { return fmt.Sprintf("%0*X", 2*n, i) }
		codes := "1 begincodespacerange <" + hex(1) + "> <" + hex(8) + "> endcodespacerange\n"
		uni := codes + "1 beginbfchar <" + hex(1) + "> <00C9> endbfchar\n2 beginbfrange <" + hex(2) + "> <" + hex(3) + "> <0031> <" + hex(4) + "> <" + hex(5) + "> [<0041> <0042>] endbfrange"
		enc := codes + "1 begincidrange <" + hex(1) + "> <" + hex(5) + "> 1 endcidrange"
		body := lattice + "BT /F 10 Tf 15 30 Td <" + hex(1) + hex(2) + hex(3) + hex(4) + hex(5) + "> Tj ET"
		check(t, one(t, makePDF(head+"5 0 R >>", []string{stream(uni), stream(enc)}, body)), "|", "É12AB|")
		if n == 2 {
			check(t, one(t, makePDF(head+"/Identity-H >>", []string{stream(uni)}, body)), "|", "É12AB|")
			bad := read(t, makePDF(head+"/Identity-H >>", []string{stream(uni)}, strings.Replace(body, "0005", "0006", 1)))
			if len(bad.Tables) > 0 || len(bad.Issues) != 1 || bad.Issues[0].Reason != uncertain {
				t.Fatal(bad)
			}
		}
	}
}

func TestMetric(t *testing.T) {
	// À 100, les deux 'i' tiennent avec Helvetica, pas avec Courier.
	check(t, one(t, pdf(lattice+at(100, 30, "ii"))), "|", "ii|")
	r := read(t, makePDF(strings.Replace(simple, "Helvetica", "Courier", 1), nil, lattice+at(100, 30, "ii")))
	if len(r.Tables) != 0 || len(r.Issues) != 1 {
		t.Fatal(r)
	}
}

func TestFormsLayers(t *testing.T) {
	form := func(s string) string {
		return strings.Replace(stream(s), "<<", "<< /Type /XObject /Subtype /Form /BBox [0 0 220 100] /Matrix [1 0 0 1 10 5]", 1)
	}
	body := "/OC /Off BDC " + at(25, 35, "9") + "EMC /X Do"
	check(t, one(t, customPDF(form(lattice+at(15, 30, "6")), body)), "|", "6|")
	if _, e := Extract(context.Background(), customPDF(form("/X Do"), "/X Do"), Options{}); !errors.Is(e, ErrTooBig) {
		t.Fatal(e)
	}
	img := strings.Replace(stream("x"), "<<", "<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8", 1)
	r := read(t, customPDF(img, "q 300 0 0 300 0 0 cm /X Do Q"))
	if len(r.Issues) != 1 || r.Issues[0].Reason != scan {
		t.Fatal(r)
	}
}

func customPDF(x, body string) []byte {
	return build(simple, []string{x, "<< /Type /OCG /Name (Repere) >>"}, "/OCProperties << /OCGs [5 0 R] /D << /OFF [5 0 R] >> >>", "/Rotate 90 /CropBox [0 0 300 300]", "/XObject << /X 4 0 R >> /Properties << /Off 5 0 R >>", body)
}

func TestCrop(t *testing.T) {
	b := build(simple, nil, "", "/CropBox [10 10 210 90] /Rotate 270", "", lattice+at(15, 30, "4")+"q 1 0 0 1 0 100 cm "+lattice+at(15, 30, "5")+"Q")
	check(t, one(t, b), "|", "4|")
}
