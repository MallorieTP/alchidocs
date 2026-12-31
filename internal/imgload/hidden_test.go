package imgload

import (
	"bytes"
	"encoding/binary"
	"image/jpeg"
	"slices"
	"testing"
)

// jpegSegment rend un segment de JPEG : marqueur, taille, contenu.
func jpegSegment(marker byte, content string) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(2+len(content))), content...)
}

// samePixels dit si deux fichiers donnent la même image, au point près.
func samePixels(t *testing.T, a, b []byte) bool {
	t.Helper()
	one, err := jpeg.Decode(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	two, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if one.Bounds() != two.Bounds() {
		return false
	}
	for y := range one.Bounds().Dy() {
		for x := range one.Bounds().Dx() {
			if one.At(x, y) != two.At(x, y) {
				return false
			}
		}
	}
	return true
}

// Un JPEG est repris sans être réencodé, mais sans ce qui n'est pas l'image : il ressort
// comme s'il n'avait jamais rien porté d'autre, à l'octet près.
func TestLoadJPEGSansDonneesCachees(t *testing.T) {
	photo := read(t, "petit.jpg")
	orientation := string(ifd(binary.LittleEndian, 1, 0, [4]uint16{0x0112, 3, 1, 1}))
	tagged := slices.Concat(photo[:2],
		jpegSegment(0xE1, "Exif\x00\x00"+orientation+"LIEU ET APPAREIL"),
		jpegSegment(0xE1, "http://ns.adobe.com/xap/1.0/\x00AUTEUR"),
		jpegSegment(0xE2, "ICC_PROFILE\x00\x01\x01PROFIL"),
		jpegSegment(0xED, "Photoshop 3.0\x008BIM AUTEUR"),
		jpegSegment(0xFE, "COMMENTAIRE"),
		photo[2:], []byte("APRES LA FIN"), photo)
	for _, q := range []Quality{Light, Original} {
		pages, err := Load(bytes.Clone(tagged), q)
		if err != nil || len(pages) != 1 {
			t.Fatalf("%d pages, %v", len(pages), err)
		}
		if !bytes.Equal(pages[0].Data, photo) {
			t.Errorf("qualité %d : %d octets, attendu les %d du même JPEG sans rien de caché", q, len(pages[0].Data), len(photo))
		}
		checkData(t, pages[0])
	}
}

// Tournée, la photo est réencodée comme avant : l'orientation est lue avant le nettoyage.
func TestLoadJPEGTourneEtNettoye(t *testing.T) {
	photo := read(t, "petit.jpg")
	turned := slices.Concat(photo[:2],
		jpegSegment(0xFE, "COMMENTAIRE"),
		app1(ifd(binary.BigEndian, 1, 0, [4]uint16{0x0112, 3, 1, 6})),
		photo[2:])
	pages, err := Load(turned, Light)
	if err != nil || len(pages) != 1 || pages[0].Width != 600 || pages[0].Height != 800 {
		t.Fatalf("%+v, %v", pages, err)
	}
	checkData(t, pages[0])
	if bytes.Contains(pages[0].Data, []byte("COMMENTAIRE")) {
		t.Error("le commentaire est resté")
	}
}

// Un JPEG fabriqué que Go lit, en sautant « FF 00 », mais qu'on découperait autrement :
// il est réencodé, et donne toujours une page.
func TestLoadJPEGIndecoupable(t *testing.T) {
	photo := read(t, "petit.jpg")
	hostile := slices.Concat(photo[:2], []byte{0xFF, 0x00, 0x00, 0x04}, jpegSegment(0xE1, "\xFF\xD9"), photo[2:])
	pages, err := Load(bytes.Clone(hostile), Light)
	if err != nil || len(pages) != 1 || pages[0].Width != 800 || pages[0].Height != 600 {
		t.Fatalf("%d pages, %v", len(pages), err)
	}
	checkData(t, pages[0])
	if bytes.Equal(pages[0].Data, hostile) {
		t.Error("repris tel quel")
	}
}

// cmykJPEG rend un JPEG de 8 × 8 pixels en quatre couleurs, que Go ne lit pas sans son bloc
// Adobe.
func cmykJPEG(adobe string) []byte {
	code := string(append([]byte{1}, make([]byte, 16)...)) // un seul code, « 0 », pour la valeur 0
	return slices.Concat([]byte{0xFF, 0xD8},
		jpegSegment(0xEE, adobe),
		jpegSegment(0xDB, "\x00"+string(bytes.Repeat([]byte{1}, 64))),
		jpegSegment(0xC0, "\x08\x00\x08\x00\x08\x04\x01\x11\x00\x02\x11\x00\x03\x11\x00\x04\x11\x00"),
		jpegSegment(0xC4, "\x00"+code), jpegSegment(0xC4, "\x10"+code),
		jpegSegment(0xDA, "\x04\x01\x00\x02\x00\x03\x00\x04\x00\x00\x3F\x00"), []byte{0x00},
		[]byte{0xFF, 0xD9})
}

const adobe = "Adobe\x00\x64\x00\x00\x00\x00\x02"

func TestWithoutHiddenData(t *testing.T) {
	photo, scans, cmyk := read(t, "petit.jpg"), scansJPEG(3), cmykJPEG(adobe)
	soi, eoi := []byte{0xFF, 0xD8}, []byte{0xFF, 0xD9}
	scan := slices.Concat(jpegSegment(0xDA, "abc"), []byte{0x12, 0xFF, 0x00, 0x34, 0xFF, 0xD0, 0x56})
	comment := jpegSegment(0xFE, "secret")
	// after ajoute ces octets juste après le début du fichier.
	after := func(data []byte, parts ...[]byte) []byte {
		return slices.Concat(data[:2], slices.Concat(parts...), data[2:])
	}
	for name, c := range map[string]struct {
		data, want []byte // want nil : le fichier est réencodé
	}{
		"rien de caché":                    {photo, photo},
		"commentaire":                      {after(photo, comment), photo},
		"miniature JFIF":                   {after(photo, jpegSegment(0xE0, "JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x01\x01RVB")), photo},
		"tous les blocs d'application":     {after(photo, jpegSegment(0xE0, "JFXX"), jpegSegment(0xE1, "x"), jpegSegment(0xEE, "x"), jpegSegment(0xEF, "x")), photo},
		"après la fin":                     {slices.Concat(photo, photo), photo},
		"octets de remplissage":            {after(photo, []byte{0xFF, 0xFF}), photo},
		"progressif":                       {after(scans, comment), scans},
		"quatre couleurs":                  {after(cmyk, comment), cmyk},
		"données et reprises":              {slices.Concat(soi, scan, comment, scan, eoi), slices.Concat(soi, scan, scan, eoi)},
		"« FF 00 » entre deux segments":    {after(photo, []byte{0xFF, 0x00}), nil},
		"« FF 00 » et une fausse longueur": {after(photo, []byte{0xFF, 0x00, 0x00, 0x04, 1, 2}), nil},
		"marqueur inconnu":                 {after(photo, []byte{0xFF, 0x01}), nil},
		"octets entre deux segments":       {after(photo, []byte{0x00}), nil},
		"bloc Adobe qui porte autre chose": {cmykJPEG(adobe + "secret"), nil},
		"coupé":                            {photo[:len(photo)/2], nil},
		"sans fin":                         {photo[:len(photo)-2], nil},
		"longueur nulle":                   {after(photo, []byte{0xFF, 0xE1, 0, 0}), nil},
		"longueur au-delà de la fin":       {after(photo, []byte{0xFF, 0xE1, 0xFF, 0xFF}), nil},
		"début seul":                       {soi, nil},
		"vide":                             {nil, nil},
	} {
		got, ok := withoutHiddenData(bytes.Clone(c.data))
		if ok != (c.want != nil) || ok && !bytes.Equal(got, c.want) {
			t.Errorf("%s : %v, %d octets, attendu %d", name, ok, len(got), len(c.want))
		}
	}
	for name, data := range map[string][]byte{"photo": photo, "progressif": scans, "quatre couleurs": cmyk} {
		if clean, _ := withoutHiddenData(after(data, comment)); !samePixels(t, data, clean) {
			t.Errorf("%s : l'image a changé", name)
		}
	}
}

// Des composantes nommées R, G et B se lisent autrement sans l'en-tête JFIF, retiré ici
// avec sa miniature. Le JPEG est alors réencodé, avec les couleurs lues au départ.
func TestLoadJPEGCouleursAmbigues(t *testing.T) {
	photo := read(t, "petit.jpg")
	frame, scan := bytes.Index(photo, []byte{0xFF, 0xC0}), bytes.Index(photo, []byte{0xFF, 0xDA})
	for i, letter := range []byte("RGB") {
		photo[frame+10+3*i], photo[scan+5+2*i] = letter, letter
	}
	header := jpegSegment(0xE0, "JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x01\x01RVB") // avec une miniature
	data := slices.Concat(photo[:2], header, photo[2+18:])
	want, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	pages, err := Load(bytes.Clone(data), Light)
	if err != nil {
		t.Fatal(err)
	}
	got, err := jpeg.Decode(bytes.NewReader(pages[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	r1, g1, b1, _ := want.At(150, 90).RGBA() // dans le rectangle rouge
	r2, g2, b2, _ := got.At(150, 90).RGBA()
	for _, d := range []int{int(r1>>8) - int(r2>>8), int(g1>>8) - int(g2>>8), int(b1>>8) - int(b2>>8)} {
		if d < -8 || d > 8 {
			t.Errorf("(%d %d %d) est devenu (%d %d %d)", r1>>8, g1>>8, b1>>8, r2>>8, g2>>8, b2>>8)
			break
		}
	}
}
