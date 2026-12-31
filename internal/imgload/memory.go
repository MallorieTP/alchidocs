package imgload

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"runtime"
	"runtime/debug"
)

// ErrMemory : la mémoire libre ne suffit pas pour décoder l'image. Le fichier
// n'est pas en cause.
var ErrMemory = errors.New("mémoire insuffisante")

// ErrOverBudget : l'image demanderait plus de mémoire que le programme n'a le droit
// d'en prendre. Elle est refusée pour de bon.
var ErrOverBudget = errors.New("image trop grande pour la mémoire permise")

// ErrDocumentCap : les pages d'un document pèsent, réunies, plus que DocumentCap. Il est
// refusé pour de bon.
var ErrDocumentCap = errors.New("document trop lourd pour la mémoire permise")

const (
	// MemoryCap est la mémoire que le programme se permet : sous Windows, le système la
	// refuse au-delà ; sous Linux, la limite du processus est 1 Go plus haut (hardMemoryCap,
	// dans cmd/alchidocs). À partir de SoftMemoryCap, Go rend la mémoire plus tôt.
	MemoryCap     = 4 << 30
	SoftMemoryCap = MemoryCap - 512<<20

	// Octets par pixel, du décodage au PDF, et part fixe : au-dessus des mesures
	// (pour les plus grandes images, environ 9 octets par pixel en 8 bits par
	// couleur, 27 en 16 bits, 29 pour un JPEG progressif en CMJN). Un JPEG
	// progressif compte donc comme une image en 16 bits.
	pixelCost8  = 16
	pixelCost16 = 32
	fixedCost   = 128 << 20

	smallDecode = 256 << 20 // en dessous, la mémoire n'est pas regardée
)

// AvailableMemory rend la mémoire disponible, en octets ; les tests la
// remplacent.
var AvailableMemory = availableMemory

// UsedMemory rend la mémoire que le programme occupe déjà, en octets ; les tests la
// remplacent.
var UsedMemory = usedMemory

// usedMemory rend la mémoire que Go a prise au système et ne lui a pas rendue : ce que
// compte aussi debug.SetMemoryLimit, et presque tout ce que Windows compte contre le
// plafond.
func usedMemory() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.Sys - m.HeapReleased
}

// freeMemory rend la plus petite des deux réserves : ce qui reste à la machine, et ce qui
// reste au programme avant son plafond.
func freeMemory() uint64 {
	return min(AvailableMemory(), MemoryBudget-min(UsedMemory(), MemoryBudget))
}

// MemoryBudget est le besoin estimé au-delà duquel une image est refusée ; les tests le
// remplacent.
var MemoryBudget uint64 = SoftMemoryCap

// DocumentCap est le poids permis, en octets, pour les pages d'un même document : les
// réunir en un PDF prend plusieurs fois ce poids. Les tests le remplacent.
var DocumentCap int64 = 512 << 20

// memoryNeed estime la mémoire que demande une image. heavy : compter le plus grand
// coût, quel que soit le modèle de couleur.
func memoryNeed(cfg image.Config, heavy bool) uint64 {
	cost := pixelCost(cfg.ColorModel)
	if heavy {
		cost = pixelCost16
	}
	return uint64(cfg.Width)*uint64(cfg.Height)*cost + fixedCost
}

// checkMemory refuse une grande image que la mémoire libre ne permet pas de
// décoder : Go ne se remet pas d'un manque de mémoire, tout le lancement serait
// perdu. Au-delà du budget, elle est refusée quelle que soit la mémoire libre.
func checkMemory(cfg image.Config, heavy bool) error {
	need := memoryNeed(cfg, heavy)
	if need > MemoryBudget {
		return ErrOverBudget
	}
	return checkFree(need)
}

// checkFree dit si la mémoire libre permet d'en prendre encore autant.
func checkFree(need uint64) error {
	if need <= smallDecode || need <= freeMemory() {
		return nil
	}
	// Go garde un moment la mémoire des images précédentes : la rendre, puis
	// regarder à nouveau.
	debug.FreeOSMemory()
	if need <= freeMemory() {
		return nil
	}
	return ErrMemory
}

// pixelCost distingue 8 et 16 bits par couleur ; un modèle inconnu compte pour 16.
func pixelCost(m color.Model) uint64 {
	if _, ok := m.(color.Palette); ok { // une palette ne se compare pas avec ==
		return pixelCost8
	}
	switch m {
	case color.RGBAModel, color.NRGBAModel, color.GrayModel, color.AlphaModel,
		color.YCbCrModel, color.NYCbCrAModel, color.CMYKModel:
		return pixelCost8
	}
	return pixelCost16
}

// progressive dit si un JPEG est progressif : Go garde alors tous ses
// coefficients en mémoire, ce que le modèle de couleur ne montre pas. Les segments
// sont suivis comme le fait le décodeur de Go, jusqu'au premier début d'image ; chaque
// tour avance d'au moins un octet. Un fichier dont les segments ne se suivent pas compte comme progressif.
func progressive(jpeg []byte) bool {
	if len(jpeg) < 2 {
		return true
	}
	for b := jpeg[2:]; len(b) >= 4 && b[0] == 0xFF; {
		marker := b[1]
		switch marker {
		case 0xFF: // octet de remplissage
			b = b[1:]
			continue
		case 0x00, 0x01, 0xD0, 0xD1, 0xD2, 0xD3, 0xD4, 0xD5, 0xD6, 0xD7: // sans longueur
			b = b[2:]
			continue
		case 0xC2, 0xC6, 0xCA, 0xCE: // début d'image progressive
			return true
		case 0xC0, 0xC1, 0xC3, 0xC5, 0xC7, 0xC9, 0xCB, 0xCD, 0xCF: // autre début d'image
			return false
		case 0xD9, 0xDA: // fin, ou données de l'image : aucun début trouvé
			return true
		}
		size := int(binary.BigEndian.Uint16(b[2:])) // compte ses deux octets
		if size < 2 || 2+size > len(b) {
			return true
		}
		b = b[2+size:]
	}
	return true
}

// maxScans est le nombre de balayages accepté dans un JPEG ; un progressif ordinaire en a
// une dizaine.
const maxScans = 100

// tooManyScans dit si un JPEG a plus de maxScans balayages : Go relit toute l'image à
// chacun, et une dizaine d'octets suffit à en ajouter un. Le fichier est suivi jusqu'à la
// fin de l'image comme le fait le décodeur de Go, qui saute ce qui n'est pas un marqueur ;
// chaque tour avance d'au moins un octet.
func tooManyScans(jpeg []byte) bool { return scansOver(jpeg, maxScans) }

// scansOver dit si un JPEG a plus de limit balayages.
func scansOver(jpeg []byte, limit int) bool {
	scans := 0
	for b := jpeg[min(2, len(jpeg)):]; ; {
		i := bytes.IndexByte(b, 0xFF)
		if i < 0 || len(b) < i+4 {
			return false
		}
		b = b[i:]
		switch marker := b[1]; {
		case marker == 0xFF: // octet de remplissage
			b = b[1:]
			continue
		case marker == 0x00 || marker >= 0xD0 && marker <= 0xD7: // sans longueur
			b = b[2:]
			continue
		case marker == 0xD9: // fin de l'image
			return false
		case marker == 0xDA:
			if scans++; scans > limit {
				return true
			}
		}
		size := int(binary.BigEndian.Uint16(b[2:])) // compte ses deux octets
		if size < 2 || 2+size > len(b) {
			return false // le décodeur s'arrête là aussi
		}
		b = b[2+size:]
	}
}
