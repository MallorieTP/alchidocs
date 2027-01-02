package word

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestSecoursGrandJPEG(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 4001, 4000)), nil); err != nil {
		t.Fatal(err)
	}
	img := strings.Replace(raster("/Filter /DCTDecode /ColorSpace /DeviceGray /BitsPerComponent 8", b.String()), "/Width 2 /Height 1", "/Width 4001 /Height 4000", 1)
	const scan = "q 300 0 0 300 0 0 cm /I Do Q "
	data := buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "/Rotate 90", scan, scan+at(30, 40, "Stock 18"))
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	old := openScans
	t.Cleanup(func() { openScans = old })
	var pages []int
	openScans = func(context.Context, []byte) (func(int) []byte, func()) {
		return func(n int) []byte { pages = append(pages, n); return buf.Bytes() }, func() {}
	}
	r, f := slides(t, data)
	if fmt.Sprint(pages) != "[1]" {
		t.Fatal(pages, r.Issues)
	}
	has(t, f[firstSlide], "<p:pic>")
	has(t, fmt.Sprint(r.Issues), "200 ppp", "2 budget individuel")
	for _, issue := range r.Issues {
		if issue.Page == 1 && strings.Contains(issue.Reason, "non reprise") {
			t.Fatal(issue)
		}
	}
}

func TestSecoursLong(t *testing.T) {
	img := raster("/Filter /CCITTFaxDecode /ColorSpace /DeviceGray /BitsPerComponent 1", "x")
	pages := make([]string, 60)
	for i := range pages {
		pages[i] = "q 1080 0 0 1080 0 0 cm /I Do Q"
	}
	data := buildPages(simple, []string{img}, "", "", "/XObject << /I 4 0 R >>", "/MediaBox [0 0 1080 1080]", pages...)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 3000, 3000))); err != nil {
		t.Fatal(err)
	}
	old := openScans
	t.Cleanup(func() { openScans = old })
	sessions, calls := 0, 0
	closed := 0
	openScans = func(context.Context, []byte) (func(int) []byte, func()) {
		sessions++
		return func(n int) []byte {
			calls++
			if calls != n {
				t.Fatal(n, calls)
			}
			return buf.Bytes()
		}, func() { closed++ }
	}
	r, err := ConvertPPTX(t.Context(), data, Options{})
	if err != nil || r.Pages != 60 || len(r.PPTX) == 0 || sessions != 1 || calls != 55 || closed != 1 {
		t.Fatal(err, r.Pages, sessions, calls, closed)
	}
	for n := 56; n <= 60; n++ {
		has(t, fmt.Sprint(r.Issues), fmt.Sprintf("%d budget des images", n))
	}
}
