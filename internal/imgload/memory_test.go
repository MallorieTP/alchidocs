package imgload

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"runtime"
	"runtime/debug"
	"testing"

	"golang.org/x/image/tiff"
)

// memory fait croire à cette quantité de mémoire libre et compte les demandes. Le budget
// du programme ne limite rien.
func memory(t testing.TB, free uint64) (asked *int) {
	t.Helper()
	old, n := AvailableMemory, 0
	AvailableMemory = func() uint64 { n++; return free }
	t.Cleanup(func() { AvailableMemory = old })
	budget(t, math.MaxUint64)
	return &n
}

// budget remplace la mémoire que le programme a le droit de prendre.
func budget(t testing.TB, n uint64) {
	t.Helper()
	old := MemoryBudget
	MemoryBudget = n
	t.Cleanup(func() { MemoryBudget = old })
}

// Au-delà du budget, l'image est refusée pour de bon, sans regarder la mémoire libre.
func TestCheckMemoryBudget(t *testing.T) {
	if MemoryCap != 4<<30 || MemoryBudget != 4<<30-512<<20 {
		t.Errorf("plafond de %d octets, budget de %d", uint64(MemoryCap), MemoryBudget)
	}
	real := MemoryBudget
	const need = 14_000*14_000*16 + 128<<20
	for name, c := range map[string]struct {
		w, h   int
		model  color.Model
		heavy  bool
		budget uint64
		ok     bool
	}{
		"150 millions en 16 bits":          {15_000, 10_000, color.NRGBA64Model, false, real, false},
		"150 millions, JPEG progressif":    {15_000, 10_000, color.YCbCrModel, true, real, false},
		"113 millions en 16 bits":          {11_300, 10_000, color.NRGBA64Model, false, real, true},
		"114 millions en 16 bits":          {11_400, 10_000, color.NRGBA64Model, false, real, false},
		"200 millions en 8 bits":           {20_000, 10_000, color.YCbCrModel, false, real, true},
		"budget remplacé, juste":           {14_000, 14_000, color.GrayModel, false, need, true},
		"budget remplacé, un octet manque": {14_000, 14_000, color.GrayModel, false, need - 1, false},
	} {
		asked := memory(t, math.MaxUint64)
		held(t, 0) // le budget seul
		budget(t, c.budget)
		err := checkMemory(image.Config{ColorModel: c.model, Width: c.w, Height: c.h}, c.heavy)
		if c.ok && err != nil || !c.ok && (!errors.Is(err, ErrOverBudget) || errors.Is(err, ErrMemory) || *asked != 0) {
			t.Errorf("%s : %v, mémoire demandée %d fois", name, err, *asked)
		}
	}
}

func TestAvailableMemory(t *testing.T) {
	// Moins de 1 Mo ou plus de 1 Po : la structure de Windows serait mal lue.
	if n := availableMemory(); n != math.MaxUint64 && (n < 1<<20 || n > 1<<50) {
		t.Errorf("%d octets", n)
	}
}

func TestCheckMemory(t *testing.T) {
	const pixels, fixed = 14_000 * 14_000, 128 << 20
	for name, c := range map[string]struct {
		w, h  int
		model color.Model
		free  uint64
		ok    bool
	}{
		"petite, jamais regardée":         {4096, 2048, color.GrayModel, 0, true}, // 256 Mo pile
		"juste au-dessus":                 {4097, 2048, color.GrayModel, 0, false},
		"petite en 16 bits":               {2048, 2048, color.Gray16Model, 0, true},
		"juste au-dessus en 16 bits":      {2049, 2048, color.Gray16Model, 0, false},
		"grande, assez":                   {14_000, 14_000, color.YCbCrModel, pixels*16 + fixed, true},
		"grande, un octet manque":         {14_000, 14_000, color.YCbCrModel, pixels*16 + fixed - 1, false},
		"palette":                         {14_000, 14_000, color.Palette{color.Black}, pixels*16 + fixed, true},
		"grande en 16 bits, assez":        {14_000, 14_000, color.NRGBA64Model, pixels*32 + fixed, true},
		"grande en 16 bits, octet manque": {14_000, 14_000, color.NRGBA64Model, pixels*32 + fixed - 1, false},
		"modèle inconnu : le plus grand":  {14_000, 14_000, nil, pixels*32 + fixed - 1, false},
	} {
		asked := memory(t, c.free)
		if err := checkMemory(image.Config{ColorModel: c.model, Width: c.w, Height: c.h}, false); (err == nil) != c.ok || err != nil && !errors.Is(err, ErrMemory) {
			t.Errorf("%s : %v", name, err)
		}
		if small := c.free == 0 && c.ok; small != (*asked == 0) {
			t.Errorf("%s : mémoire demandée %d fois", name, *asked)
		}
	}
}

// La mémoire des images déjà traitées est rendue avant de refuser.
func TestCheckMemoryApresNettoyage(t *testing.T) {
	asked := memory(t, 0)
	AvailableMemory = func() uint64 {
		*asked++
		if *asked == 1 {
			return 0
		}
		return math.MaxUint64
	}
	if err := checkMemory(image.Config{ColorModel: color.GrayModel, Width: 14_000, Height: 14_000}, false); err != nil || *asked != 2 {
		t.Errorf("%v, %d demandes", err, *asked)
	}
}

// held fait croire que le programme occupe tour à tour ces quantités de mémoire ; la
// dernière dure.
func held(t *testing.T, sizes ...uint64) {
	t.Helper()
	old := UsedMemory
	UsedMemory = func() uint64 {
		n := sizes[0]
		if len(sizes) > 1 {
			sizes = sizes[1:]
		}
		return n
	}
	t.Cleanup(func() { UsedMemory = old })
}

// Ce que le programme tient déjà compte contre le plafond : l'image reste en place.
func TestCheckMemoryDejaTenue(t *testing.T) {
	const w, h, need, most = 8192, 7168, 1 << 30, SoftMemoryCap // 1 Go à 16 octets par pixel
	memory(t, math.MaxUint64)
	budget(t, most)
	for name, c := range map[string]struct {
		held []uint64
		ok   bool
	}{
		"3 Go tenus":                {[]uint64{3 << 30}, false},
		"0,5 Go tenu":               {[]uint64{512 << 20}, true},
		"juste":                     {[]uint64{most - need}, true},
		"un octet manque":           {[]uint64{most - need + 1}, false},
		"plus que le budget":        {[]uint64{5 << 30}, false},
		"3 Go, rendus au nettoyage": {[]uint64{3 << 30, 512 << 20}, true},
	} {
		held(t, c.held...)
		err := checkMemory(image.Config{ColorModel: color.GrayModel, Width: w, Height: h}, false)
		if c.ok && err != nil || !c.ok && !errors.Is(err, ErrMemory) {
			t.Errorf("%s : %v", name, err)
		}
	}

	// Ce TIFF n'a pas de données : le décoder donnerait une autre erreur.
	held(t, 3<<30)
	if err := loadBytes(t, tiffOf(1, w, h)); !errors.Is(err, ErrMemory) {
		t.Errorf("fichier, 3 Go tenus : %v", err)
	}
	held(t, 512<<20)
	if err := loadBytes(t, tiffOf(1, w, h)); err == nil || errors.Is(err, ErrMemory) {
		t.Errorf("fichier, 0,5 Go tenu : %v", err)
	}
}

// La mémoire prise se voit, puis se voit rendue.
func TestUsedMemory(t *testing.T) {
	const size = 64 << 20
	debug.FreeOSMemory()
	before := usedMemory()
	block := bytes.Repeat([]byte{1}, size)
	during := usedMemory()
	runtime.KeepAlive(block)
	block = nil
	debug.FreeOSMemory()
	after := usedMemory()
	if before == 0 || during < before+size*3/4 || after > during-size*3/4 {
		t.Errorf("avant %d Mo, pendant %d, après %d", before>>20, during>>20, after>>20)
	}
}

// Une image de 9 millions de pixels, par chacun des deux chemins de lecture.
func TestLoadMemoireInsuffisante(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 3000, 3000))
	var asPNG, asTIFF bytes.Buffer
	if err := errors.Join(png.Encode(&asPNG, img), tiff.Encode(&asTIFF, img, &tiff.Options{Compression: tiff.Deflate})); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"PNG": asPNG.Bytes(), "TIFF": asTIFF.Bytes()} {
		memory(t, 100<<20)
		if err := loadBytes(t, data); !errors.Is(err, ErrMemory) {
			t.Errorf("%s : %v", name, err)
		}
		memory(t, 1<<40)
		if err := loadBytes(t, data); err != nil {
			t.Errorf("%s, assez de mémoire : %v", name, err)
		}
	}
	memory(t, 0)
	load(t, "petit.jpg", Light)
}

// Un JPEG progressif compte autant qu'une image en 16 bits par couleur.
func TestCheckMemoryProgressif(t *testing.T) {
	const need = 14_000*14_000*32 + 128<<20
	cfg := image.Config{ColorModel: color.YCbCrModel, Width: 14_000, Height: 14_000}
	memory(t, need-1)
	if err := checkMemory(cfg, true); !errors.Is(err, ErrMemory) {
		t.Errorf("un octet manque : %v", err)
	}
	memory(t, need)
	if err := checkMemory(cfg, true); err != nil {
		t.Errorf("assez : %v", err)
	}
}

func TestProgressive(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 10)), nil); err != nil {
		t.Fatal(err)
	}
	baseline := b.Bytes()
	at := bytes.Index(baseline, []byte{0xFF, 0xC0})
	// frame rend le même fichier, son début d'image remplacé par ce marqueur : seule
	// la recherche des marqueurs est essayée, pas le décodage.
	frame := func(marker byte) []byte {
		data := bytes.Clone(baseline)
		data[at+1] = marker
		return data
	}
	soi := []byte{0xFF, 0xD8}
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	for name, c := range map[string]struct {
		data []byte
		want bool
	}{
		"ordinaire":                        {baseline, false},
		"SOF1":                             {frame(0xC1), false},
		"SOF2":                             {frame(0xC2), true},
		"SOF6":                             {frame(0xC6), true},
		"SOF10":                            {frame(0xCA), true},
		"SOF14":                            {frame(0xCE), true},
		"SOF2 dans un commentaire":         {join(soi, []byte{0xFF, 0xFE, 0, 4, 0xFF, 0xC2}, baseline[2:]), false},
		"marqueurs sans longueur":          {join(soi, []byte{0xFF, 0xD0, 0xFF, 0xD7, 0xFF, 0x01}, baseline[2:]), false},
		"octets de remplissage":            {join(soi, []byte{0xFF, 0xFF, 0xFF}, baseline[2:]), false},
		"vide":                             {nil, true},
		"début seul":                       {soi, true},
		"coupé avant l'image":              {baseline[:at], true},
		"coupé dans le marqueur":           {baseline[:at+1], true},
		"longueur nulle":                   {join(soi, []byte{0xFF, 0xE0, 0, 0}, baseline[2:]), true},
		"longueur au-delà de la fin":       {join(soi, []byte{0xFF, 0xE0, 0xFF, 0xFF}), true},
		"données entre deux segments":      {join(soi, []byte{0}, baseline[2:]), true},
		"image commencée sans début (SOS)": {join(soi, []byte{0xFF, 0xDA, 0, 2}, baseline[2:]), true},
		"fin aussitôt (EOI)":               {join(soi, []byte{0xFF, 0xD9}, baseline[2:]), true},
		"que des FF":                       {bytes.Repeat([]byte{0xFF}, 1000), true},
	} {
		if got := progressive(c.data); got != c.want {
			t.Errorf("%s : %v, attendu %v", name, got, c.want)
		}
	}
}

// Par Load : le même manque de mémoire refuse le JPEG progressif, pas le JPEG
// ordinaire ni le PNG de mêmes dimensions.
func TestLoadMemoireJPEGProgressif(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 3000, 3000))
	var asJPEG, asPNG bytes.Buffer
	if err := errors.Join(jpeg.Encode(&asJPEG, img, nil), png.Encode(&asPNG, img)); err != nil {
		t.Fatal(err)
	}
	prog := bytes.Clone(asJPEG.Bytes())
	prog[bytes.Index(prog, []byte{0xFF, 0xC0})+1] = 0xC2
	memory(t, 300<<20) // assez à 16 octets par pixel, pas à 32
	if err := loadBytes(t, prog); !errors.Is(err, ErrMemory) {
		t.Errorf("progressif : %v", err)
	}
	for name, data := range map[string][]byte{"JPEG ordinaire": asJPEG.Bytes(), "PNG": asPNG.Bytes()} {
		if err := loadBytes(t, data); err != nil {
			t.Errorf("%s : %v", name, err)
		}
	}
}
