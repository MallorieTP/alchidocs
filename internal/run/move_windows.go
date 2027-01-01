package run

import (
	"errors"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func unsupportedOperation(err error) bool {
	return err == windows.ERROR_INVALID_FUNCTION || err == windows.ERROR_NOT_SUPPORTED ||
		err == windows.ERROR_INVALID_PARAMETER || err == windows.ERROR_CALL_NOT_IMPLEMENTED
}

// Tant que l'original est ouvert, personne ne peut l'écrire ni le remplacer. Tenu par un
// programme qui en permet le retrait, il est ouvert sans verrou : restent les contrôles par nom.
// Sans OPEN_REPARSE_POINT : un fichier de OneDrive ou dédupliqué doit être lu comme d'habitude.
// Un lien posé entre-temps ouvre sa cible, que l'appelant écarte d'après son identité.
func openForCopy(path string) (*os.File, bool, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, 0, 0)
	if unsupportedOperation(err) || err == windows.ERROR_SHARING_VIOLATION && probeMove(path) == nil {
		return openByName(path)
	}
	if err != nil {
		return nil, false, err
	}
	return os.NewFile(uintptr(h), path), true, nil
}

func removeOpen(f *os.File, readOnly bool) error {
	// Ne pas enlever la lecture seule aux autres noms du même fichier.
	flags := [4]byte{windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE}
	h := windows.Handle(f.Fd())
	err := windows.SetFileInformationByHandle(h, windows.FileDispositionInfoEx, &flags[0], 4)
	if unsupportedOperation(err) && !readOnly {
		flags[0] = windows.FILE_DISPOSITION_DELETE
		err = windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &flags[0], 4)
	}
	if unsupportedOperation(err) {
		return errors.ErrUnsupported
	}
	return err
}

// moveNoReplace renomme sans jamais remplacer ni changer de disque.
// MoveFileEx sans aucun drapeau échoue si dst existe (erreur reconnue par
// fs.ErrExist) et entre deux disques (ERROR_NOT_SAME_DEVICE) : la copie vérifiée
// prend alors le relais. MoveFile, lui, copierait puis effacerait sans rien
// vérifier.
func moveNoReplace(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(from, to, 0); err != nil {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: err}
	}
	return nil
}

// openToOthers : sous Windows, un fichier prend les droits de son dossier.
func openToOthers(*os.File) {}

func keepDate(copied string, date time.Time) { os.Chtimes(copied, time.Time{}, date) }

// keepAttributes donne à la copie les attributs de l'original (lecture seule,
// caché…), si possible.
func keepAttributes(copied string, original os.FileInfo) {
	const kept = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM |
		windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_NOT_CONTENT_INDEXED
	data, ok := original.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return
	}
	attrs := data.FileAttributes & kept
	if attrs == 0 {
		attrs = windows.FILE_ATTRIBUTE_NORMAL
	}
	if p, err := windows.UTF16PtrFromString(copied); err == nil {
		_ = windows.SetFileAttributes(p, attrs)
	}
}

// probeMove essaie d'obtenir le droit de renommer ou de retirer le fichier, sans y
// toucher. Windows demande pour l'un comme pour l'autre l'accès DELETE, et le
// refuse tant qu'un autre programme tient le fichier ouvert sans avoir permis sa
// suppression (FILE_SHARE_DELETE), même s'il en permet la lecture. Obtenir cet
// accès ne supprime rien : il faudrait ensuite le demander. OPEN_EXISTING ne crée
// ni ne vide rien, et le partage complet ne gêne pas les autres programmes.
// OPEN_REPARSE_POINT : c'est le fichier de ce nom qui est essayé, pas la cible d'un lien.
func probeMove(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	windows.CloseHandle(h)
	return nil
}
