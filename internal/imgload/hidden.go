package imgload

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
)

// withoutHiddenData retire d'un JPEG, sans le réencoder, ce qui n'est pas l'image : EXIF
// (lieu, date, appareil, propriétaire, miniature), XMP, IPTC, profils, commentaires, et ce
// qui suit la fin. ok est faux si le fichier n'est pas une simple suite de segments : le
// décodeur saute ce qui les sépare, et ne le découperait pas comme ici. data est réécrit
// sur place, jamais plus loin que ce qui est lu ; chaque tour avance d'au moins un octet.
func withoutHiddenData(data []byte) (clean []byte, ok bool) {
	if len(data) < 2 {
		return nil, false
	}
	clean = data[:2]
	for b := data[2:]; len(b) >= 2 && b[0] == 0xFF; {
		marker := b[1]
		switch {
		case marker == 0xFF: // octet de remplissage
			b = b[1:]
			continue
		case marker == 0xD9: // fin de l'image
			return append(clean, b[:2]...), true
		case marker < 0xC0 || len(b) < 4: // « FF 00 », marqueur inconnu, ou fichier coupé
			return nil, false
		case marker >= 0xD0 && marker <= 0xD7: // sans longueur
			clean = append(clean, b[:2]...)
			b = b[2:]
			continue
		}
		end := 2 + int(binary.BigEndian.Uint16(b[2:])) // la taille compte ses deux octets
		if end < 4 || end > len(b) {
			return nil, false
		}
		content := b[4:end]
		if marker == 0xDA { // les données de l'image suivent : FF n'y précède que 00, ou D0 à D7
			for end+1 < len(b) && (b[end] != 0xFF || b[end+1] == 0x00 || b[end+1] >= 0xD0 && b[end+1] <= 0xD7) {
				end++
			}
		}
		adobe := marker == 0xEE && bytes.HasPrefix(content, []byte("Adobe"))                         // dit comment lire les couleurs
		jfif := marker == 0xE0 && bytes.HasPrefix(content, []byte("JFIF\x00")) && len(content) == 14 // sans miniature
		switch {
		case adobe && len(content) != 12: // il porte autre chose
			return nil, false
		case adobe || jfif || marker < 0xE0:
			clean = append(clean, b[:end]...)
		}
		b = b[end:]
	}
	return nil, false // pas de fin
}

// announces dit si un JPEG annonce bien cette image : mêmes dimensions, mêmes couleurs.
func announces(data []byte, img image.Image) bool {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	return err == nil && image.Pt(cfg.Width, cfg.Height) == img.Bounds().Size() && cfg.ColorModel == img.ColorModel()
}
