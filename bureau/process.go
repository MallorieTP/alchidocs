package main

import (
	"encoding/binary"
	"errors"
	"io"
	"time"

	"alchidocs/internal/imgload"
)

// Seul cet indicateur est transmis, jamais le nom de la police.
const fontWarning byte = 1
const aux = "bureau-auxiliaire"
const timeout = 60 * time.Second
const MaxInput = 20 << 20
const MaxOutput = 50 << 20

func protocol(in io.Writer, out io.Reader, data []byte) ([]byte, error) {
	var cap uint64
	if binary.Read(out, binary.LittleEndian, &cap) != nil || cap == 0 || cap > imgload.MemoryCap {
		return nil, errors.New("isolation ou plafond mémoire non confirmé")
	}
	if binary.Write(in, binary.LittleEndian, uint32(len(data))) != nil {
		return nil, errors.New("auxiliaire arrêté avant envoi")
	}
	if _, err := in.Write(data); err != nil {
		return nil, errors.New("auxiliaire arrêté pendant l’envoi")
	}
	pdf, err := io.ReadAll(io.LimitReader(out, MaxOutput+1))
	if err != nil || len(pdf) > MaxOutput {
		return nil, errors.New("réponse illisible ou supérieure à 50 Mio")
	}
	return pdf, nil
}
