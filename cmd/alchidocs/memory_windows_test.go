package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	capSlack = 0       // Windows refuse la mémoire au plafond exact
	startCap = 4 << 30 // le plafond posé au démarrage
)

// hardCap rend le plafond dur de ce processus, zéro s'il n'en a pas.
func hardCap(t *testing.T) uint64 {
	t.Helper()
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		t.Fatal(err)
	}
	if info.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY == 0 {
		return 0
	}
	return uint64(info.ProcessMemoryLimit)
}

const jobHandle = "ALCHIDOCS_ESSAI_PARENT" // l'objet de travail que le parent tient

// tieToParent lie la vie de l'enfant à celle de ce processus : il entre dans un objet de
// travail que Windows vide quand sa dernière poignée se ferme. À court de mémoire, un
// enfant peut rester figé, et personne ne l'arrêterait si son parent était tué.
func tieToParent(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	inherited := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
	job, err := windows.CreateJobObject(&inherited, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(job) })
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		t.Fatal(err)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(job)}}
	cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%d", jobHandle, job))
}

// joinParent est la part de l'enfant ; il ne garde pas la poignée.
func joinParent(t *testing.T) {
	t.Helper()
	n, err := strconv.ParseUint(os.Getenv(jobHandle), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	job := windows.Handle(n)
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		t.Fatal(err)
	}
	windows.CloseHandle(job)
}
