package pdfout

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/jpeg"
	"os"
	"slices"
	"testing"

	"alchidocs/internal/imgload"
)

// segment rend un segment de JPEG : marqueur, taille, contenu.
func segment(marker byte, content string) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(2+len(content))), content...)
}

// Ce qu'un appareil cache dans un JPEG (lieu, propriétaire, miniature) et ce qui suit la
// fin de l'image n'arrivent pas dans le PDF, même quand la photo est reprise telle quelle.
func TestBuildSansDonneesCachees(t *testing.T) {
	photo, err := os.ReadFile("../../testdata/petit.jpg")
	if err != nil {
		t.Fatal(err)
	}
	tagged := slices.Concat(photo[:2],
		segment(0xE0, "JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x01\x01"+"VIG"), // miniature d'un point
		segment(0xE1, "Exif\x00\x00II*\x00 LIEU APPAREIL PROPRIETAIRE"),
		segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00 AUTEUR XMP"),
		segment(0xED, "Photoshop 3.0\x00 AUTEUR IPTC"),
		segment(0xFE, "COMMENTAIRE"),
		photo[2:], []byte("APRES LA FIN"))
	for _, q := range []imgload.Quality{imgload.Light, imgload.Original} {
		pages, err := imgload.Load(bytes.Clone(tagged), q)
		if err != nil {
			t.Fatal(err)
		}
		pdf, n := build(t, Source{Pages: pages})
		if n != 1 {
			t.Errorf("%d pages", n)
		}
		for _, secret := range []string{"VIG", "PROPRIETAIRE", "XMP", "IPTC", "COMMENTAIRE", "APRES LA FIN"} {
			if bytes.Contains(pdf, []byte(secret)) {
				t.Errorf("qualité %d : le PDF contient %q", q, secret)
			}
		}
		if !bytes.Contains(pdf, photo[len(photo)/2:]) {
			t.Errorf("qualité %d : l'image a été réencodée", q)
		}
	}
}

// Un JPEG fabriqué que Go lit, en sautant « FF 00 », mais que le nettoyage découperait
// autrement : il croirait voir la fin de l'image au dixième octet. Il donne toujours sa page.
func TestBuildJPEGIndecoupable(t *testing.T) {
	photo, err := os.ReadFile("../../testdata/petit.jpg")
	if err != nil {
		t.Fatal(err)
	}
	hostile := slices.Concat(photo[:2], []byte{0xFF, 0x00, 0x00, 0x04, 0xFF, 0xE1, 0xFF, 0xD9}, make([]byte, 0xFFD9-2), photo[2:])
	pages, err := imgload.Load(hostile, imgload.Light)
	if err != nil {
		t.Fatal(err)
	}
	pdf, _ := build(t, Source{Pages: pages})
	checkPages(t, pdf, [][2]float64{paysage})
}

// Un JPEG enregistré en rouge, vert et bleu, que pdfcpu ne sait pas placer tel quel, est
// réencodé avec les mêmes couleurs.
func TestBuildJPEGEnRVB(t *testing.T) {
	data, err := os.ReadFile("../../testdata/petit.jpg")
	if err != nil {
		t.Fatal(err)
	}
	// Sans son en-tête JFIF, et avec des composantes nommées R, G et B.
	frame, scan := bytes.Index(data, []byte{0xFF, 0xC0}), bytes.Index(data, []byte{0xFF, 0xDA})
	for i, letter := range []byte("RGB") {
		data[frame+10+3*i], data[scan+5+2*i] = letter, letter
	}
	data = append(data[:2], data[2+18:]...)
	want, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if want.ColorModel() != color.RGBAModel {
		t.Fatal("ce JPEG n'est pas en RVB")
	}
	pages, err := imgload.Load(bytes.Clone(data), imgload.Original)
	if err != nil {
		t.Fatal(err)
	}
	if _, n := build(t, Source{Pages: pages}); n != 1 {
		t.Errorf("%d pages", n)
	}
	got, err := jpeg.Decode(bytes.NewReader(pages[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	r1, g1, b1, _ := want.At(150, 90).RGBA()
	r2, g2, b2, _ := got.At(150, 90).RGBA()
	for _, d := range []int{int(r1>>8) - int(r2>>8), int(g1>>8) - int(g2>>8), int(b1>>8) - int(b2>>8)} {
		if d < -8 || d > 8 {
			t.Errorf("(%d %d %d) est devenu (%d %d %d)", r1>>8, g1>>8, b1>>8, r2>>8, g2>>8, b2>>8)
			break
		}
	}
}
