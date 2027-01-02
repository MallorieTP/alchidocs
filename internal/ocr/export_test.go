package ocr

import (
	"os"
	"os/exec"
	"testing"

	"alchidocs/internal/auxiliaire"
	"alchidocs/internal/imgload"
)

func SetRunner(t *testing.T, run func(*exec.Cmd) error) {
	old := runAuxiliary
	t.Cleanup(func() { runAuxiliary = old })
	runAuxiliary = run
}

func ServeTest() error {
	return serveRequest(os.Stdin, os.Stdout, imgload.MemoryCap)
}
func RunProtected(cmd *exec.Cmd) error { return auxiliaire.Run(cmd) }
