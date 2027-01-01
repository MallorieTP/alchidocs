package config

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

func init() {
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentPackageFullName")
	Packaged = sync.OnceValue(func() bool {
		if proc.Find() != nil {
			return false
		}
		// Sans tampon, seule une identité présente demande plus de place.
		var size uint32
		code, _, _ := proc.Call(uintptr(unsafe.Pointer(&size)), 0)
		return code == uintptr(windows.ERROR_INSUFFICIENT_BUFFER)
	})
}
