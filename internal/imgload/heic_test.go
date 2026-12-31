package imgload

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"testing"

	"github.com/gen2brain/h265/heic"
)

// movieOf rend le contenu d'une boîte « moov » : une piste d'images qui désigne l'image de
// cette photo HEIC, de w × h pixels.
func movieOf(t *testing.T, photo []byte, w, h int) []byte {
	t.Helper()
	be := binary.BigEndian
	box := func(name string, parts ...[]byte) []byte {
		body := slices.Concat(parts...)
		return slices.Concat(be.AppendUint32(nil, uint32(8+len(body))), []byte(name), body)
	}
	u32 := func(values ...uint32) (b []byte) {
		for _, v := range values {
			b = be.AppendUint32(b, v)
		}
		return b
	}
	config, media := bytes.Index(photo, []byte("hvcC"))-4, bytes.Index(photo, []byte("mdat"))-4
	if config < 0 || media < 0 {
		t.Fatal("l'encodeur n'écrit plus la photo attendue")
	}
	entry := make([]byte, 78)
	be.PutUint16(entry[6:], 1)
	be.PutUint16(entry[24:], uint16(w))
	be.PutUint16(entry[26:], uint16(h))
	samples := box("stbl",
		box("stsd", u32(0, 1), box("hvc1", entry, photo[config:][:be.Uint32(photo[config:])])),
		box("stts", u32(0, 1, 1, 1)),
		box("stsc", u32(0, 1, 1, 1, 1)),
		box("stsz", u32(0, 0, 1, be.Uint32(photo[media:])-8)),
		box("stco", u32(0, 1, uint32(media+8))))
	return box("trak",
		box("tkhd", u32(0, 0, 0, 1, 0, 1000), make([]byte, 60)),
		box("mdia",
			box("mdhd", u32(0, 0, 0, 1000, 1000, 0)),
			box("hdlr", u32(0, 0), []byte("pict"), make([]byte, 13)),
			box("minf", samples)))
}

func read(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(fixture(name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// goroutinesCreated rend le nombre de goroutines lancées depuis le départ du programme.
func goroutinesCreated() uint64 {
	sample := []metrics.Sample{{Name: "/sched/goroutines-created:goroutines"}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

// Sans image principale, la bibliothèque lit la piste d'images d'un HEIC avec plusieurs
// goroutines, dont une panique arrêterait le programme. Un tel fichier est refusé avant
// tout décodage. Une vraie photo est lue, même si elle porte aussi une piste, et sans
// aucune goroutine.
func TestLoadHEICSequence(t *testing.T) {
	const w, h = 128, 96
	var b bytes.Buffer
	if err := heic.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), heic.EncodeOptions{}); err != nil {
		t.Fatal(err)
	}
	photo := b.Bytes()
	movie := movieOf(t, photo, w, h)
	be := binary.BigEndian
	short := slices.Concat(be.AppendUint32(nil, uint32(8+len(movie))), []byte("moov"), movie)
	long := slices.Concat([]byte{0, 0, 0, 1}, []byte("moov"), be.AppendUint64(nil, uint64(16+len(movie))), movie)
	last := slices.Concat([]byte{0, 0, 0, 0}, []byte("moov"), movie) // jusqu'à la fin du fichier

	noDescription := bytes.Replace(photo, []byte("meta"), []byte("free"), 1)
	noPrimary := bytes.Clone(photo)
	be.PutUint16(noPrimary[bytes.Index(noPrimary, []byte("pitm"))+8:], 999) // un élément qui n'existe pas

	runtime.GC() // ses goroutines sont créées au premier passage
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	for name, c := range map[string]struct {
		data []byte
		ok   bool
	}{
		"photo":                                {photo, true},
		"photo, avec une piste":                {slices.Concat(photo, short), true},
		"piste seule":                          {slices.Concat(noDescription, short), false},
		"piste seule, taille sur huit octets":  {slices.Concat(noDescription, long), false},
		"piste seule, jusqu'à la fin":          {slices.Concat(noDescription, last), false},
		"image principale absente, avec piste": {slices.Concat(noPrimary, short), false},
	} {
		before := goroutinesCreated()
		err := loadBytes(t, c.data)
		if n := goroutinesCreated() - before; n != 0 {
			t.Errorf("%s : %d goroutines lancées", name, n)
		}
		if (err == nil) != c.ok {
			t.Errorf("%s : %v", name, err)
		}
	}
}

// tuiles-10bits-debut.heic est le début d'une photo de 4032 × 3024 pixels en 10 bits par
// couleur, découpée en tuiles comme celles des téléphones : l'en-tête, sans l'image. Elle
// compte comme une image en 16 bits, dont le besoin est de 500 Mo, et non de 314.
func TestLoadMemoireHEIC10BitsEnTuiles(t *testing.T) {
	data := read(t, "tuiles-10bits-debut.heic")
	const need = 4032*3024*32 + 128<<20
	memory(t, need-1)
	if err := loadBytes(t, data); !errors.Is(err, ErrMemory) {
		t.Errorf("un octet manque : %v", err)
	}
	memory(t, need)
	if err := loadBytes(t, data); err == nil || errors.Is(err, ErrMemory) {
		t.Errorf("assez : %v", err) // refusé ensuite : l'image n'y est pas
	}
}

// Une photo en 8 bits, en un bloc ou en tuiles, garde son coût ordinaire.
func TestDeepHEIC(t *testing.T) {
	var tiles bytes.Buffer
	if err := heic.Encode(&tiles, image.NewGray(image.Rect(0, 0, 256, 128)), heic.EncodeOptions{Tile: 128}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(tiles.Bytes(), []byte("grid")) {
		t.Fatal("la photo n'est pas en tuiles")
	}
	for name, c := range map[string]struct {
		data []byte
		want bool
	}{
		"10 bits, en tuiles": {read(t, "tuiles-10bits-debut.heic"), true},
		"8 bits, en tuiles":  {tiles.Bytes(), false},
		"8 bits, en un bloc": {read(t, "iphone.heic"), false},
		"gris":               {read(t, "gris.heic"), false},
		"description coupée": {[]byte("\x00\x00\x00\x18metahvcC\xff\xff\xff\xff\xff\xff\xff\xff"), false},
		"hors de l'en-tête":  {[]byte("\x00\x00\x00\x20mdathvcC" + string(bytes.Repeat([]byte{0xFF}, 20))), false},
		"vide":               {nil, false},
	} {
		if got := deepHEIC(c.data); got != c.want {
			t.Errorf("%s : %v, attendu %v", name, got, c.want)
		}
	}
}
