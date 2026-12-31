// SPDX-License-Identifier: MIT-0
// Generates only geometric synthetic fixtures; does not read or copy existing images.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"github.com/gen2brain/h265/heic"
	"github.com/hhrutter/tiff"
	"golang.org/x/image/bmp"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func pattern(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			g := uint8(20 + 205*x/w)
			c := color.RGBA{g, g, g, 255}
			if x < w/3 && y < h/3 {
				c = color.RGBA{220, 30, 30, 255}
			}
			if x > w*2/3 && y > h*2/3 {
				c = color.RGBA{20, 35, 230, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}
func rotate(m image.Image) *image.RGBA {
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	r := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r.Set(h-1-y, x, m.At(x, y))
		}
	}
	return r
}
func gray() image.Image {
	m := image.NewGray(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			v := uint8(20 + 206*x/800)
			if x < 270 && y < 200 {
				v = 87
			}
			if x > 530 && y > 400 {
				v = 52
			}
			m.SetGray(x, y, color.Gray{v})
		}
	}
	return m
}
func out(dir, name string, fn func(io.Writer) error) {
	f, e := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	must(e)
	must(fn(f))
	must(f.Close())
	fmt.Println(name)
}
func write(dir, name string, b []byte) {
	out(dir, name, func(w io.Writer) error { _, e := w.Write(b); return e })
}
func orientationJPEG(m image.Image) []byte {
	var b bytes.Buffer
	must(jpeg.Encode(&b, m, &jpeg.Options{Quality: 90}))
	var ex bytes.Buffer
	ex.WriteString("Exif\x00\x00MM\x00*\x00\x00\x00\x08")
	must(binary.Write(&ex, binary.BigEndian, uint16(1)))
	must(binary.Write(&ex, binary.BigEndian, uint16(0x0112)))
	must(binary.Write(&ex, binary.BigEndian, uint16(3)))
	must(binary.Write(&ex, binary.BigEndian, uint32(1)))
	must(binary.Write(&ex, binary.BigEndian, uint16(6)))
	must(binary.Write(&ex, binary.BigEndian, uint16(0)))
	must(binary.Write(&ex, binary.BigEndian, uint32(0)))
	seg := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(ex.Len()+2))
	return bytes.Join([][]byte{b.Bytes()[:2], seg, ex.Bytes(), b.Bytes()[2:]}, nil)
}
func main() {
	dir := flag.String("out", "testdata", "new output directory")
	ffmpeg := flag.String("ffmpeg", "ffmpeg", "local ffmpeg executable with libwebp, not distributed")
	flag.Parse()
	must(os.Mkdir(*dir, 0700))
	for _, v := range []struct {
		name string
		w, h int
	}{{"photo.jpg", 3000, 2000}, {"petit.jpg", 800, 600}, {"geant.jpg", 3200, 2400}} {
		m := pattern(v.w, v.h)
		out(*dir, v.name, func(w io.Writer) error { return jpeg.Encode(w, m, &jpeg.Options{Quality: 90}) })
	}
	write(*dir, "tourne.jpg", orientationJPEG(pattern(800, 600)))
	var b bytes.Buffer
	must(png.Encode(&b, pattern(1000, 1400)))
	write(*dir, "scan.png", b.Bytes())
	write(*dir, "png-deguise.jpg", b.Bytes())
	m := pattern(400, 300)
	out(*dir, "image.bmp", func(w io.Writer) error { return bmp.Encode(w, m) })
	out(*dir, "image.gif", func(w io.Writer) error { return gif.Encode(w, m, nil) })
	cmd := exec.Command(*ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-n", "-i", filepath.Join(*dir, "image.bmp"), "-map_metadata", "-1", "-frames:v", "1", "-threads", "1", "-c:v", "libwebp", "-lossless", "1", filepath.Join(*dir, "image.webp"))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	must(cmd.Run())
	for _, v := range []struct {
		name string
		m    image.Image
	}{{"iphone.heic", pattern(800, 600)}, {"iphone-debout.heic", rotate(pattern(800, 600))}, {"gris.heic", gray()}} {
		out(*dir, v.name, func(w io.Writer) error { return heic.Encode(w, v.m, heic.EncodeOptions{Quality: 60}) })
	}
	h, e := os.ReadFile(filepath.Join(*dir, "iphone.heic"))
	must(e)
	write(*dir, "heic-deguise.jpg", h)
	var tiled bytes.Buffer
	must(heic.Encode(&tiled, image.NewGray16(image.Rect(0, 0, 4032, 3024)), heic.EncodeOptions{Quality: 30, BitDepth: 10, Tile: 1024}))
	// Keep metadata only, deliberately omit media bytes for the memory guard test.
	media := bytes.Index(tiled.Bytes(), []byte("mdat"))
	if media < 8 {
		panic("synthetic HEIC mdat not found")
	}
	write(*dir, "tuiles-10bits-debut.heic", tiled.Bytes()[:media+4])
	out(*dir, "trois-pages.tiff", func(w io.Writer) error {
		return tiff.EncodeAll(w, []image.Image{pattern(100, 100), pattern(200, 100), pattern(100, 200)}, nil)
	})
	write(*dir, "casse.jpg", []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10})
	write(*dir, "vide.jpg", nil)
}
