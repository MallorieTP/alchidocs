package imgload

import (
	"bytes"
	"compress/lzw"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/tiff"
)

// tags donne les valeurs d'une page de TIFF, entières ; 282 et 283 (résolution) sont
// écrites en fractions.
type tags map[uint16][]uint32

// tiffPages rend un TIFF d'une page par table ; les données de chacune sont ses blocs.
func tiffPages(pages ...struct {
	tags   tags
	blocks [][]byte
}) []byte {
	le := binary.LittleEndian
	data, link := []byte{'I', 'I', 42, 0, 0, 0, 0, 0}, 4
	for _, p := range pages {
		all := maps.Clone(p.tags)
		offsets, counts := uint16(273), uint16(279)
		if all[322] != nil { // en tuiles
			offsets, counts = 324, 325
		}
		for _, b := range p.blocks {
			all[offsets] = append(all[offsets], uint32(len(data)))
			all[counts] = append(all[counts], uint32(len(b)))
			data = append(data, b...)
		}
		var table []byte
		for _, tag := range slices.Sorted(maps.Keys(all)) {
			kind, count, raw := uint16(3), uint32(len(all[tag])), []byte{}
			switch tag {
			case 256, 257, 273, 278, 279, 322, 323, 324, 325:
				kind = 4
			case 282, 283:
				kind, count = 5, 1
			case 347: // JPEGTables : des octets
				kind = 7
			}
			for _, v := range all[tag] {
				switch kind {
				case 3:
					raw = le.AppendUint16(raw, uint16(v))
				case 7:
					raw = append(raw, byte(v))
				default:
					raw = le.AppendUint32(raw, v)
				}
			}
			table = le.AppendUint32(le.AppendUint16(le.AppendUint16(table, tag), kind), count)
			if len(raw) > 4 {
				table = le.AppendUint32(table, uint32(len(data)))
				data = append(data, raw...)
			} else {
				table = append(table, append(raw, 0, 0, 0, 0)[:4]...)
			}
		}
		le.PutUint32(data[link:], uint32(len(data)))
		data = append(le.AppendUint16(data, uint16(len(all))), table...)
		link = len(data)
		data = append(data, 0, 0, 0, 0)
	}
	return data
}

// blockSize rend, dans le fichier, la valeur de l'entrée tag du TIFF d'une page : la taille
// de son seul morceau (279, ou 325 en tuiles).
func blockSize(data []byte, tag uint16) []byte {
	entry := binary.LittleEndian.AppendUint16(nil, tag)
	return data[bytes.LastIndex(data, append(entry, 4, 0, 1, 0, 0, 0))+8:]
}

// overstated fait annoncer 100 000 valeurs à l'entrée tag, d'une seule valeur courte : les
// décodeurs lisent les 32 premières, ajoutées à la fin du fichier, et oublient les autres.
func overstated(data []byte, tag, value uint16) []byte {
	le := binary.LittleEndian
	entry := data[bytes.LastIndex(data, append(le.AppendUint16(nil, tag), 3, 0, 1, 0, 0, 0)):]
	le.PutUint32(entry[4:], 100_000)
	le.PutUint32(entry[8:], uint32(len(data)))
	for range 32 {
		data = le.AppendUint16(data, value)
	}
	return data
}

func tiffPage(t tags, blocks ...[]byte) []byte {
	return tiffPages(struct {
		tags   tags
		blocks [][]byte
	}{t, blocks})
}

// bits range des codes « 0101 » en octets.
func bits(codes string) (packed []byte) {
	codes = strings.ReplaceAll(codes, " ", "")
	for codes += strings.Repeat("0", 7); len(codes) >= 8; codes = codes[8:] {
		var b byte
		for _, c := range codes[:8] {
			b = b<<1 | byte(c-'0')
		}
		packed = append(packed, b)
	}
	return packed
}

// jpegOf encode en JPEG une image de 32 × 32 points : la moitié gauche de couleur left, la
// droite blanche.
func jpegOf(t testing.TB, img draw.Image, left color.Color) []byte {
	t.Helper()
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, 16, 32), image.NewUniform(left), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var (
	square = image.Rect(0, 0, 32, 32)
	blue   = color.RGBA{20, 40, 200, 255}
)

// plain rend 32 × 32 points faits de left à gauche et de right à droite.
func plain(left, right []byte) []byte {
	return bytes.Repeat(slices.Concat(bytes.Repeat(left, 16), bytes.Repeat(right, 16)), 32)
}

// with ajoute ces valeurs à celles d'une page de 32 × 32 points.
func with(more tags) tags {
	t := tags{256: {32}, 257: {32}, 278: {32}}
	maps.Copy(t, more)
	return t
}

// otherTIFFs rend des TIFF que x/image/tiff refuse et que l'autre décodeur lit : foncé (ou
// bleu) à gauche, blanc à droite.
func otherTIFFs(t testing.TB) map[string][]byte {
	const line = "00110101 0000010111 101010" // aucun blanc, 16 points noirs, 16 blancs
	const eol = "000000000001"                // fin de ligne ; Windows n'en met que trois à la fin, pas six
	var packed bytes.Buffer
	w := lzw.NewWriter(&packed, lzw.MSB, 8)
	w.Write(plain([]byte{0}, []byte{255}))
	w.Close()
	grey, colors := jpegOf(t, image.NewGray(square), color.Black), jpegOf(t, image.NewRGBA(square), blue)
	return map[string][]byte{
		"JPEG gris":             tiffPage(with(tags{258: {8}, 259: {7}, 262: {1}, 277: {1}}), grey),
		"JPEG en couleurs":      tiffPage(with(tags{258: {8, 8, 8}, 259: {7}, 262: {6}, 277: {3}, 530: {2, 2}}), colors),
		"G3 de Windows":         tiffPage(with(tags{258: {1}, 259: {3}, 262: {0}, 277: {1}}), bits(strings.Repeat(eol+line, 32)+eol+eol+eol)),
		"RLE":                   tiffPage(with(tags{258: {1}, 259: {2}, 262: {0}, 277: {1}}), bytes.Repeat(bits(line), 32)),
		"CMJN":                  tiffPage(with(tags{258: {8, 8, 8, 8}, 259: {1}, 262: {5}, 277: {4}}), plain([]byte{230, 215, 0, 55}, make([]byte, 4))),
		"CMJN en tuiles":        tiffPage(tags{256: {32}, 257: {32}, 258: {8, 8, 8, 8}, 259: {1}, 262: {5}, 277: {4}, 322: {32}, 323: {32}}, plain([]byte{230, 215, 0, 55}, make([]byte, 4))),
		"LZW sans fin, en gris": tiffPage(with(tags{258: {8}, 259: {5}, 262: {1}, 277: {1}}), packed.Bytes()[:packed.Len()-1]),
	}
}

// Des numériseurs, des fax et Windows écrivent des TIFF que x/image/tiff refuse. Ils sont
// lus par un autre décodeur, avec leurs vraies couleurs.
func TestLoadTIFFAutreDecodeur(t *testing.T) {
	memory(t, math.MaxUint64)
	for name, data := range otherTIFFs(t) {
		if _, err := tiff.Decode(bytes.NewReader(data)); err == nil {
			t.Errorf("%s : l'essai ne dit rien, x/image/tiff lit ce fichier", name)
		}
		pages, err := Load(bytes.Clone(data), Light)
		if err != nil || len(pages) != 1 {
			t.Errorf("%s : %d pages, %v", name, len(pages), err)
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(pages[0].Data))
		if err != nil {
			t.Fatal(err)
		}
		left, right := color.RGBAModel.Convert(img.At(6, 16)).(color.RGBA), color.RGBAModel.Convert(img.At(26, 16)).(color.RGBA)
		want := color.RGBA{0, 0, 0, 255}
		if strings.Contains(name, "couleurs") || strings.Contains(name, "CMJN") {
			want = blue
		}
		for _, d := range []int{int(left.R) - int(want.R), int(left.G) - int(want.G), int(left.B) - int(want.B), int(min(right.R, right.G, right.B)) - 255} {
			if d < -12 || d > 12 {
				t.Errorf("%s : %v à gauche, %v à droite", name, left, right)
				break
			}
		}
	}
}

// adobeRGB dit d'un JPEG que ses données sont en RVB, comme l'écrit Adobe.
func adobeRGB(data []byte) []byte {
	return slices.Concat(data[:2], []byte("\xFF\xEE\x00\x0EAdobe\x00\x64\x00\x00\x00\x00\x00"), data[2:])
}

// Une image aux couleurs fausses vaut un refus : l'autre décodeur rendrait celles-ci sans
// se plaindre.
func TestLoadTIFFCouleursIncertaines(t *testing.T) {
	memory(t, math.MaxUint64)
	grey, colors := jpegOf(t, image.NewGray(square), color.Black), jpegOf(t, image.NewRGBA(square), blue)
	raw := func(n int) []byte { return bytes.Repeat([]byte{200}, n*32*32) }
	rgb := tags{258: {8, 8, 8}, 259: {7}, 262: {2}, 277: {3}}
	if err := loadBytes(t, tiffPage(with(rgb), adobeRGB(colors))); err != nil {
		t.Errorf("JPEG qui se dit en RVB : %v", err)
	}
	for name, data := range map[string][]byte{
		"JPEG en YCbCr dit RVB":                    tiffPage(with(rgb), colors),
		"JPEG gris, blanc à 0":                     tiffPage(with(tags{258: {8}, 259: {7}, 262: {0}, 277: {1}}), grey),
		"JPEG en couleurs dit gris":                tiffPage(with(tags{258: {8}, 259: {7}, 262: {1}, 277: {1}}), colors),
		"JPEG dit CMJN":                            tiffPage(with(tags{258: {8, 8, 8, 8}, 259: {7}, 262: {5}, 277: {4}}), adobeRGB(colors)),
		"JPEG en YCbCr dit RVB, adresse en octets": bytes.Replace(tiffPage(with(rgb), colors), []byte{0x11, 1, 4, 0, 1}, []byte{0x11, 1, 1, 0, 1}, 1),
		"CMJN et une couleur de plus":              tiffPage(with(tags{258: {8, 8, 8, 8, 8}, 259: {1}, 262: {5}, 277: {5}, 338: {0}}), raw(5)),
		"RVB et un canal inconnu":                  tiffPage(with(tags{258: {8, 8, 8, 8}, 259: {1}, 262: {2}, 277: {4}, 338: {0}}), raw(4)),
		"gris transparent":                         tiffPage(with(tags{258: {8, 8}, 259: {1}, 262: {1}, 277: {2}, 338: {2}}), raw(2)),
		"gris sur 4 bits":                          tiffPage(with(tags{258: {4}, 259: {1}, 262: {1}, 277: {1}}), raw(1)),
		"RLE, noir à 0":                            tiffPage(with(tags{258: {1}, 259: {2}, 262: {1}, 277: {1}}), bytes.Repeat(bits("00110101 0000010111 101010"), 32)),
		"plans séparés, CMJN":                      tiffPage(with(tags{258: {8, 8, 8, 8}, 259: {1}, 262: {5}, 277: {4}, 284: {2}}), raw(4)),
		"plans séparés, grandes tuiles":            tiffPage(tags{256: {16}, 257: {8}, 258: {8, 8, 8}, 259: {1}, 262: {2}, 277: {3}, 284: {2}, 322: {32}, 323: {32}}, raw(1), raw(1), raw(1)),
		"JPEG en YCbCr dit RVB, trop de valeurs":   overstated(tiffPage(with(rgb), colors), 259, 7),
		"différences, sans compression":            tiffPage(with(tags{258: {8}, 259: {1}, 262: {1}, 277: {1}, 317: {2}}), raw(1)),
		"différences, PackBits":                    tiffPage(with(tags{258: {8}, 259: {32773}, 262: {1}, 277: {1}, 317: {2}}), bytes.Repeat([]byte{225, 200}, 32)),
		"différences, CMJN":                        tiffPage(with(tags{258: {8, 8, 8, 8}, 259: {1}, 262: {5}, 277: {4}, 317: {2}}), raw(4)),
		"bits à l'envers, sans compression":        tiffPage(with(tags{258: {1}, 259: {1}, 262: {1}, 266: {2}, 277: {1}}), raw(1)),
		"bits à l'envers, PackBits":                tiffPage(with(tags{258: {1}, 259: {32773}, 262: {1}, 266: {2}, 277: {1}}), bytes.Repeat([]byte{253, 200}, 32)),
		"encres autres que CMJN":                   tiffPage(with(tags{258: {8, 8, 8, 8}, 259: {1}, 262: {5}, 277: {4}, 332: {2}}), raw(4)),
		"compression inconnue":                     tiffPage(with(tags{258: {8}, 259: {34925}, 262: {1}, 277: {1}}), raw(1)),
	} {
		if err := loadBytes(t, data); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s : %v", name, err)
		}
	}
}

// sharedTIFF rend un TIFF de 1 000 lignes, chacune un morceau, qui désignent toutes les mêmes
// 100 Ko : le décodeur en lirait 100 Mo.
func sharedTIFF(t tags) []byte {
	const rows, size = 1000, 100_000
	maps.Copy(t, tags{256: {32}, 257: {rows}, 259: {8}, 278: {1}, 273: slices.Repeat([]uint32{8}, rows-1), 279: slices.Repeat([]uint32{size}, rows-1)})
	return tiffPage(t, make([]byte, size))
}

// Les contrôles valent aussi pour l'autre décodeur, avant qu'il ne décode : ces fichiers
// donneraient sinon une autre erreur, ou l'occuperaient longtemps.
func TestLoadTIFFAutreDecodeurPiege(t *testing.T) {
	memory(t, math.MaxUint64)
	grey := tags{258: {8}, 259: {7}, 262: {1}, 277: {1}}
	jpeg := jpegOf(t, image.NewGray(square), color.Black)
	scans := tags{256: {2048}, 257: {1952}, 258: {8}, 259: {7}, 262: {1}, 277: {1}, 278: {1952}}
	many := make([][]byte, 32)
	for i := range many {
		many[i] = jpeg
	}
	page := struct {
		tags   tags
		blocks [][]byte
	}{tags{256: {8}, 257: {250}, 258: {8}, 259: {7}, 262: {1}, 277: {1}, 278: {1}}, slices.Repeat([][]byte{jpeg}, 250)}
	outside := tiffPage(with(grey), jpeg)
	binary.LittleEndian.PutUint32(blockSize(outside, 279), 1<<30)
	big := func(t tags) tags {
		t[256], t[257], t[278] = []uint32{12_000}, []uint32{10_000}, []uint32{10_000}
		return t
	}
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"balayages":                  {tiffPage(maps.Clone(scans), scansJPEG(5)), ErrUnsupported},
		"balayages, trop de valeurs": {overstated(tiffPage(maps.Clone(scans), scansJPEG(1000)), 259, 7), ErrUnsupported},
		"morceaux": {tiffPages(slices.Repeat([]struct {
			tags   tags
			blocks [][]byte
		}{page}, 401)...), ErrUnsupported},
		"tuiles qui dépassent":       {tiffPage(tags{256: {1}, 257: {32_000}, 258: {8}, 259: {7}, 262: {1}, 277: {1}, 322: {1_000_000}, 323: {1000}}, many...), ErrUnsupported},
		"budget":                     {tiffPage(big(maps.Clone(grey)), jpeg), ErrOverBudget},
		"données hors fichier":       {outside, errTIFF},
		"données partagées":          {sharedTIFF(tags{258: {8, 8, 8, 8}, 262: {5}, 277: {4}}), errTIFF},
		"données partagées, en gris": {sharedTIFF(tags{258: {8}, 262: {1}, 277: {1}}), errTIFF},
	} {
		budget(t, SoftMemoryCap)
		if err := loadBytes(t, c.data); !errors.Is(err, c.want) {
			t.Errorf("%s : %v", name, err)
		}
	}
}

// Coupé en route, un TIFF que lit l'autre décodeur est refusé, jamais rendu en partie.
func TestLoadTIFFAutreDecodeurCoupe(t *testing.T) {
	memory(t, math.MaxUint64)
	for name, data := range otherTIFFs(t) {
		tag := uint16(279)
		if strings.Contains(name, "tuiles") {
			tag = 325
		}
		size := blockSize(data, tag)
		n := binary.LittleEndian.Uint32(size)
		for _, cut := range []uint32{n / 4, n / 2, n * 3 / 4} {
			binary.LittleEndian.PutUint32(size, cut)
			if err := loadBytes(t, data); err == nil {
				t.Errorf("%s : %d octets sur %d, accepté", name, cut, n)
			}
		}
	}
}

// Un fax G3 ou G4 range des traits de points à 1 dans un fond à 0 ; comme pour tout TIFF,
// c'est l'entrée 262 qui dit lequel est noir. Avec « noir à 0 », il sortait en négatif.
func TestLoadTIFFFaxNoirAZero(t *testing.T) {
	const eol, line = "000000000001", "00110101 0000010111 101010" // 16 points à 1, 16 à 0
	for name, c := range map[string]struct {
		compression uint32
		block       []byte
	}{
		"sans compression": {1, bytes.Repeat([]byte{255, 255, 0, 0}, 32)},
		"G3":               {3, bits(strings.Repeat(eol+line, 32) + strings.Repeat(eol, 6))},
		"G3 de Windows":    {3, bits(strings.Repeat(eol+line, 32) + strings.Repeat(eol, 3))},
		"G4":               {4, bits("001 00110101 0000010111 1" + strings.Repeat("111", 31) + eol + eol)},
	} {
		for photometric, dark := range []bool{true, false} { // foncé à gauche, clair à droite
			data := tiffPage(with(tags{258: {1}, 259: {c.compression}, 262: {uint32(photometric)}, 277: {1}}), c.block)
			pages, err := Load(data, Light)
			if err != nil || len(pages) != 1 {
				t.Errorf("%s, %d : %d pages, %v", name, photometric, len(pages), err)
				continue
			}
			img, _, err := image.Decode(bytes.NewReader(pages[0].Data))
			if err != nil {
				t.Fatal(err)
			}
			left, _, _, _ := img.At(6, 16).RGBA()
			right, _, _, _ := img.At(26, 16).RGBA()
			if (left < right) != dark {
				t.Errorf("%s, %d : %d à gauche, %d à droite", name, photometric, left>>8, right>>8)
			}
		}
	}
}

// Un fax ordinaire a deux fois moins de lignes que de colonnes au pouce : sans en tenir
// compte, une page A4 sortait couchée, et son texte écrasé. Une résolution absurde, ou qui
// ferait une image hors limites, est ignorée.
func TestLoadTIFFPointsNonCarres(t *testing.T) {
	memory(t, math.MaxUint64)
	for name, c := range map[string]struct {
		w, h int
		res  tags
		q    Quality
		want image.Point
	}{
		"fax ordinaire":         {1728, 1145, tags{282: {204, 1}, 283: {98, 1}}, Light, image.Pt(1728, 2383)},
		"fax ordinaire, entier": {1728, 1145, tags{282: {204, 1}, 283: {98, 1}}, Original, image.Pt(1728, 2383)},
		"en largeur":            {100, 200, tags{282: {100, 1}, 283: {400, 2}}, Light, image.Pt(200, 200)},
		"points carrés":         {100, 200, tags{282: {300, 1}, 283: {600, 2}}, Light, image.Pt(100, 200)},
		"presque carrés":        {100, 200, tags{282: {299_999, 1000}, 283: {300, 1}}, Light, image.Pt(100, 200)},
		"une seule":             {100, 200, tags{282: {300, 1}}, Light, image.Pt(100, 200)},
		"nulle":                 {100, 200, tags{282: {0, 1}, 283: {300, 1}}, Light, image.Pt(100, 200)},
		"divisée par 0":         {100, 200, tags{282: {300, 0}, 283: {300, 1}}, Light, image.Pt(100, 200)},
		"absurde":               {100, 200, tags{282: {600, 1}, 283: {100, 1}}, Light, image.Pt(100, 200)},
		"trop longue":           {10, 40_000, tags{282: {200, 1}, 283: {100, 1}}, Original, image.Pt(10, 40_000)},
	} {
		page := tags{256: {uint32(c.w)}, 257: {uint32(c.h)}, 258: {8}, 259: {1}, 262: {1}, 277: {1}, 278: {uint32(c.h)}}
		maps.Copy(page, c.res)
		pages, err := Load(tiffPage(page, bytes.Repeat([]byte{200}, c.w*c.h)), c.q)
		if err != nil || len(pages) != 1 {
			t.Errorf("%s : %d pages, %v", name, len(pages), err)
			continue
		}
		if got := image.Pt(pages[0].Width, pages[0].Height); got != c.want {
			t.Errorf("%s : %v, attendu %v", name, got, c.want)
		}
		checkData(t, pages[0])
	}
}
