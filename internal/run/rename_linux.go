package run

import (
	"errors"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// renameExclusive échoue avec fs.ErrExist si dst existe. EINVAL : ce système de
// fichiers ne connaît pas le drapeau (NFS, par exemple). ENOSYS, EPERM : noyau
// ancien, ou appel filtré par le conteneur.
func renameExclusive(src, dst string) error {
	for {
		switch err := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE); {
		case err == nil:
			return nil
		case errors.Is(err, unix.EINTR):
		case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EPERM), errors.Is(err, unix.EOPNOTSUPP):
			return errNoExclusive
		default:
			return &os.LinkError{Op: "renameat2", Old: src, New: dst, Err: err}
		}
	}
}

// setDate change la date d'un fichier ouvert, comme futimens en C : sans nom, l'appel porte
// sur f. Ni /proc ni /dev/fd ne sont nécessaires.
func setDate(f *os.File, date time.Time) error {
	modified, err := unix.TimeToTimespec(date)
	if err != nil {
		return err
	}
	times := [2]unix.Timespec{{Nsec: unix.UTIME_OMIT}, modified}
	if _, _, errno := unix.Syscall6(unix.SYS_UTIMENSAT, f.Fd(), 0, uintptr(unsafe.Pointer(&times)), 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}
