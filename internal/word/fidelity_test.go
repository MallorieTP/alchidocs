package word

import (
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestPlans(t *testing.T) {
	b := pdf("0 0 1 rg 10 10 60 60 re f 1 0 0 rg 20 30 m 20 45 45 45 45 30 c 45 15 20 15 20 30 c f .5 G 10 30 m 70 30 l S q 10 0 0 10 30 30 cm BI /W 1 /H 1 /CS /G /BPC 8 ID x EI Q")
	_, d := convert(t, b)
	if strings.Contains(d, "w:pict") || strings.Count(d, "<wp:anchor ") != 4 || strings.Count(d, `<mc:Choice Requires="wps">`) < 3 {
		t.Fatal("plans hétérogènes")
	}
	pos := -1
	for _, s := range []string{"0000FF", "FF0000", "808080", "<pic:pic>"} {
		i := strings.Index(d, s)
		if i <= pos {
			t.Fatal("ordre", s)
		}
		pos = i
	}
}

func deflate(s string) string {
	var b bytes.Buffer
	out := zlib.NewWriter(&b)
	out.Write([]byte(s))
	out.Close()
	return b.String()
}

func raster(attrs, data string) string {
	return strings.Replace(stream(data), "<<", "<< /Type /XObject /Subtype /Image /Width 2 /Height 1 "+attrs, 1)
}
func TestFiltres(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 1)), nil); err != nil {
		t.Fatal(err)
	}
	img := raster("/Filter [/FlateDecode /DCTDecode] /ColorSpace [/DeviceRGB] /BitsPerComponent 8", deflate(b.String()))
	r, _ := convert(t, buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", at(20, 200, "Stock")+"q 40 0 0 20 60 60 cm /I Do Q"))
	if len(r.Issues) > 0 || parts(t, r.DOCX)["word/media/image1.jpg"] != b.String() {
		t.Fatal("JPEG absent", r.Issues)
	}
}

func TestPixels(t *testing.T) {
	for _, tc := range []struct {
		name, attrs, data, extra string
		want                     color.NRGBA
	}{
		{"palette", "/ColorSpace [/Indexed /DeviceRGB 1 <FF000000FF00>] /BitsPerComponent 1", "\x40", "", color.NRGBA{0, 255, 0, 255}},
		{"gris", "/ColorSpace [/CalGray << /WhitePoint [1 1 1] >>] /BitsPerComponent 2 /Decode [1 0]", "\x10", "", color.NRGBA{170, 170, 170, 255}},
		{"rgb", "/ColorSpace [/CalRGB << /WhitePoint [1 1 1] >>] /BitsPerComponent 4", "\x00\x0f\x10", "", color.NRGBA{255, 17, 0, 255}},
		{"profil", "/ColorSpace [/ICCBased 5 0 R] /BitsPerComponent 16", "\x00\x00\x80\x00", strings.Replace(stream(""), "<<", "<< /N 1", 1), color.NRGBA{128, 128, 128, 255}},
		{"pochoir", "/ImageMask true /Decode [1 0]", "\x40", "", color.NRGBA{0, 0, 255, 255}},
		{"cle", "/ColorSpace /DeviceGray /BitsPerComponent 8 /Mask [100 101]", "\x00\x64", "", color.NRGBA{}},
		{"masque", "/ColorSpace /DeviceGray /BitsPerComponent 8 /Mask 5 0 R", "\x00\x00", raster("/ImageMask true", "\x40"), color.NRGBA{}},
		{"doux", "/ColorSpace /DeviceCMYK /BitsPerComponent 8 /SMask 5 0 R", "\x00\x00\x00\x00\x00\xff\xff\x00", raster("/ColorSpace /DeviceGray /BitsPerComponent 4 /Decode [1 0]", "\x05"), color.NRGBA{255, 0, 0, 170}},
		{"en ligne", "", "BI /W 2 /H 1 /BPC 2 /CS /G /F /Fl ID " + deflate("\x20") + " EI ", "", color.NRGBA{170, 170, 170, 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "/I Do "
			var extra []string
			if tc.attrs == "" {
				body = tc.data
			} else {
				extra = append(extra, raster(tc.attrs, tc.data))
			}
			if tc.extra != "" {
				extra = append(extra, tc.extra)
			}
			r, _ := convert(t, buildPages(simple, extra, "", "", "/XObject << /I 4 0 R >>", "", at(20, 200, "Releve")+"q 0 0 1 rg 40 0 0 20 60 60 cm "+body+"Q"))
			pic, e := png.Decode(strings.NewReader(parts(t, r.DOCX)["word/media/image1.png"]))
			if e != nil || len(r.Issues) > 0 {
				t.Fatal(e, r.Issues)
			}
			got := color.NRGBAModel.Convert(pic.At(1, 0)).(color.NRGBA)
			if got != tc.want {
				t.Fatal(got, tc.want)
			}
		})
	}
}

func TestCaseSerree(t *testing.T) {
	b := pdf("10 10 200 59 re 110 10 m 110 69 l 10 50 m 210 50 l S BT /F 8 Tf 20 61 Td (Stock) Tj ET BT /F 9 Tf 20 52.3 Td (\\(*=capi.\\)) Tj ET " + at(130, 58, "Livres") + at(20, 30, "Section") + at(130, 30, "17"))
	r, d := convert(t, b)
	var data struct {
		T tableXML `xml:"body>tbl"`
	}
	if e := xml.Unmarshal([]byte(d), &data); e != nil || len(data.T.Rows) != 2 {
		t.Fatal(e, r.Issues)
	}
	row := data.T.Rows[0]
	used := 0
	for _, p := range row.Cells[0].Paras {
		used += p.Space.Before + p.Space.Line
	}
	if used > row.Height.N || len(r.Issues) != 0 {
		t.Fatal(used, row.Height.N, r.Issues)
	}
	has(t, d, "(*=capi.)")
	verify(t, b, r)
}

func TestFilets(t *testing.T) {
	b := pdf(".5 G .12 w " + lattice + at(20, 75, "Section") + at(130, 75, "Livres") + at(20, 30, "Stock") + at(130, 30, "17") + "q 10 150 m 210 150 l 208 151 l 12 151 l h W n 0 150.5 m 230 150.5 l S Q")
	r, d := convert(t, b)
	has(t, d, "<w:tbl>")
	if strings.Count(d, `<a:ln w="1524">`) != 7 || strings.Count(d, `val="808080"`) != 7 || strings.Contains(d, "444444") {
		t.Fatal("filets modifiés", r.Issues)
	}
}

func TestAlertesDocument(t *testing.T) {
	for _, plan := range []string{"", "/Outlines << /Count 0 >>", "/Outlines << /First << /Title (Stock) >> >>"} {
		b := buildPages(simple, nil, plan+" /Dests << /Stock [4 0 R /Fit] >>", "", "", "/Annots [<< /Subtype /Link /Rect [20 20 50 40] /Border [0 0 0] /Dest /Stock >> << /Subtype /Link /Rect [20 20 50 40] /A << /S /GoTo /D /Stock >> >>]", at(20, 30, "Stock"), lattice+at(107, 30, "37"))
		r, d := convert(t, b)
		want := 0
		if strings.Contains(plan, "First") {
			want = 1
		}
		if len(r.Issues) != want+1 || strings.Count(fmt.Sprint(r.Issues), "liens internes") != 1 || strings.Count(fmt.Sprint(r.Issues), "signets") != want {
			t.Error(plan, r.Issues)
		}
		has(t, d, ">37<")
	}
}

// Deux pixels cyan. Chaque bloc JPEG est constant, sans coefficient alternatif.
func TestJPEGCMJN(t *testing.T) {
	segment := func(marker byte, data string) string {
		return string([]byte{255, marker, 0, byte(len(data) + 2)}) + data
	}
	counts := "\x01" + strings.Repeat("\x00", 15)
	jpegData := "\xff\xd8" +
		segment(0xee, "Adobe\x00\x64\x00\x00\x00\x00\x00") +
		segment(0xdb, "\x00"+strings.Repeat("\x08", 64)) +
		segment(0xc0, "\x08\x00\x01\x00\x02\x04C\x11\x00M\x11\x00Y\x11\x00K\x11\x00") +
		segment(0xc4, "\x00"+counts+"\x07\x10"+counts+"\x00") +
		segment(0xda, "\x04C\x00M\x00Y\x00K\x00\x00\x3f\x00") + "\x00\x3f\x9f\xcf\xef\xff\xd9"
	// En CMJN direct, l'absence de marqueur laisse les composantes telles quelles.
	direct := strings.Replace(jpegData, segment(0xee, "Adobe\x00\x64\x00\x00\x00\x00\x00"), "", 1)
	direct = strings.Replace(direct, "\x00\x3f\x9f\xcf\xef", "\x7f\x00\x00\x00\x0f", 1)
	for _, tc := range []struct{ data, decode string }{{jpegData, ""}, {jpegData, " /Decode [1 0 1 0 1 0 1 0]"}, {direct, ""}} {
		decode := tc.decode
		img := raster("/Filter /DCTDecode /ColorSpace /DeviceCMYK /BitsPerComponent 8"+decode, tc.data)
		r, _ := convert(t, buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", at(20, 200, "Atelier")+"q 40 0 0 20 60 60 cm /I Do Q"))
		pic, err := png.Decode(strings.NewReader(parts(t, r.DOCX)["word/media/image1.png"]))
		if err != nil || len(r.Issues) > 0 {
			t.Fatal(err, r.Issues)
		}
		c := color.NRGBAModel.Convert(pic.At(0, 0)).(color.NRGBA)
		// Le bloc direct encode 255,1,1,1 et l'inversé donne 254,0,0,0.
		if c.R > 2 || c.G < 253 || c.B < 253 || c.A != 255 {
			t.Fatal(decode, c)
		}
	}
}

func TestImageIllisible(t *testing.T) {
	for _, attrs := range []string{"/Filter /FlateDecode", "/Decode [0]", "/Mask [1]", "/SMask 4 0 R", "/Filter /DCTDecode"} {
		img := raster("/ColorSpace /DeviceGray /BitsPerComponent 8 "+attrs, "xx")
		r, d := convert(t, buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", at(20, 200, "Stock 14")+"q 40 0 0 20 60 60 cm /I Do Q"))
		has(t, d, "Stock 14")
		if strings.Contains(d, "<pic:pic>") || len(r.Issues) != 1 || r.Issues[0].Reason != "image non reprise" {
			t.Fatal(attrs, r.Issues)
		}
	}
	img := strings.Replace(raster("/ColorSpace /DeviceGray /BitsPerComponent 8", "xx"), "/Width 2", "/Width 32001", 1)
	r, doc := convert(t, buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", "/I Do "+at(20, 200, "Stock 14")))
	has(t, doc, "Stock 14")
	has(t, fmt.Sprint(r.Issues), "budget")
	if strings.Contains(doc, "<pic:pic>") {
		t.Fatal("image hors limite")
	}
}

// L'épaisseur visible est celle de la bande, même si la plume déborde.
func TestBiseauEtOpacite(t *testing.T) {
	for _, paint := range []string{"2 w 0 150.1 m 230 150.1 l S", "0 149 230 2 re f"} {
		b := buildPages(simple, nil, "", "", "/ExtGState << /D << /CA .5 /ca .5 >> >>", "", "q /D gs .6 G .6 g 10 150 m 210 150 l 209 150.2 l 11 150.2 l h W n "+paint+" Q")
		r, d := convert(t, b)
		if len(r.Issues) > 0 {
			t.Fatal(r.Issues)
		}
		has(t, d, `<wp:extent cx="2540000" cy="2540"/>`, `val="999999"><a:alpha val="50000"`, `<a:close/>`)
	}
}
