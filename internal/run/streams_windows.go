package run

import (
	"bytes"
	"crypto/sha256"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	findFirstStream = windows.NewLazySystemDLL("kernel32.dll").NewProc("FindFirstStreamW")
	findNextStream  = windows.NewLazySystemDLL("kernel32.dll").NewProc("FindNextStreamW")
)

// WIN32_FIND_STREAM_DATA. Les noms ne sortent jamais des appels système.
type streamData struct {
	Size int64
	Name [windows.MAX_PATH + 36]uint16
}

type streamSizes map[string]int64

func volumePath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	p, err := windows.UTF16PtrFromString(abs)
	var root [windows.MAX_LONG_PATH]uint16
	if err != nil || windows.GetVolumePathName(p, &root[0], uint32(len(root))) != nil {
		return ""
	}
	return windows.UTF16ToString(root[:])
}

func withoutStreams(path string) bool {
	root := volumePath(path)
	p, err := windows.UTF16PtrFromString(root)
	var flags uint32
	return root != "" && err == nil && windows.GetVolumeInformation(p, nil, 0, nil, nil, &flags, nil, 0) == nil && flags&windows.FILE_NAMED_STREAMS == 0
}

func namedStreams(path string) (streamSizes, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, errStreamList
	}
	var data streamData
	h, _, last := findFirstStream.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&data)), 0)
	if windows.Handle(h) == windows.InvalidHandle {
		if last == windows.ERROR_HANDLE_EOF || withoutStreams(path) {
			return nil, nil
		}
		return nil, errStreamList
	}
	defer windows.FindClose(windows.Handle(h))
	sizes := streamSizes{}
	var total int64
	for {
		name := windows.UTF16ToString(data.Name[:])
		if name != "::$DATA" && !strings.EqualFold(name, zoneStream+":$DATA") {
			// Refuser aussi un nom tronqué ou impossible à restituer à l'identique.
			raw := utf16.Encode([]rune(name))
			if !strings.HasPrefix(name, ":") || !strings.HasSuffix(name, ":$DATA") ||
				len(raw) >= len(data.Name) || !slices.Equal(raw, data.Name[:len(raw)]) || data.Size < 0 {
				return nil, errStreamList
			}
			if len(sizes) >= 64 || data.Size > 64<<20-total {
				return nil, errStreamLimit
			}
			total += data.Size
			sizes[name] = data.Size
		}
		ok, _, last := findNextStream.Call(h, uintptr(unsafe.Pointer(&data)))
		if ok == 0 {
			if last != windows.ERROR_HANDLE_EOF {
				return nil, errStreamList
			}
			return sizes, nil
		}
	}
}

// L'original peut être ouvert avec le droit de retrait. Ne jamais transmettre
// une erreur de fichier contenant le chemin du flux.
func streamHash(path string, size int64, out io.Writer) ([]byte, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, errStreamRead
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, errStreamRead
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(sum, out), io.LimitReader(f, size+1))
	if err != nil || n != size {
		return nil, errStreamCopy
	}
	return sum.Sum(nil), nil
}

func copyStreams(src, dst string) (func(string) bool, error) {
	sizes, err := namedStreams(src)
	if err != nil {
		return nil, err
	}
	hashes := map[string][]byte{}
	for name, size := range sizes {
		f, err := os.OpenFile(dst+name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, errStreamCopy
		}
		digest, err := streamHash(src+name, size, f)
		if err == nil {
			err = f.Sync()
		}
		if f.Close() != nil || err != nil {
			if err == errStreamRead {
				return nil, err
			}
			return nil, errStreamCopy
		}
		hashes[name] = digest
	}
	matches := func(path string) bool {
		current, err := namedStreams(path)
		if err != nil || !maps.Equal(current, sizes) {
			return false
		}
		for name, size := range sizes {
			digest, err := streamHash(path+name, size, io.Discard)
			if err != nil || !bytes.Equal(hashes[name], digest) {
				return false
			}
		}
		return true
	}
	if !matches(dst) {
		return nil, errStreamCopy
	}
	return matches, nil
}

// Un renommage conserve les flux sans limite. Sur un autre volume, essayer
// l'écriture et la relecture dans le dossier réel avant de déplacer le groupe.
func checkStreams(src, dir string) (err error) {
	if root := volumePath(src); root != "" && strings.EqualFold(root, volumePath(dir)) {
		return nil
	}
	sizes, err := namedStreams(src)
	if err != nil || len(sizes) == 0 {
		return err
	}
	f, err := os.CreateTemp(dir, tempPattern)
	if err != nil {
		return errStreamCopy
	}
	defer func() { err = cleanupTemp(f.Name(), err) }()
	if err = f.Close(); err != nil {
		return errStreamCopy
	}
	_, err = copyStreams(src, f.Name())
	return err
}
