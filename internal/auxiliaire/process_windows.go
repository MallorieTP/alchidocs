package auxiliaire

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func hide(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

// La poignée désigne le parent d’origine même si son numéro est réutilisé.
// Seul l’auxiliaire appelle cette fonction et il ne sert qu’une requête.
func supervise() (uint64, error) {
	parent, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(os.Getppid()))
	if err != nil {
		return 0, err
	}
	go func() {
		windows.WaitForSingleObject(parent, windows.INFINITE)
		os.Exit(2)
	}()
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	err = windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	if err != nil || info.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY == 0 {
		return 0, ErrNoCap
	}
	return uint64(info.ProcessMemoryLimit), nil
}
