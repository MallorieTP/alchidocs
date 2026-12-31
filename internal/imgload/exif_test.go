package imgload

import (
	"bytes"
	"encoding/binary"
	"image"
	"os"
	"testing"
	"time"
)

// app1 rend un segment EXIF (marqueur, taille, « Exif », bloc TIFF).
func app1(tiff []byte) []byte {
	b := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(2+6+len(tiff)))
	return append(append(b, "Exif\x00\x00"...), tiff...)
}

// ifd rend un bloc TIFF : en-tête, puis une table annonçant count entrées et
// contenant celles qui sont données (étiquette, type, nombre, valeur), puis next.
func ifd(order binary.AppendByteOrder, count uint16, next uint32, entries ...[4]uint16) []byte {
	b := []byte("II")
	if order == binary.AppendByteOrder(binary.BigEndian) {
		b = []byte("MM")
	}
	b = order.AppendUint16(b, 42)
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, count)
	for _, e := range entries {
		b = order.AppendUint16(b, e[0])
		b = order.AppendUint16(b, e[1])
		b = order.AppendUint32(b, uint32(e[2]))
		b = order.AppendUint16(b, e[3])
		b = order.AppendUint16(b, 0)
	}
	return order.AppendUint32(b, next)
}

func TestExifOrientation(t *testing.T) {
	le, be := binary.LittleEndian, binary.BigEndian
	const soi = "\xFF\xD8"
	jpeg := func(segments ...[]byte) []byte {
		return append([]byte(soi), bytes.Join(segments, nil)...)
	}
	good := ifd(le, 1, 0, [4]uint16{0x0112, 3, 1, 6})
	farIFD := bytes.Clone(good)
	le.PutUint32(farIFD[4:], 0xFFFFFFF0)
	badMagic := bytes.Clone(good)
	badMagic[2] = 43
	app0 := []byte{0xFF, 0xE0, 0, 4, 1, 2}
	xmp := append([]byte{0xFF, 0xE1, 0, 9}, "http://"...)
	sos := []byte{0xFF, 0xDA, 0, 2}

	for name, c := range map[string]struct {
		data []byte
		want int
	}{
		"petit-boutiste":         {jpeg(app1(good)), 6},
		"gros-boutiste":          {jpeg(app1(ifd(be, 1, 0, [4]uint16{0x0112, 3, 1, 8}))), 8},
		"deuxième entrée":        {jpeg(app1(ifd(be, 2, 0, [4]uint16{0x010F, 3, 1, 5}, [4]uint16{0x0112, 3, 1, 3}))), 3},
		"après d'autres":         {jpeg(app0, xmp, app1(good)), 6},
		"octets de remplissage":  {jpeg(app0, []byte{0xFF, 0xFF}, app1(good)), 6},
		"table suivante ignorée": {jpeg(app1(ifd(le, 1, 8, [4]uint16{0x0112, 3, 1, 6}))), 6},
		"sans EXIF":              {jpeg(app0, sos), 1},
		"après l'image":          {jpeg(sos, app1(good)), 1},
		"valeur 0":               {jpeg(app1(ifd(le, 1, 0, [4]uint16{0x0112, 3, 1, 0}))), 1},
		"valeur 9":               {jpeg(app1(ifd(le, 1, 0, [4]uint16{0x0112, 3, 1, 9}))), 1},
		"mauvais type":           {jpeg(app1(ifd(le, 1, 0, [4]uint16{0x0112, 2, 1, 6}))), 1},
		"nombre d'entrées":       {jpeg(app1(ifd(le, 0xFFFF, 0, [4]uint16{0x0112, 3, 1, 6}))), 1},
		"adresse hors segment":   {jpeg(app1(farIFD)), 1},
		"en-tête TIFF faux":      {jpeg(app1(badMagic)), 1},
		"bloc vide":              {jpeg(app1(nil)), 1},
		"segment trop long":      {jpeg([]byte{0xFF, 0xE1, 0xFF, 0xFF, 'E', 'x', 'i', 'f', 0, 0}), 1},
		"segment de taille 0":    {jpeg([]byte{0xFF, 0xE1, 0, 0}, app1(good)), 1},
		"en-tête seul":           {[]byte(soi), 1},
		"remplissage sans fin":   {jpeg(bytes.Repeat([]byte{0xFF}, 50)), 1},
	} {
		if got := exifOrientation(c.data); got != c.want {
			t.Errorf("%s : orientation %d, attendu %d", name, got, c.want)
		}
	}

	// Un bloc coupé n'importe où ne doit ni paniquer ni donner autre chose.
	whole := jpeg(app1(good))
	for n := range whole {
		if got := exifOrientation(whole[:n]); got != 1 {
			t.Errorf("coupé à %d octets : orientation %d", n, got)
		}
	}
}

// Deux tables EXIF qui se désignent l'une l'autre : la bibliothèque d'avant ne
// rendait jamais la main et prenait toute la mémoire.
func TestLoadEXIFEnBoucle(t *testing.T) {
	petit, err := os.ReadFile(fixture("petit.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	hostile := []byte("\xff\xd8\xff\xe1\x00\x34Exif\x00\x00II\x2a\x00\x08\x00\x00\x00" +
		"\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x01\x00\x00\x00\x1a\x00\x00\x00" +
		"\x01\x00\x28\x01\x03\x00\x01\x00\x00\x00\x02\x00\x00\x00\x08\x00\x00\x00")
	hostile = append(hostile, petit[2:]...)

	// Une panique, et non t.Fatal : la boucle continuerait à prendre la mémoire.
	guard := time.AfterFunc(3*time.Second, func() { panic("Load ne rend pas la main") })
	defer guard.Stop()
	pages, err := Load(hostile, Light)
	if err != nil || len(pages) != 1 {
		t.Fatalf("%d pages, erreur %v", len(pages), err)
	}
	if p := pages[0]; p.Width != 800 || p.Height != 600 {
		t.Errorf("taille %d×%d, attendu 800×600", p.Width, p.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(pages[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, b, _ := img.At(150, 90).RGBA(); r>>8 < 180 || b>>8 > 70 {
		t.Errorf("pas de rouge en haut à gauche : r=%d b=%d", r>>8, b>>8)
	}
}
