package run

import (
	"crypto/rand"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// pin tient un dossier par un petit fichier caché et vide, ouvert dedans jusqu'à Close :
// Windows refuse alors de renommer ce dossier, ou un dossier au-dessus, et d'en faire une
// jonction sur place, ce qu'il accepte pour un dossier vide, même ouvert. Personne ne peut
// retirer ce fichier ; Windows l'efface à la fermeture, même si le programme est tué.
// OneDrive n'envoie pas les fichiers « .tmp ».
func pin(dir string) (*os.File, error) {
	path := filepath.Join(dir, ".alchidocs-"+rand.Text()+".tenu.tmp")
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE|windows.DELETE, windows.FILE_SHARE_READ, nil,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// inPlace dit si f, rendu par pin, est vraiment là où son nom le dit, sans lien après base,
// qui commence ce nom. Un lien posé le temps de créer f, puis retiré, échappe au contrôle
// des dossiers ; f, lui, ne bouge plus. base doit encore être le dossier was (nil : inconnu).
func inPlace(f *os.File, base string, was fs.FileInfo) bool {
	return inPlaceStrict(f, base, was, false)
}

func inPlaceStrict(f *os.File, base string, was fs.FileInfo, strict bool) bool {
	dir, err := os.Open(base)
	if err != nil {
		return false
	}
	defer dir.Close()
	if is, err := dir.Stat(); was != nil && (err != nil || !os.SameFile(was, is)) {
		return false
	}
	folder, errFolder := openedName(dir)
	file, errFile := openedName(f)
	if errFolder != nil || errFile != nil { // ce disque ne sait pas le dire
		return !strict
	}
	return strings.EqualFold(file, filepath.Join(folder, f.Name()[len(base):]))
}

// openedName rend le chemin d'un fichier ouvert, une fois tous les liens suivis.
func openedName(f *os.File) (string, error) {
	const volumeNameNT, nameOpened = 0x2, 0x8 // le nom tel qu'il a été demandé : ni nom court ni accent n'y change
	name := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &name[0], uint32(len(name)), volumeNameNT|nameOpened)
	if err != nil {
		return "", err
	}
	return windows.UTF16ToString(name[:min(int(n), len(name))]), nil
}
