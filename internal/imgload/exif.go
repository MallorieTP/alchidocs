package imgload

import (
	"bytes"
	"encoding/binary"
)

// exifOrientation rend l'orientation EXIF (1 à 8) d'un JPEG, 1 si elle est
// absente ou si le bloc EXIF est abîmé. Seule la première table est lue : rien
// ne suit une adresse d'une table à l'autre, donc rien ne peut boucler.
func exifOrientation(jpeg []byte) int {
	tiff := exifBlock(jpeg)
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 1
	}

	// La table : nombre d'entrées (2 octets), puis 12 octets par entrée.
	off := uint64(order.Uint32(tiff[4:]))
	if off+2 > uint64(len(tiff)) {
		return 1
	}
	count := uint64(order.Uint16(tiff[off:]))
	if off+2+12*count > uint64(len(tiff)) {
		return 1
	}
	entries := tiff[off+2 : off+2+12*count]
	for ; len(entries) > 0; entries = entries[12:] {
		if order.Uint16(entries) != 0x0112 {
			continue
		}
		// Un entier court (type 3), seul : la valeur est dans l'entrée.
		v := order.Uint16(entries[8:])
		if order.Uint16(entries[2:]) != 3 || order.Uint32(entries[4:]) != 1 || v < 1 || v > 8 {
			return 1
		}
		return int(v)
	}
	return 1
}

// exifBlock rend le contenu TIFF du premier segment APP1 « Exif » placé avant
// l'image, nil s'il n'y en a pas. Chaque tour avance d'au moins un octet.
func exifBlock(jpeg []byte) []byte {
	if len(jpeg) < 2 {
		return nil
	}
	for b := jpeg[2:]; len(b) >= 4 && b[0] == 0xFF; {
		marker := b[1]
		if marker == 0xFF { // octet de remplissage
			b = b[1:]
			continue
		}
		size := int(binary.BigEndian.Uint16(b[2:])) // compte ses deux octets
		if marker == 0xDA || size < 2 || 2+size > len(b) {
			return nil
		}
		if tiff, ok := bytes.CutPrefix(b[4:2+size], []byte("Exif\x00\x00")); marker == 0xE1 && ok {
			return tiff
		}
		b = b[2+size:]
	}
	return nil
}
