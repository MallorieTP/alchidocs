package plainfile

import (
	"errors"
	"io/fs"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

// OpenFile est os.OpenFile pour un fichier ordinaire. Un fichier « à la demande » de
// OneDrive en est un : il est ouvert comme les autres, et Windows le télécharge.
func OpenFile(path string, flag int, perm fs.FileMode) (*os.File, error) {
	before, err := Lstat(path)
	created := flag&os.O_CREATE != 0 && errors.Is(err, fs.ErrNotExist)
	if err != nil && !created {
		return nil, err
	}
	f, err := os.OpenFile(path, flag, perm)
	if err != nil || created {
		return f, err
	}
	// Remplacé entre les deux, peut-être par un lien.
	after, err := f.Stat()
	if err == nil && !os.SameFile(before, after) {
		err = &fs.PathError{Op: "open", Path: path, Err: errors.New("fichier remplacé entre-temps")}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// check n'emploie pas IsRegular : Go dit « irrégulier » un fichier « à la demande »
// de OneDrive ou de SharePoint, qui doit rester converti.
func check(path string, info fs.FileInfo) error {
	const special = fs.ModeSymlink | fs.ModeDir | fs.ModeDevice | fs.ModeCharDevice | fs.ModeNamedPipe | fs.ModeSocket
	if info.Mode()&special != 0 {
		return ErrSpecial
	}
	link, err := isLink(path, info)
	if err == nil && link {
		err = ErrSpecial
	}
	return err
}

// isLink reconnaît, parmi les points d'analyse de Windows, ceux qui mènent à un autre
// nom : lien symbolique et jonction. Les autres (fichier « à la demande », dédupliqué,
// compressé) sont de vrais fichiers.
func isLink(path string, info fs.FileInfo) (bool, error) {
	const nameSurrogate = 0x20000000
	if attributes(info)&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false, nil
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	var data windows.Win32finddata
	h, err := windows.FindFirstFile(p, &data)
	if err != nil {
		return false, &fs.PathError{Op: "FindFirstFile", Path: path, Err: err}
	}
	windows.FindClose(h)
	return data.Reserved0&nameSurrogate != 0, nil
}

func attributes(info fs.FileInfo) uint32 {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return 0
	}
	return data.FileAttributes
}

// IsLink dit si path est lui-même un lien ou une jonction.
func IsLink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	link, err := isLink(path, info)
	return err == nil && link
}

// IsFolder dit si path, dont info vient de Lstat, est un dossier, une jonction ou un
// lien vers un dossier. Le lien porte lui-même cette indication : il n'est pas suivi.
func IsFolder(_ string, info fs.FileInfo) bool {
	return info.IsDir() || attributes(info)&windows.FILE_ATTRIBUTE_DIRECTORY != 0
}
