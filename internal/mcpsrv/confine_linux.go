package mcpsrv

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Ce que le noyau surveille : lire, lister, écrire, créer, déplacer et effacer.
const (
	readFiles = unix.LANDLOCK_ACCESS_FS_READ_FILE
	useFiles  = readFiles | unix.LANDLOCK_ACCESS_FS_READ_DIR | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
		unix.LANDLOCK_ACCESS_FS_REFER
	neverMade = unix.LANDLOCK_ACCESS_FS_MAKE_SYM | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK
)

// confine enferme tout le programme, pour toujours, dans les racines : le noyau (Landlock)
// refuse ensuite d'ouvrir, de créer, de déplacer ou d'effacer ailleurs. Il juge le dossier
// réellement atteint, pas son nom : un dossier remplacé par un lien pendant une conversion
// ne fait plus sortir. Sans cette protection, le serveur ne démarre pas.
func confine(roots []string) error {
	abi := landlock()
	if abi < 2 { // 1 : interdit tout déplacement d'un dossier à un autre
		return errors.New("Ce Linux ne sait pas enfermer le serveur MCP dans les dossiers donnés avec --root : il faut un noyau 5.19 ou plus récent, avec Landlock activé.")
	}
	time.Now().Zone() // lit le fuseau horaire tant que /etc est permis

	use := uint64(useFiles)
	if abi >= 3 {
		use |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	handled := use | neverMade
	set, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&handled)), unsafe.Sizeof(handled), 0)
	if errno != 0 {
		return confineError(errno)
	}
	defer unix.Close(int(set))

	for _, root := range roots {
		if err := allow(int(set), root, use, unix.O_DIRECTORY); err != nil {
			return confineError(err)
		}
	}
	// La mémoire disponible, relue avant chaque grande image.
	for _, path := range []string{"/proc/meminfo", "/sys/fs/cgroup"} {
		if err := allow(int(set), path, readFiles, 0); err != nil && !errors.Is(err, os.ErrNotExist) {
			return confineError(err)
		}
	}

	// Chaque fil d'exécution a ses propres limites : les poser dans tous à la fois.
	if _, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0, 0); errno != 0 {
		return confineError(errno)
	}
	if _, _, errno := syscall.AllThreadsSyscall(unix.SYS_LANDLOCK_RESTRICT_SELF, set, 0, 0); errno != 0 {
		return confineError(errno)
	}
	return nil
}

// landlock rend la version de Landlock que connaît le noyau, 0 s'il est absent ou désactivé.
func landlock() int {
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return int(abi)
}

// allow permet access à path et à tout ce qu'il contient.
func allow(set int, path string, access uint64, flag int) error {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC|flag, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	rule := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(fd)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(set), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

func confineError(err error) error {
	if errors.Is(err, unix.ENOTSUP) { // AllThreadsSyscall, dans un programme lié à du code C
		return errors.New("Ce programme ne peut pas enfermer le serveur MCP dans ses dossiers : compilez-le avec CGO_ENABLED=0.")
	}
	return fmt.Errorf("Linux a refusé d'enfermer le serveur MCP dans les dossiers donnés avec --root : %w", err)
}
