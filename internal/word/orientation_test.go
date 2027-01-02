package word

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"runtime"
	"strings"
	"testing"
)

func TestPlansTournes(t *testing.T) {
	const pic = "q 80 0 0 80 10 70 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q "
	for _, m := range []string{"0 1 -1 0", "0 -1 1 0", "-1 0 0 -1"} {
		text := "BT /F 10 Tf " + m + " 50 110 Tm (17) Tj ET "
		b := pdf(text+pic, pic+text)
		_, f := slides(t, b)
		for i := 1; i <= 2; i++ {
			s := f[fmt.Sprintf("ppt/slides/slide%d.xml", i)]
			has(t, s, ">17<", "<p:pic>")
			if (strings.Index(s, ">17<") < strings.Index(s, "<p:pic>")) != (i == 1) {
				t.Errorf("PPTX : ordre inversé, %s page %d", m, i)
			}
		}
		r, err := Convert(t.Context(), b, Options{})
		if err != nil {
			t.Fatal(err)
		}
		d := parts(t, r.DOCX)["word/document.xml"]
		if strings.Count(d, `behindDoc="false"`) != 3 {
			t.Errorf("DOCX : photo de couverture en arrière-plan, %s", m)
		}
		o := xmlParts(t, compareODT(t, b, r, d))["content.xml"]
		has(t, o, `draw:z-index="80003"`, `draw:z-index="3"`)
	}
}

func TestImageIntercalee(t *testing.T) {
	b := pdf("BT /F 10 Tf 0 1 -1 0 50 110 Tm (17) Tj ET q 80 0 0 80 10 70 cm BI /W 1 /H 1 /BPC 8 /CS /G ID x EI Q " + at(25, 100, "Stock"))
	r, _ := slides(t, b)
	has(t, fmt.Sprint(r.Issues), "ordre des superpositions incertain")
}

func TestScanJPEGPageTournee(t *testing.T) {
	im := image.NewGray(image.Rect(0, 0, 2, 1))
	im.Pix[1] = 255
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	img := raster("/Filter /DCTDecode /ColorSpace /DeviceGray /BitsPerComponent 8", b.String())
	data := buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "/Rotate 90 /MediaBox [0 0 300 150]", "q 300 0 0 150 0 0 cm /I Do Q")
	_, f := slides(t, data)
	has(t, f[firstSlide], `cx="1905000" cy="3810000"`)
	got, err := png.Decode(strings.NewReader(f["ppt/media/image1.png"]))
	if err != nil || got.Bounds().Size() != image.Pt(1, 2) {
		t.Fatal("scan tourné absent", err)
	}
	top, _, _, _ := got.At(0, 0).RGBA()
	bottom, _, _, _ := got.At(0, 1).RGBA()
	if top >= bottom {
		t.Fatal("sens inversé")
	}
}

func TestSecoursScan(t *testing.T) {
	old := openScans
	t.Cleanup(func() { openScans = old })
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for _, filter := range []string{"CCITTFaxDecode", "JBIG2Decode", "JPXDecode"} {
		img := raster("/Filter /"+filter+" /ColorSpace /DeviceGray /BitsPerComponent 1", "x")
		const scan = "q 300 0 0 300 0 0 cm /I Do Q "
		b := buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", scan+at(30, 40, "Temperature 18"), scan, scan+"BT /F 10 Tf 3 Tr 20 20 Td (Stock) Tj ET", "q 40 0 0 20 0 0 cm /I Do Q", scan)
		var calls []int
		openScans = func(ctx context.Context, pdf []byte) (func(int) []byte, func()) {
			if !bytes.Equal(b, pdf) {
				t.Fatal("demande de secours")
			}
			return func(n int) []byte {
				calls = append(calls, n)
				if n == 5 {
					return nil
				}
				return pngData.Bytes()
			}, func() {}
		}
		r, f := slides(t, b)
		has(t, f[firstSlide], "Temperature 18")
		if runtime.GOOS == "windows" {
			if fmt.Sprint(calls) != "[2 5]" {
				t.Fatal(filter, calls)
			}
			has(t, f["ppt/slides/slide2.xml"], "<p:pic>")
			has(t, fmt.Sprint(r.Issues), "200 ppp")
		} else if len(calls) != 0 {
			t.Fatal(calls)
		}
		has(t, fmt.Sprint(r.Issues), "5 image non reprise")
	}
}

// Un scan qui déborde de la page ou penché d'un degré ne doit pas donner une page vide.
func TestSecoursImageRefusee(t *testing.T) {
	old := openScans
	t.Cleanup(func() { openScans = old })
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	img := raster("/ColorSpace /DeviceGray /BitsPerComponent 8", "x")
	for name, scan := range map[string]string{
		"débord": "q 400 0 0 400 -50 -50 cm /I Do Q",
		"penché": "q 299 5 -5 299 3 0 cm /I Do Q",
	} {
		b := buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "", scan, scan+" "+at(30, 40, "Stock 18"))
		var calls []int
		openScans = func(context.Context, []byte) (func(int) []byte, func()) {
			return func(n int) []byte {
				calls = append(calls, n)
				return pngData.Bytes()
			}, func() {}
		}
		r, f := slides(t, b)
		want := "[1]"
		if runtime.GOOS != "windows" {
			want = "[]"
		} else {
			has(t, f[firstSlide], "<p:pic>")
		}
		if fmt.Sprint(calls) != want {
			t.Fatal(name, calls)
		}
		has(t, fmt.Sprint(r.Issues), "2 image non reprise")
		has(t, f["ppt/slides/slide2.xml"], "Stock 18")
	}
}

func TestImagesOrthogonales(t *testing.T) {
	for _, tc := range []struct {
		m, pixels string
		width     int
	}{
		{"60 0 0 40 0 0", "123456", 3},
		{"0 -60 40 0 0 60", "415263", 2},
		{"-60 0 0 -40 60 40", "654321", 3},
		{"0 60 -40 0 40 0", "362514", 2},
		{"-60 0 0 40 60 0", "321654", 3},
		{"60 0 0 -40 0 40", "456123", 3},
		{"0 -60 -40 0 40 60", "142536", 2},
		{"0 60 40 0 0 0", "635241", 2},
	} {
		t.Run(tc.pixels, func(t *testing.T) {
			b := pdf("q " + tc.m + " cm BI /W 3 /H 2 /CS /G /BPC 8 ID 123456 EI Q")
			r, err := Convert(t.Context(), b, Options{})
			if err != nil {
				t.Fatal(err)
			}
			d := parts(t, r.DOCX)["word/document.xml"]
			_, f := slides(t, b)
			o := xmlParts(t, compareODT(t, b, r, d))
			for name, data := range map[string]string{"DOCX": parts(t, r.DOCX)["word/media/image1.png"], "ODT": o["Pictures/image1.png"], "PPTX": f["ppt/media/image1.png"]} {
				im, e := png.Decode(strings.NewReader(data))
				if e != nil {
					t.Errorf("%s : image absente", name)
					continue
				}
				var got []byte
				for y := range im.Bounds().Dy() {
					for x := range im.Bounds().Dx() {
						v, _, _, _ := im.At(x, y).RGBA()
						got = append(got, byte(v>>8))
					}
				}
				if im.Bounds().Dx() != tc.width || string(got) != tc.pixels {
					t.Errorf("%s : %v %s", name, im.Bounds(), got)
				}
			}
		})
	}
}

func TestPPTXHauteurGroupee(t *testing.T) {
	for _, h := range []int{34, 35} {
		grid := fmt.Sprintf("10 10 200 74 re 110 10 m 110 84 l 10 %d m 210 %d l S ", 84-h, 84-h)
		_, f := slides(t, pdf(grid+"BT /F 12 Tf 20 70 Td (Stock) Tj 0 -17 Td (Stock) Tj ET "+at(120, 65, "12")+at(20, 30, "Lot")+at(120, 30, "17")))
		s := f[firstSlide]
		if strings.Contains(s, "<a:tbl>") != (h == 35) {
			t.Errorf("grille de %d points, besoin de 34,4", h)
		}
		if strings.Count(s, ">Stock<") != 2 {
			t.Fatal("ligne perdue")
		}
		if h == 35 {
			has(t, s, `marT="5080"`, `<a:spcPts val="1700"/>`)
		} else {
			has(t, s, "<a:custGeom>")
		}
	}
}

func TestFondBlancConserve(t *testing.T) {
	b := pdf("1 g 0 0 300 300 re f")
	r, f := slides(t, b)
	has(t, f[firstSlide], "<p:sp>", "FFFFFF")
	if fmt.Sprint(r.BackgroundOnly) != "[1]" {
		t.Fatal(r.BackgroundOnly)
	}
	d, err := Convert(t.Context(), b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc := parts(t, d.DOCX)["word/document.xml"]
	has(t, doc, "<w:drawing>", "FFFFFF")
	odt := xmlParts(t, compareODT(t, b, d, doc))
	has(t, odt["content.xml"], "<draw:rect")
}
