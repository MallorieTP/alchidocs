// Package plainfile ouvre des fichiers venus d'ailleurs sans jamais suivre un lien
// ni toucher à un fichier spécial (tube, appareil, prise), et les lit sans dépasser
// un poids donné.
package plainfile

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
)

var (
	ErrSpecial = errors.New("lien ou fichier spécial")
	ErrTooBig  = errors.New("fichier trop gros")
)

// Read lit tout le fichier, en une seule ouverture. S'il dépasse most octets, c'est
// ErrTooBig, et au plus un octet de trop a été lu.
func Read(path string, most int64) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > most {
		return nil, ErrTooBig
	}
	b := bytes.NewBuffer(make([]byte, 0, info.Size()+bytes.MinRead))
	if _, err := b.ReadFrom(io.LimitReader(f, most+1)); err != nil {
		return nil, err
	}
	if int64(b.Len()) > most { // il a grandi
		return nil, ErrTooBig
	}
	return b.Bytes(), nil
}

// Open ouvre un fichier ordinaire en lecture ; ErrSpecial si ce n'en est pas un.
func Open(path string) (*os.File, error) { return OpenFile(path, os.O_RDONLY, 0) }

// Lstat rend ce que le système dit de path, sans suivre de lien. Avec ErrSpecial,
// info est donnée aussi : ce n'est pas un fichier ordinaire, ou c'est un dossier.
func Lstat(path string) (info fs.FileInfo, err error) {
	if info, err = os.Lstat(path); err == nil {
		err = check(path, info)
	}
	return info, err
}
