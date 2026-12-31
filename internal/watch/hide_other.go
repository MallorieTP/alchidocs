//go:build !windows

package watch

import (
	"io/fs"
	"time"

	"golang.org/x/sys/unix"
)

// hide : hors de Windows, le point initial suffit.
func hide(string) {}

// setFileTime change la date d'un fichier. os.Chtimes suivrait un lien qui aurait pris sa
// place : ici, c'est la date du lien lui-même qui change.
func setFileTime(path string, t time.Time) error {
	date := unix.NsecToTimespec(t.UnixNano())
	if err := unix.UtimesNanoAt(unix.AT_FDCWD, path, []unix.Timespec{date, date}, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return &fs.PathError{Op: "utimensat", Path: path, Err: err}
	}
	return nil
}
