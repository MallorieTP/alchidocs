package watch

import (
	"io/fs"
	"time"

	"golang.org/x/sys/windows"
)

// hide cache la marque dans l'Explorateur, si possible.
func hide(path string) {
	if p, err := windows.UTF16PtrFromString(path); err == nil {
		_ = windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_HIDDEN)
	}
}

// setFileTime change la date d'un fichier. os.Chtimes suivrait un lien qui aurait pris sa
// place : ici, c'est le lien lui-même qui est ouvert, et une jonction est refusée.
func setFileTime(path string, t time.Time) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer windows.CloseHandle(h)
	date := windows.NsecToFiletime(t.UnixNano())
	return windows.SetFileTime(h, nil, &date, &date)
}
