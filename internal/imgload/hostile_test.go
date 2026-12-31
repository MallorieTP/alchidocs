package imgload

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/gen2brain/h265/heic"
)

// tiffOf rend l'en-tête et les tables d'un TIFF gris de n pages de w × h pixels, sans
// leurs données : le décoder échouerait.
func tiffOf(n, w, h int) []byte {
	le := binary.LittleEndian
	entries := [][3]uint32{{256, 4, uint32(w)}, {257, 4, uint32(h)}, {258, 3, 8}, {259, 3, 1}, {262, 3, 1}, {273, 4, 8}, {277, 3, 1}, {278, 4, uint32(h)}, {279, 4, 1}}
	data := []byte{'I', 'I', 42, 0, 8, 0, 0, 0}
	for i := range n {
		data = le.AppendUint16(data, uint16(len(entries)))
		for _, e := range entries {
			data = le.AppendUint16(data, uint16(e[0]))
			data = le.AppendUint16(data, uint16(e[1]))
			data = le.AppendUint32(data, 1)
			data = le.AppendUint32(data, e[2])
		}
		next := uint32(len(data) + 4)
		if i == n-1 {
			next = 0
		}
		data = le.AppendUint32(data, next)
	}
	return data
}

// Le total des pages compte, d'après leurs en-têtes, avant d'en décoder une seule.
func TestLoadTIFFTropDePixels(t *testing.T) {
	memory(t, 1<<40)
	if err := loadBytes(t, tiffOf(40, 10_000, 10_000)); !errors.Is(err, ErrTIFFPixels) {
		t.Errorf("40 pages de 100 millions de pixels : %v", err)
	}
	if err := loadBytes(t, tiffOf(20, 10_000, 10_000)); err == nil || errors.Is(err, ErrTIFFPixels) {
		t.Errorf("juste 2 milliards : %v", err) // refusé ensuite : il n'y a pas de données
	}
}

// Une seule page au-delà du budget, la dernière : refus avant de décoder la première,
// qui donnerait une autre erreur.
func TestLoadTIFFDernierePageAuDelaDuBudget(t *testing.T) {
	data := tiffOf(3, 100, 100)
	last := 8 + 2*(2+9*12+4)                               // la troisième table
	binary.LittleEndian.PutUint32(data[last+2+8:], 14_000) // largeur
	binary.LittleEndian.PutUint32(data[last+14+8:], 14_000)
	memory(t, 0)
	budget(t, 14_000*14_000*16+128<<20-1)
	if err := loadBytes(t, data); !errors.Is(err, ErrOverBudget) {
		t.Errorf("%v", err)
	}
	budget(t, 14_000*14_000*16+128<<20)
	if err := loadBytes(t, data); err == nil || errors.Is(err, ErrOverBudget) {
		t.Errorf("dans le budget : %v", err) // refusé ensuite : il n'y a pas de données
	}
}

// noisyTIFF rend un petit TIFF gris de n pages de side × side pixels, qui désignent toutes
// les mêmes données : du bruit, que l'encodage ne réduit pas.
func noisyTIFF(n, side int) []byte {
	data, noise := tiffOf(n, side, side), make([]byte, side*side)
	rand.NewChaCha8([32]byte{}).Read(noise)
	for i := range n {
		table := data[8+i*(2+9*12+4):]
		binary.LittleEndian.PutUint32(table[2+5*12+8:], uint32(len(data)))  // adresse des données
		binary.LittleEndian.PutUint32(table[2+8*12+8:], uint32(len(noise))) // leur taille
	}
	return append(data, noise...)
}

// Le poids des pages encodées est limité : 500 pages qui se partagent 4 Mo de bruit
// prenaient sinon les 4 Go permis. Le refus tombe dès le dépassement, sans décoder la
// suite.
func TestLoadTIFFTropLourd(t *testing.T) {
	if DocumentCap != 512<<20 {
		t.Errorf("plafond de %d octets", DocumentCap)
	}
	old := DocumentCap
	t.Cleanup(func() { DocumentCap = old })
	data := noisyTIFF(10, 300)
	pages, err := Load(bytes.Clone(data), Light)
	if err != nil || len(pages) != 10 {
		t.Fatalf("%d pages, %v", len(pages), err)
	}
	total := int64(0)
	for _, p := range pages {
		total += int64(len(p.Data))
	}

	DocumentCap = total
	if pages, err := Load(bytes.Clone(data), Light); err != nil || len(pages) != 10 {
		t.Errorf("juste : %d pages, %v", len(pages), err)
	}
	DocumentCap = total - 1
	if err := loadBytes(t, data); !errors.Is(err, ErrDocumentCap) {
		t.Errorf("un octet de trop : %v", err)
	}
	DocumentCap = total / 2
	binary.LittleEndian.PutUint32(data[8+9*(2+9*12+4)+2+5*12+8:], 1<<31) // la dixième page n'a plus de données
	if err := loadBytes(t, data); !errors.Is(err, ErrDocumentCap) {
		t.Errorf("moitié du poids, dernière page abîmée : %v", err)
	}
}

// Une photo qui annonce 64 × 64 pixels et en contient 16 millions est refusée avant que
// le décodeur ne prenne la mémoire de l'image ; honnête, elle est lue.
func TestLoadHEICQuiMent(t *testing.T) {
	const side = 4096
	memory(t, math.MaxUint64)
	var b bytes.Buffer
	if err := heic.Encode(&b, image.NewGray(image.Rect(0, 0, side, side)), heic.EncodeOptions{Quality: 30}); err != nil {
		t.Fatal(err)
	}
	if err := loadBytes(t, b.Bytes()); err != nil {
		t.Errorf("honnête : %v", err)
	}
	lie, found := b.Bytes(), 0
	for i := 0; ; found++ { // toutes les tailles déclarées (« ispe »)
		j := bytes.Index(lie[i:], []byte("ispe"))
		if j < 0 {
			break
		}
		i += j + 4
		binary.BigEndian.PutUint32(lie[i+4:], 64)
		binary.BigEndian.PutUint32(lie[i+8:], 64)
	}
	if found == 0 {
		t.Fatal("aucune taille déclarée")
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err := loadBytes(t, lie)
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Error("photo acceptée")
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > side*side {
		t.Errorf("%d Mo pris avant le refus", n>>20)
	}
}

// progressiveJPEG rend un petit JPEG progressif que Go sait lire. Go n'en écrit pas : le
// type d'un JPEG ordinaire est changé, et son seul balayage limité à la valeur moyenne.
func progressiveJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	frame, scan := bytes.Index(data, []byte{0xFF, 0xC0}), bytes.Index(data, []byte{0xFF, 0xDA, 0, 8})
	if frame < 0 || scan < 0 || data[scan+8] != 63 {
		t.Fatal("l'encodeur de Go n'écrit plus le JPEG attendu")
	}
	data[frame+1], data[scan+8] = 0xC2, 0
	return data
}

// Des marqueurs sans longueur, que Go saute, ne cachent pas un JPEG progressif : la
// suite se lirait sinon comme un commentaire, avec un faux début d'image ordinaire.
func TestProgressifDeguise(t *testing.T) {
	original := progressiveJPEG(t)
	for _, marker := range []byte{0xD0, 0xD7, 0x00} {
		prefix := []byte{
			0xFF, marker,
			0x00, 0x0A, // une taille, pour qui ne saute pas le marqueur ; octets perdus pour Go
			0xFF, 0xFE, 0x00, 0x0C, 0, 0, 0, 0, // commentaire de 12 octets pour Go
			0xFF, 0xC0, 0x00, 0x04, 0x00, 0x00, // qui contient un faux début d'image
		}
		disguised := bytes.Join([][]byte{original[:2], prefix, original[2:]}, nil)
		if _, _, err := image.Decode(bytes.NewReader(disguised)); err != nil {
			t.Fatalf("%x : Go ne lit pas ce fichier : %v", marker, err)
		}
		if !progressive(disguised) {
			t.Errorf("%x : compté comme ordinaire", marker)
		}
	}
}

// scansJPEG rend un JPEG progressif gris de 2048 × 1952 pixels que Go sait lire, fait de n
// balayages vides : 14 octets chacun, et Go relit à chacun les 62 464 blocs de l'image.
func scansJPEG(n int) []byte {
	const w, h = 2048, 1952
	return slices.Concat(
		[]byte{0xFF, 0xD8, 0xFF, 0xDB, 0, 67, 0}, bytes.Repeat([]byte{1}, 64), // quantification
		[]byte{0xFF, 0xC2, 0, 11, 8, h >> 8, h & 0xFF, w >> 8, w & 0xFF, 1, 1, 0x11, 0},
		[]byte{0xFF, 0xC4, 0, 20, 0x10, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xE0}, // un seul code : une suite de blocs vides
		bytes.Repeat([]byte{0xFF, 0xDA, 0, 8, 1, 1, 0, 1, 63, 0, 0x7F, 0xFE, 0xD0, 0x07}, n),  // 32 767 blocs vides, puis 29 697
		[]byte{0xFF, 0xD9})
}

// Quelques Ko faits de milliers de balayages occupaient la conversion des minutes : le
// fichier est refusé sans être décodé. Un JPEG progressif ordinaire, qui en a une dizaine,
// est lu.
func TestLoadJPEGTropDeBalayages(t *testing.T) {
	for n, ok := range map[int]bool{10: true, 100: true, 101: false, 1200: false} {
		data := scansJPEG(n)
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil || !progressive(data) {
			t.Fatalf("%d balayages : pas un JPEG progressif lisible : %+v, %v", n, cfg, err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		err := loadBytes(t, data)
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		t.Logf("%d balayages, %d octets : %v en %v", n, len(data), err, took)
		if ok && err != nil || !ok && !errors.Is(err, ErrScans) {
			t.Errorf("%d balayages : %v", n, err)
		}
		if taken := after.TotalAlloc - before.TotalAlloc; !ok && taken > 1<<20 { // l'image en prendrait 20
			t.Errorf("%d balayages : %d Mo pris avant le refus", n, taken>>20)
		}
	}
}

// Seuls comptent les balayages que Go lirait : cachés derrière ce qu'il saute, ils comptent
// aussi ; dans un commentaire ou après la fin de l'image, non.
func TestTooManyScans(t *testing.T) {
	join := func(parts ...[]byte) []byte { return slices.Concat(parts...) }
	soi, eoi, scan := []byte{0xFF, 0xD8}, []byte{0xFF, 0xD9}, []byte{0xFF, 0xDA, 0, 8, 1, 1, 0, 0, 63, 0}
	many := func(parts ...[]byte) []byte { return bytes.Repeat(join(parts...), 101) }
	comment := func(content []byte) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xFF, 0xFE}, uint16(2+len(content))), content...)
	}
	for name, c := range map[string]struct {
		data []byte
		want bool
	}{
		"100":                              {join(soi, bytes.Repeat(scan, 100), eoi), false},
		"101":                              {join(soi, many(scan), eoi), true},
		"sans fin":                         {join(soi, many(scan)), true},
		"avec des données":                 {join(soi, many(scan, []byte{0x12, 0xFF, 0x00, 0x34, 0xFF, 0xD3, 0x56}), eoi), true},
		"derrière du remplissage":          {join(soi, many([]byte{0xFF, 0xFF, 0xFF}, scan), eoi), true},
		"derrière des octets perdus":       {join(soi, many([]byte{0x00, 0x01, 0xFF, 0x00}, scan), eoi), true},
		"derrière « FF 00 », que Go saute": {join(soi, []byte{0xFF, 0x00}, comment(nil), many(scan), eoi), true},
		"derrière un vrai commentaire":     {join(soi, comment([]byte("abc")), many(scan), eoi), true},
		"dans un commentaire":              {join(soi, comment(many(scan)), scan, eoi), false},
		"après la fin":                     {join(soi, scan, eoi, many(scan)), false},
		"commentaire coupé":                {join(soi, comment(many(scan))[:200]), false},
		"longueur nulle, le reste perdu":   {join(soi, []byte{0xFF, 0xFE, 0, 0}, many(scan)), false},
		"vide":                             {nil, false},
		"début seul":                       {soi, false},
	} {
		if got := tooManyScans(c.data); got != c.want {
			t.Errorf("%s : %v, attendu %v", name, got, c.want)
		}
	}
}
