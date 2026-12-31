//go:build !windows

package plainfile

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// OpenFile est os.OpenFile pour un fichier ordinaire. O_NOFOLLOW refuse un lien (il ne
// regarde que la fin du chemin : un dossier peut en être un), O_NONBLOCK évite
// d'attendre sans fin devant un tube. Le contrôle porte sur le fichier ouvert : entre
// un Lstat et une ouverture, il pourrait être remplacé.
func OpenFile(path string, flag int, perm fs.FileMode) (*os.File, error) {
	f, err := os.OpenFile(path, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, perm)
	switch {
	case errors.Is(err, syscall.ELOOP) && IsLink(path), errors.Is(err, syscall.ENXIO): // ENXIO : prise, ou tube sans lecteur
		return nil, ErrSpecial
	case err != nil:
		return nil, err
	}
	info, err := f.Stat()
	if err == nil {
		err = check(path, info)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func check(_ string, info fs.FileInfo) error {
	if !info.Mode().IsRegular() {
		return ErrSpecial
	}
	return nil
}

// IsLink dit si path est lui-même un lien.
func IsLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

// IsFolder dit si path, dont info vient de Lstat, est un dossier ou un lien vers un
// dossier.
func IsFolder(path string, info fs.FileInfo) bool {
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Stat(path)
		return err == nil && target.IsDir()
	}
	return info.IsDir()
}
