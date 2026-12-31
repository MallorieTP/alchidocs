package linktest

import (
	"encoding/binary"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// InPlace fait d'un dossier vide une jonction vers target, sans le renommer ni le retirer :
// Windows l'accepte même si un programme tient ce dossier ouvert.
func InPlace(dir, target string) error {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	name := utf16.Encode([]rune(`\??\` + target))
	size := uint16(2 * len(name))
	data := binary.LittleEndian.AppendUint32(nil, windows.IO_REPARSE_TAG_MOUNT_POINT)
	// Longueur de la suite, puis début et longueur des deux noms ; le second est vide.
	for _, n := range []uint16{8 + size + 4, 0, 0, size, size + 2, 0} {
		data = binary.LittleEndian.AppendUint16(data, n)
	}
	for _, c := range append(name, 0, 0) {
		data = binary.LittleEndian.AppendUint16(data, c)
	}
	var n uint32
	return windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &n, nil)
}

// withoutRight crée le lien que Linux pose sur un disque de Windows (WSL). Contrairement à
// un lien de Windows, il ne demande aucun droit particulier. Le programme les reconnaît à
// la même marque ; Windows, lui, ne suit pas celui-ci.
func withoutRight(target, link string) error {
	const tagLinuxSymlink, version = 0xA000001D, 2
	path, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	data := binary.LittleEndian.AppendUint32(nil, tagLinuxSymlink)
	data = binary.LittleEndian.AppendUint32(data, uint32(4+len(target))) // longueur, sur deux octets, puis deux octets nuls
	data = binary.LittleEndian.AppendUint32(data, version)
	data = append(data, target...)
	var n uint32
	return windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &n, nil)
}
