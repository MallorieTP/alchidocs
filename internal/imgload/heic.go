package imgload

import (
	"bytes"
	"encoding/binary"
)

// eachBox appelle fn pour chaque boîte d'un HEIC : son nom (4 octets) et son contenu, pris
// dans b. Elle avance comme la bibliothèque, et s'arrête où celle-ci refuse le fichier.
func eachBox(b []byte, fn func(name, body []byte)) {
	for len(b) >= 8 {
		size, head := uint64(binary.BigEndian.Uint32(b)), uint64(8)
		switch size {
		case 0: // jusqu'à la fin du fichier
			size = uint64(len(b))
		case 1: // la taille suit, sur 8 octets
			if len(b) < 16 {
				return
			}
			size, head = binary.BigEndian.Uint64(b[8:]), 16
		}
		if size < head || size > uint64(len(b)) {
			return
		}
		fn(b[4:8], b[head:size])
		b = b[size:]
	}
}

// hideMovie cache à la bibliothèque la piste d'images d'un HEIC (« moov »). Elle ne la lit
// que s'il n'a pas d'image principale, et avec plusieurs goroutines, que le recover de Load
// ne voit pas. Un tel fichier est alors refusé sur son en-tête. data est modifié.
func hideMovie(data []byte) {
	eachBox(data, func(name, _ []byte) {
		if string(name) == "moov" {
			copy(name, "free")
		}
	})
}

// deepHEIC dit si une photo HEIC annonce plus de 8 bits par couleur. La bibliothèque ne le
// dit que d'une image en un seul bloc : découpée en tuiles, sa profondeur est dans la
// description des tuiles (« hvcC »).
func deepHEIC(data []byte) (deep bool) {
	eachBox(data, func(name, body []byte) {
		if string(name) != "meta" {
			return
		}
		_, tiles, _ := bytes.Cut(body, []byte("hvcC"))
		for tile := range bytes.SplitSeq(tiles, []byte("hvcC")) {
			// Profondeurs de la luminance et des couleurs, moins 8, sur 3 bits.
			deep = deep || len(tile) > 18 && (tile[17]|tile[18])&7 > 0
		}
	})
	return deep
}
