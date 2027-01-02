package rendu

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// Windows produit un PNG. Le décoder dans le fils vérifie aussi la fin de l'image.
func encode(raw []byte, w, h int, o Options) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < w-1 || cfg.Height < h-1 || cfg.Width > w+8 || cfg.Height > h+8 || cfg.Width > MaxPixels/cfg.Height {
		return nil, ErrUnreadable
	}
	im, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrUnreadable
	}
	// Une unité de destination entière peut couvrir plusieurs pixels.
	if cfg.Width != w || cfg.Height != h {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), im, im.Bounds(), draw.Src, nil)
		im = dst
		if o.Format == "png" {
			var out bytes.Buffer
			if err := png.Encode(&out, im); err != nil {
				return nil, err
			}
			raw = out.Bytes()
		}
	}
	if o.Format == "jpeg" {
		var out bytes.Buffer
		if err := jpeg.Encode(&out, im, &jpeg.Options{Quality: o.Quality}); err != nil {
			return nil, err
		}
		// L'encodeur Go commence par SOI et ne pose pas d'en-tête JFIF.
		header := []byte{0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 2, 1, 0, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint16(header[12:], uint16(o.DPI))
		binary.BigEndian.PutUint16(header[14:], uint16(o.DPI))
		return insert(out.Bytes(), 2, header), nil
	}
	// Remplacer la densité de Windows sans recomprimer les pixels.
	var chunk [21]byte
	binary.BigEndian.PutUint32(chunk[:], 9)
	copy(chunk[4:], "pHYs")
	ppm := uint32((o.DPI*10000 + 127) / 254)
	binary.BigEndian.PutUint32(chunk[8:], ppm)
	binary.BigEndian.PutUint32(chunk[12:], ppm)
	chunk[16] = 1
	binary.BigEndian.PutUint32(chunk[17:], crc32.ChecksumIEEE(chunk[4:17]))
	for i := 8; i <= len(raw)-12; {
		n := binary.BigEndian.Uint32(raw[i:])
		if n > uint32(len(raw)-i-12) {
			return nil, ErrUnreadable
		}
		switch string(raw[i+4 : i+8]) {
		case "pHYs":
			if n != 9 {
				return nil, ErrUnreadable
			}
			copy(raw[i:], chunk[:])
			return raw, nil
		case "IDAT":
			return insert(raw, i, chunk[:]), nil
		}
		i += int(n) + 12
	}
	return nil, ErrUnreadable
}

func insert(data []byte, offset int, header []byte) []byte {
	data = append(data, make([]byte, len(header))...)
	copy(data[offset+len(header):], data[offset:])
	copy(data[offset:], header)
	return data
}
