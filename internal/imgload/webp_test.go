package imgload

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"testing"
)

// webpFiles : 32 × 32 points, noir en haut à gauche, blanc en haut à droite, rouge (200, 60,
// 50) en bas à gauche. Écrits par Pillow, sauf l'animé, de 8 × 8 points.
var webpFiles = map[string]string{
	"avec perte":              "UklGRlAAAABXRUJQVlA4IEQAAADwAgCdASogACAAPm0skkWkIqGYBABABsSgB2AAKg7asAD+/qVu//PeQ/iov/62kzQpkP//1Bn/lof+rQ/YU/8TWAAAAA==",
	"avec perte, transparent": "UklGRoAAAABXRUJQVlA4WAoAAAAQAAAAHwAAHwAAQUxQSBUAAAABDzD/ERFCIED4nxZAQET/J8BBaAEAVlA4IEQAAADwAgCdASogACAAPm0skkWkIqGYBABABsSgB2AAKg7asAD+/qVu//PeQ/iov/62kzQpkP//1Bn/lof+rQ/YU/8TWAAAAA==",
	"sans perte":              "UklGRj4AAABXRUJQVlA4TDEAAAAvH8AHABcgEEgS2x9rDYFAkr/ZVAsEkpz2Z3v+A38VkEnbxGRNzuv+iP4HVP1uG/wCAA==",
	"animé":                   "UklGRpQAAABXRUJQVlA4WAoAAAACAAAABwAABwAAQU5JTQYAAAAAAAAAAABBTk1GMAAAAAAAAAAAAAcAAAcAAAAAAAJWUDggGAAAADABAJ0BKggACAABQCYlpAADcAD+/TZoAEFOTUYwAAAAAAAAAAAABwAABwAAAAAAAFZQOCAYAAAANAEAnQEqCAAIAAAAJiWkAANwAP789AAA",
}

func webpFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(webpFiles[name])
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Un WebP avec perte range ses couleurs entre 16 et 235, que Go prend pour 0 à 255 : le
// blanc sortait gris, et le noir délavé.
func TestLoadWebPCouleurs(t *testing.T) {
	for _, name := range []string{"avec perte", "avec perte, transparent", "sans perte"} {
		pages, err := Load(webpFile(t, name), Light)
		if err != nil || len(pages) != 1 {
			t.Fatalf("%s : %d pages, %v", name, len(pages), err)
		}
		img, _, err := image.Decode(bytes.NewReader(pages[0].Data))
		if err != nil {
			t.Fatal(err)
		}
		for at, want := range map[image.Point][3]int{{X: 4, Y: 4}: {0, 0, 0}, {X: 28, Y: 4}: {255, 255, 255}, {X: 4, Y: 28}: {200, 60, 50}} {
			r, g, b, _ := img.At(at.X, at.Y).RGBA()
			for i, v := range []uint32{r, g, b} {
				if d := int(v>>8) - want[i]; d < -6 || d > 6 {
					t.Errorf("%s, %v : %d %d %d, attendu %v", name, at, r>>8, g>>8, b>>8, want)
					break
				}
			}
		}
	}
}

// Une variété que Go ne lit pas n'est pas un fichier illisible : elle s'ouvre ailleurs.
func TestLoadVarieteNonPriseEnCharge(t *testing.T) {
	bmp := func(bits, compression byte) []byte {
		data := make([]byte, 54+4*8*8)
		copy(data, "BM")
		data[10], data[14], data[18], data[22], data[26], data[28], data[30] = 54, 40, 8, 8, 1, bits, compression
		return data
	}
	if err := loadBytes(t, bmp(24, 0)); err != nil {
		t.Errorf("BMP ordinaire : %v", err)
	}
	for name, data := range map[string][]byte{
		"BMP en 16 bits":          bmp(16, 0),
		"BMP en 32 bits, masques": bmp(32, 3),
		"BMP compressé":           bmp(8, 1),
		"WebP animé":              webpFile(t, "animé"),
	} {
		if err := loadBytes(t, data); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s : %v", name, err)
		}
	}
	for name, data := range map[string][]byte{"BMP coupé": bmp(24, 0)[:100], "WebP coupé": webpFile(t, "avec perte")[:60]} {
		if err := loadBytes(t, data); err == nil || errors.Is(err, ErrUnsupported) {
			t.Errorf("%s : %v", name, err)
		}
	}
}
