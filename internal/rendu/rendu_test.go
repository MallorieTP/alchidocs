package rendu

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"runtime"
	"testing"
)

func checkDPI(t *testing.T, data []byte, format string, dpi int) {
	t.Helper()
	be := binary.BigEndian
	if format == "jpeg" {
		if len(data) < 20 || string(data[6:11]) != "JFIF\x00" || data[13] != 1 || int(be.Uint16(data[14:])) != dpi || int(be.Uint16(data[16:])) != dpi {
			t.Fatal("densité JFIF")
		}
		return
	}
	i := bytes.Index(data, []byte("pHYs"))
	want := uint32((dpi*10000 + 127) / 254)
	if i < 0 || len(data) < i+17 || be.Uint32(data[i+4:]) != want || be.Uint32(data[i+8:]) != want || data[i+12] != 1 || be.Uint32(data[i+13:]) != crc32.ChecksumIEEE(data[i:i+13]) {
		t.Fatal("densité PNG")
	}
}

func TestDensite(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 9, 7))); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"png", "jpeg"} {
		raw := bytes.Clone(buf.Bytes())
		for _, dpi := range []int{72, 150, 600} {
			data, err := encode(raw, 9, 7, Options{Format: f, DPI: dpi, Quality: 90})
			if err != nil {
				t.Fatal(err)
			}
			checkDPI(t, data, f, dpi)
			if _, format, err := image.Decode(bytes.NewReader(data)); err != nil || format != f {
				t.Fatal(format, err)
			}
			if f == "png" {
				raw = data
			}
		}
	}
}

func TestReponseDeLaBonnePage(t *testing.T) {
	for _, h := range []response{{Page: 1, Status: 1}, {Page: 2, Status: 1, Size: 1}, {Page: 2, Status: 99}, {Page: 2, Size: maxImage + 1}, {Page: 2}} {
		var b bytes.Buffer
		if err := binary.Write(&b, binary.LittleEndian, h); err != nil {
			t.Fatal(err)
		}
		if _, _, err := receive(&b, 2, "png"); !errors.Is(err, ErrInterrupted) {
			t.Fatal(h, err)
		}
	}
	var b bytes.Buffer
	if err := reply(&b, 3, nil, ErrPixels); err != nil {
		t.Fatal(err)
	}
	if _, problem, err := receive(&b, 3, "png"); err != nil || problem != ErrPixels {
		t.Fatal(problem, err)
	}
}

func TestOptions(t *testing.T) {
	for _, o := range []Options{{DPI: 71}, {DPI: 601}, {Quality: 101}, {Quality: -1}, {Format: "gif"}} {
		if !errors.Is(o.defaults(), ErrOptions) {
			t.Fatal(o)
		}
	}
	if runtime.GOOS != "windows" {
		if _, err := Render(context.Background(), nil, Options{}, nil); !errors.Is(err, ErrUnsupported) {
			t.Fatal(err)
		}
	}
}
