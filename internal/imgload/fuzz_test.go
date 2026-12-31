package imgload

import (
	"math"
	"slices"
	"testing"
	"time"
)

// Recherche par fichiers abîmés, un format à la fois :
//
//	go test -tags "noasm purego" -run '^$' -fuzz '^FuzzJPEG$' -fuzztime 5m -fuzzminimizetime 1x ./internal/imgload
//
// Sans -fuzzminimizetime, Go passe presque tout son temps à réduire ses trouvailles. Sans
// -fuzz, seuls les fichiers de départ sont essayés.

func FuzzJPEG(f *testing.F) { fuzzLoad(f, "petit.jpg", "tourne.jpg") }
func FuzzPNG(f *testing.F)  { fuzzLoad(f, "scan.png") }
func FuzzGIF(f *testing.F)  { fuzzLoad(f, "image.gif") }
func FuzzBMP(f *testing.F)  { fuzzLoad(f, "image.bmp") }
func FuzzTIFF(f *testing.F) { fuzzLoad(f, "trois-pages.tiff") }
func FuzzTIFFAutre(f *testing.F) { // ceux que x/image/tiff refuse
	for _, data := range otherTIFFs(f) {
		f.Add(data)
	}
	fuzzLoad(f)
}
func FuzzWebP(f *testing.F) { fuzzLoad(f, "image.webp") }
func FuzzHEIC(f *testing.F) {
	fuzzLoad(f, "iphone.heic", "iphone-debout.heic", "gris.heic", "tuiles-10bits-debut.heic")
}

// fuzzLoad abîme ces fichiers de testdata. Échec : une faute que Load ne rattrape pas, ou
// plus de 10 secondes pour un fichier. La mémoire permise est réduite : au plus 8 millions
// de pixels.
func fuzzLoad(f *testing.F, files ...string) {
	memory(f, math.MaxUint64)
	budget(f, smallDecode)
	old := DocumentCap
	DocumentCap = 64 << 20
	f.Cleanup(func() { DocumentCap = old })
	for _, name := range files {
		f.Add(read(f, name))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		guard := time.AfterFunc(10*time.Second, func() { panic("plus de 10 secondes pour un fichier") })
		defer guard.Stop()
		Load(slices.Clone(data), Light) // Load peut modifier ce qu'il reçoit
	})
}
