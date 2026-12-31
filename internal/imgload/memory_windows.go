package imgload

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGlobalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// memoryStatusEx est la structure MEMORYSTATUSEX de Windows.
type memoryStatusEx struct {
	length, memoryLoad           uint32
	totalPhys, availPhys         uint64
	totalPageFile, availPageFile uint64
	totalVirtual, availVirtual   uint64
	availExtendedVirtual         uint64
}

// availableMemory ne limite rien si Windows ne répond pas.
func availableMemory() uint64 {
	var m memoryStatusEx
	m.length = uint32(unsafe.Sizeof(m))
	if ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); ok == 0 {
		return math.MaxUint64
	}
	return m.available()
}

// available rend la plus petite des deux réserves : Go s'arrête dès que Windows
// refuse d'engager de la mémoire, même s'il en reste de physique.
func (m memoryStatusEx) available() uint64 { return min(m.availPhys, m.availPageFile) }
