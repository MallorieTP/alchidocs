//go:build !windows

package run

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// errNoExclusive : pas de renommage exclusif ici.
var errNoExclusive = errors.New("renommage exclusif impossible")

func openForCopy(path string) (*os.File, bool, error) { return openByName(path) }

func removeOpen(*os.File, bool) error { return errors.ErrUnsupported }

// moveNoReplace renomme sans jamais remplacer. Une erreur EXDEV (autre système de
// fichiers, donc aussi deux volumes d'un conteneur) laisse la copie vérifiée
// prendre le relais.
func moveNoReplace(src, dst string) error {
	err := renameExclusive(src, dst)
	if errors.Is(err, errNoExclusive) {
		return moveByLink(src, dst)
	}
	return err
}

// umask est lu au départ, tant que rien d'autre ne tourne : le lire, c'est le
// changer un instant.
var umask = func() os.FileMode {
	m := syscall.Umask(0)
	syscall.Umask(m)
	return os.FileMode(m)
}()

// openToOthers donne à un fichier temporaire, privé à sa création, les droits d'un
// fichier ordinaire : le PDF doit pouvoir être lu par d'autres que le programme.
func openToOthers(f *os.File) { f.Chmod(0o666 &^ umask) }

// keepAttributes donne à la copie les droits de l'original, si possible.
func keepAttributes(copied string, original os.FileInfo) { os.Chmod(copied, original.Mode().Perm()) }

// zoneOf et markZone : seul Windows note qu'un fichier vient d'Internet.
func zoneOf(string) int { return 0 }

func markZone(string, int) {}

func checkStreams(string, string) error { return nil }
func copyStreams(string, string) (func(string) bool, error) {
	return func(string) bool { return true }, nil
}

// probeMove dit si le dossier du fichier permet de l'en retirer. Hors de Windows, un
// fichier ouvert ailleurs peut être renommé.
func probeMove(path string) error {
	dir := filepath.Dir(path)
	if err := unix.Access(dir, unix.W_OK|unix.X_OK); err != nil {
		return err
	}
	// Bit collant (droits 1777) : seul le propriétaire du dossier ou du fichier le peut.
	var d, f unix.Stat_t
	if unix.Stat(dir, &d) != nil || d.Mode&unix.S_ISVTX == 0 || unix.Lstat(path, &f) != nil {
		return nil
	}
	if me := uint32(os.Geteuid()); me != 0 && me != d.Uid && me != f.Uid {
		return unix.EPERM
	}
	return nil
}
