package ui

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

var procAttachConsole = windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")

const attachParentProcess = 0xFFFFFFFF

// Streams rend la sortie standard et la sortie d'erreur de la ligne de commande.
// Le programme est lié sans console (-H=windowsgui) : une sortie que le lanceur
// n'a pas redirigée n'existe pas. Elle va alors dans la console du lanceur, ou
// nulle part s'il n'en a pas. Une sortie valide est rendue telle quelle.
func Streams() (stdout, stderr io.Writer) {
	stdout, stderr = os.Stdout, os.Stderr
	outOK, errOK := usable(windows.STD_OUTPUT_HANDLE), usable(windows.STD_ERROR_HANDLE)
	if outOK && errOK {
		return stdout, stderr
	}
	console := parentConsole()
	if !outOK {
		stdout = console
	}
	if !errOK {
		stderr = console
	}
	return stdout, stderr
}

func usable(std uint32) bool {
	h, err := windows.GetStdHandle(std)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return false
	}
	kind, err := windows.GetFileType(h)
	return err == nil && kind != windows.FILE_TYPE_UNKNOWN
}

// parentConsole n'ouvre jamais de nouvelle console.
func parentConsole() io.Writer {
	procAttachConsole.Call(attachParentProcess) // un échec se voit à l'ouverture
	// En lecture aussi : sans elle, Go ne reconnaît pas une console et y écrirait
	// de l'UTF-8 brut.
	console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		return io.Discard
	}
	return console
}
