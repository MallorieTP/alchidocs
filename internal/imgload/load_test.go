package imgload

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gen2brain/h265/heic"
)

func fixture(name string) string { return filepath.Join("..", "..", "testdata", name) }

func loadFile(path string, q Quality) ([]Page, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Load(data, q)
}

func load(t *testing.T, file string, q Quality) []Page {
	t.Helper()
	pages, err := loadFile(fixture(file), q)
	if err != nil {
		t.Fatalf("Load(%s): %v", file, err)
	}
	return pages
}

// checkData vérifie que Data est bien une image du format et des dimensions annoncés.
func checkData(t *testing.T, p Page) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(p.Data))
	if err != nil {
		t.Fatalf("Data illisible : %v", err)
	}
	if format != p.Format || cfg.Width != p.Width || cfg.Height != p.Height {
		t.Errorf("Data = %s %d×%d, Page = %s %d×%d", format, cfg.Width, cfg.Height, p.Format, p.Width, p.Height)
	}
}

func TestLoad(t *testing.T) {
	memory(t, math.MaxUint64)
	cases := []struct {
		file   string
		q      Quality
		pages  int
		format string
		w, h   int
	}{
		{"photo.jpg", Light, 1, "jpeg", 2400, 1600},
		{"photo.jpg", Original, 1, "jpeg", 3000, 2000},
		{"tourne.jpg", Light, 1, "jpeg", 600, 800},
		{"geant.jpg", Light, 1, "jpeg", 2400, 1800},
		{"scan.png", Light, 1, "png", 1000, 1400},
		{"image.bmp", Light, 1, "jpeg", 400, 300},
		{"image.gif", Light, 1, "jpeg", 400, 300},
		{"image.webp", Light, 1, "jpeg", 400, 300},
		{"iphone.heic", Light, 1, "jpeg", 800, 600},
		{"iphone-debout.heic", Light, 1, "jpeg", 600, 800},
		{"gris.heic", Light, 1, "jpeg", 800, 600},
		{"heic-deguise.jpg", Light, 1, "jpeg", 800, 600},
		{"png-deguise.jpg", Light, 1, "png", 1000, 1400},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			pages := load(t, c.file, c.q)
			if len(pages) != c.pages {
				t.Fatalf("%d pages, attendu %d", len(pages), c.pages)
			}
			p := pages[0]
			if p.Format != c.format {
				t.Errorf("Format = %q, attendu %q", p.Format, c.format)
			}
			if p.Width != c.w || p.Height != c.h {
				t.Errorf("taille %d×%d, attendu %d×%d", p.Width, p.Height, c.w, c.h)
			}
			checkData(t, p)
		})
	}
}

func TestLoadPetitJPEGReprisTelQuel(t *testing.T) {
	want, err := os.ReadFile(fixture("petit.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if got := load(t, "petit.jpg", Light)[0].Data; !bytes.Equal(got, want) {
		t.Error("petit.jpg a été réencodé")
	}
}

func TestLoadOrientationJPEGExif6(t *testing.T) {
	// Le décodeur doit tourner le motif paysage d'un quart de tour à droite.
	checkPortrait(t, "tourne.jpg")
}

func TestLoadHEICDejaEnPortrait(t *testing.T) {
	// scripts/fixtures tourne les pixels avant encodage. Ce test vérifie
	// le portrait décodé et ne couvre pas la lecture d'une boîte HEIC irot.
	checkPortrait(t, "iphone-debout.heic")
}

func checkPortrait(t *testing.T, file string) {
	t.Helper()
	img := decoded(t, file)
	if size := img.Bounds().Size(); size != image.Pt(600, 800) {
		t.Fatalf("%s : dimensions %v, attendu 600 × 800", file, size)
	}
	if r, _, b, _ := img.At(510, 150).RGBA(); r>>8 < 180 || b>>8 > 70 {
		t.Errorf("%s : pas de rouge en haut à droite : r=%d b=%d", file, r>>8, b>>8)
	}
	if r, _, b, _ := img.At(100, 620).RGBA(); b>>8 < 180 || r>>8 > 70 {
		t.Errorf("%s : pas de bleu en bas à gauche : r=%d b=%d", file, r>>8, b>>8)
	}
}

// decoded charge un fichier d'essai d'une page et décode l'image rendue.
func decoded(t *testing.T, file string) image.Image {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(load(t, file, Light)[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// Une image HEIC en niveaux de gris a déjà donné de la bouillie sans erreur.
func TestLoadHEICGris(t *testing.T) {
	img := decoded(t, "gris.heic")
	for _, c := range []struct {
		x, y int
		want int // gris attendu, à peu près
	}{
		{150, 90, 87},   // rectangle rouge
		{620, 500, 52},  // rectangle bleu
		{400, 300, 123}, // milieu du dégradé
	} {
		r, g, b, _ := img.At(c.x, c.y).RGBA()
		for _, v := range []uint32{r, g, b} {
			if d := int(v>>8) - c.want; d < -6 || d > 6 {
				t.Errorf("(%d, %d) = %d %d %d, attendu environ %d", c.x, c.y, r>>8, g>>8, b>>8, c.want)
				break
			}
		}
	}
}

// Aucune dimension décodée ne doit dépasser celle que l'en-tête annonce : le
// plafond est contrôlé sur les dimensions annoncées. Le décodeur ramène déjà
// l'image à ces dimensions : seul un défaut de sa part donnerait plus grand.
func TestCheckDecoded(t *testing.T) {
	announced := image.Pt(800, 600)
	for size, ok := range map[image.Point]bool{
		{X: 800, Y: 600}: true,
		{X: 600, Y: 800}: true, // tournée
		{X: 799, Y: 599}: true, // rognée
		{X: 599, Y: 799}: true, // rognée et tournée
		{X: 801, Y: 600}: false,
		{X: 600, Y: 801}: false,
		{X: 700, Y: 700}: false,
		{X: 0, Y: 600}:   false,
		{X: 800, Y: 0}:   false,
	} {
		if err := checkDecoded(size, announced); (err == nil) != ok {
			t.Errorf("%v pour %v annoncés : erreur %v", size, announced, err)
		}
	}
}

// Une photo rognée à partir d'un pixel impair est valide : le décodeur annonce
// ses dimensions d'avant le rognage.
func TestLoadHEICRognee(t *testing.T) {
	var b bytes.Buffer
	if err := heic.Encode(&b, image.NewGray(image.Rect(0, 0, 799, 599)), heic.EncodeOptions{}); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	// clap : largeur, hauteur, puis décalages horizontal et vertical, en fractions.
	// L'encodeur garde le coin haut gauche (décalage -1/2) ; +1/2 part du pixel 1.
	offset := bytes.Index(data, []byte("clap")) + 4 + 16
	if got := binary.BigEndian.Uint64(data[offset:]); got != 0xffffffff_00000002 {
		t.Fatalf("décalage %x inattendu", got)
	}
	binary.BigEndian.PutUint32(data[offset:], 1)
	cfg, err := heic.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 800 || cfg.Height != 600 {
		t.Fatalf("annoncé %d × %d, %v", cfg.Width, cfg.Height, err)
	}

	pages, err := Load(data, Light)
	if err != nil || len(pages) != 1 || pages[0].Width != 799 || pages[0].Height != 599 {
		t.Errorf("pages %d, erreur %v", len(pages), err)
	}
}

func TestOrient(t *testing.T) {
	// Image 3×2 : ABC / DEF.
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range 6 {
		src.SetRGBA(i%3, i/3, color.RGBA{R: uint8('A' + i), A: 255})
	}
	want := []string{"ABC/DEF", "CBA/FED", "FED/CBA", "DEF/ABC", "AD/BE/CF", "DA/EB/FC", "FC/EB/DA", "CF/BE/AD"}
	for i, w := range want {
		dst := orient(src, i+1)
		var rows []string
		for y := range dst.Bounds().Dy() {
			var row []byte
			for x := range dst.Bounds().Dx() {
				row = append(row, dst.RGBAAt(x, y).R)
			}
			rows = append(rows, string(row))
		}
		if got := strings.Join(rows, "/"); got != w {
			t.Errorf("orientation %d : %s, attendu %s", i+1, got, w)
		}
	}
}

func TestLoadTIFFTroisPages(t *testing.T) {
	pages := load(t, "trois-pages.tiff", Light)
	want := [][2]int{{100, 100}, {200, 100}, {100, 200}}
	if len(pages) != len(want) {
		t.Fatalf("%d pages, attendu %d", len(pages), len(want))
	}
	for i, p := range pages {
		if p.Format != "jpeg" || p.Width != want[i][0] || p.Height != want[i][1] {
			t.Errorf("page %d : %s %d×%d, attendu jpeg %d×%d", i+1, p.Format, p.Width, p.Height, want[i][0], want[i][1])
		}
		checkData(t, p)
	}
}

func loadBytes(t *testing.T, data []byte) error {
	t.Helper()
	pages, err := Load(bytes.Clone(data), Light)
	if err != nil && pages != nil {
		t.Error("des pages sont rendues avec une erreur")
	}
	return err
}

func TestLoadTIFFRefuses(t *testing.T) {
	// En-tête, puis une table vide qui se désigne elle-même.
	boucle := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 0, 0, 8, 0, 0, 0}
	horsFichier := binary.LittleEndian.AppendUint32([]byte{'I', 'I', 42, 0}, 0xFFFFFFF0)
	cases := map[string]struct {
		data []byte
		msg  string
	}{
		"BigTIFF":      {[]byte{'I', 'I', 43, 0, 8, 0, 0, 0}, "format non pris en charge (BigTIFF)"},
		"boucle":       {boucle, "TIFF abîmé"},
		"hors fichier": {horsFichier, "TIFF abîmé"},
	}
	for name, c := range cases {
		if err := loadBytes(t, c.data); err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s : erreur %v, attendu « %s »", name, err, c.msg)
		}
	}
}

func TestLoadFichierCasseOuVide(t *testing.T) {
	for _, file := range []string{"casse.jpg", "vide.jpg"} {
		if _, err := loadFile(fixture(file), Light); err == nil {
			t.Errorf("%s : aucune erreur", file)
		}
	}
}

// Un fichier coupé a un en-tête valide : il ne doit pas être repris tel quel.
func TestLoadFichierTronque(t *testing.T) {
	for _, file := range []string{"petit.jpg", "scan.png"} {
		data, err := os.ReadFile(fixture(file))
		if err != nil {
			t.Fatal(err)
		}
		if loadBytes(t, data[:len(data)/2]) == nil {
			t.Errorf("%s coupé : aucune erreur", file)
		}
	}
}

// pngHeader rend le début d'un PNG de w × h pixels, sans ses données : le décoder
// échouerait.
func pngHeader(w, h int) []byte {
	be := binary.BigEndian
	ihdr := []byte("IHDR")
	ihdr = be.AppendUint32(ihdr, uint32(w))
	ihdr = be.AppendUint32(ihdr, uint32(h))
	ihdr = append(ihdr, 8, 2, 0, 0, 0) // 8 bits, RVB
	png := be.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13)
	png = append(png, ihdr...)
	return be.AppendUint32(png, crc32.ChecksumIEEE(ihdr))
}

// Des fichiers minuscules qui annoncent 100 000 × 100 000 pixels : refusés sur
// l'en-tête, avant que le décodeur n'alloue l'image.
func TestLoadImageTropGrande(t *testing.T) {
	le := binary.LittleEndian
	tif := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 2, 0}
	for _, tag := range []uint16{256, 257} { // ImageWidth, ImageLength
		tif = le.AppendUint16(tif, tag)
		tif = le.AppendUint16(tif, 4) // LONG
		tif = le.AppendUint32(tif, 1)
		tif = le.AppendUint32(tif, 100_000)
	}
	tif = le.AppendUint32(tif, 0)

	for name, data := range map[string][]byte{"PNG": pngHeader(100_000, 100_000), "TIFF": tif} {
		if err := loadBytes(t, data); !errors.Is(err, ErrTooBig) {
			t.Errorf("%s : erreur %v, attendu ErrTooBig", name, err)
		}
	}
}

// Une image très allongée respecte la limite des pixels, mais la réduire prendrait 64
// octets par pixel de son grand côté : 6,4 Go pour 100 000 000 × 1. Elle est refusée sur
// son en-tête, dans les deux qualités : ces fichiers n'ont pas de données.
func TestLoadImageAllongee(t *testing.T) {
	memory(t, math.MaxUint64)
	for _, size := range [][2]int{{100_000_000, 1}, {1, 3_000_000}, {65_536, 1}, {1, 65_536}} {
		w, h := size[0], size[1]
		for name, data := range map[string][]byte{"PNG": pngHeader(w, h), "TIFF": tiffOf(1, w, h)} {
			for _, q := range []Quality{Light, Original} {
				if _, err := Load(bytes.Clone(data), q); !errors.Is(err, ErrTooBig) {
					t.Errorf("%s, %d × %d, qualité %d : erreur %v, attendu ErrTooBig", name, w, h, q, err)
				}
			}
		}
	}
}

func TestCheckSize(t *testing.T) {
	for _, c := range []struct {
		w, h int
		ok   bool
	}{
		{20_000, 10_000, true}, // 200 000 000 pixels
		{16_320, 12_240, true},
		{65_535, 3_051, true}, // 199 947 285 pixels
		{3_051, 65_535, true},
		{65_536, 1, false},
		{1, 65_536, false},
		{200_000_001, 1, false},
		{1 << 62, 4, false}, // le produit déborderait
		{0, 10, false},
		{10, 0, false},
	} {
		if err := checkSize(c.w, c.h); (err == nil) != c.ok {
			t.Errorf("checkSize(%d, %d) = %v", c.w, c.h, err)
		}
	}
}

func TestSupported(t *testing.T) {
	for _, ext := range []string{".jpg", ".JPG", ".jpeg", ".jfif", ".png", ".heic", ".heif", ".tif", ".tiff", ".bmp", ".gif", ".webp"} {
		if !Supported(ext) {
			t.Errorf("%s refusé", ext)
		}
	}
	for _, ext := range []string{".pdf", ".docx", ""} {
		if Supported(ext) {
			t.Errorf("%q accepté", ext)
		}
	}
}

// Une capture d'écran très longue resterait illisible si son grand côté était ramené à
// 2400 points : son petit côté en garde 1350. Rien ne change pour un A4 ou une
// photo.
func TestLightSize(t *testing.T) {
	for _, c := range []struct{ w, h, sw, sh int }{
		{2480, 3508, 1697, 2400}, // A4 à 300 points par pouce
		{4032, 3024, 2400, 1800},
		{4000, 2250, 2400, 1350}, // 16:9
		{3000, 1000, 3000, 1000},
		{1080, 12_000, 1080, 12_000},
		{1080, 24_000, 1080, 24_000},
		{24_000, 1080, 24_000, 1080},
		{1440, 12_000, 1350, 11_250},
		{4000, 1800, 3000, 1350},
		{800, 600, 800, 600},
		{65_535, 1, 2400, 1},
		{3000, 65_535, 569, 12_430}, // à 1350, la réduction prendrait 3 Go
		{65_535, 3000, 12_430, 569},
	} {
		if sw, sh := lightSize(c.w, c.h); sw != c.sw || sh != c.sh {
			t.Errorf("%d × %d : %d × %d, attendu %d × %d", c.w, c.h, sw, sh, c.sw, c.sh)
		}
	}
}

func TestLoadCaptureLongue(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 200, 6000)), nil); err != nil {
		t.Fatal(err)
	}
	pages, err := Load(b.Bytes(), Light)
	if err != nil || len(pages) != 1 || pages[0].Width != 200 || pages[0].Height != 6000 {
		t.Errorf("%d pages, %v", len(pages), err)
	}
}

// Une capture très longue garde ses 1350 points de large si la mémoire libre le permet ;
// sinon elle est réduite un peu plus, au lieu d'attendre. Un agrandissement, lui, doit
// tenir : un fax aux points non carrés attend la mémoire.
func TestLoadReductionSansMemoire(t *testing.T) {
	const w, h = 1440, 7000
	sw, sh := lightSize(w, h)
	need := scaleNeed(h, sw, sh)
	if need <= smallDecode {
		t.Fatal("l'essai ne dit rien : la mémoire n'est pas regardée")
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	for free, want := range map[uint64]image.Point{need: image.Pt(sw, sh), need - 1: image.Pt(1013, 4922)} {
		memory(t, free)
		pages, err := Load(b.Bytes(), Light)
		if err != nil || len(pages) != 1 || image.Pt(pages[0].Width, pages[0].Height) != want {
			t.Errorf("%d octets libres : %d pages, %v, attendu %v", free, len(pages), err, want)
		}
	}
	page := tags{256: {w}, 257: {h / 2}, 258: {8}, 259: {1}, 262: {1}, 277: {1}, 278: {h / 2}, 282: {204, 1}, 283: {68, 1}}
	memory(t, smallDecode)
	if _, err := Load(tiffPage(page, make([]byte, w*h/2)), Original); !errors.Is(err, ErrMemory) {
		t.Errorf("agrandissement : %v", err)
	}
}
