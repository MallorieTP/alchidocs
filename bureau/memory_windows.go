package main

import (
	"runtime/debug"
	"unsafe"

	"golang.org/x/sys/windows"

	"alchidocs/internal/imgload"
)

const hardMemoryCap = imgload.MemoryCap

// capMemory place le programme dans un objet de travail de Windows qui lui refuse la
// mémoire au-delà de limit octets, et dit si c'est fait. La poignée reste exprès ouverte
// jusqu'à la fin du programme.
func capMemory(limit uint64) bool {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return false
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
	info.ProcessMemoryLimit = uintptr(limit)
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, windows.CurrentProcess())
	}
	if err != nil {
		windows.CloseHandle(job)
		return false
	}
	// À court de mémoire, la sortie ordinaire de Go (ExitProcess) reste souvent bloquée :
	// elle en demande encore. Avec « crash », Windows arrête le programme aussitôt. Le
	// code reste 2 pour une panique et, en général, pour un manque de mémoire ; pour une faute du
	// processeur (accès mémoire invalide), c'est celui de l'exception, comme 0xC0000005.
	debug.SetTraceback("crash")
	return true
}
