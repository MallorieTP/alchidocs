package mcpsrv

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"alchidocs/internal/run"
)

// convertWhile convertit root/entree et appelle change au n-ième moment.
func convertWhile(t *testing.T, root string, n int, o options, change func()) (run.Result, error) {
	t.Helper()
	_, res, err := allowed{root}.convertFolder(nthLook{context.Background(), &n, change}, nil, folderInput{In: filepath.Join(root, "entree"), options: o})
	return res, err
}

// heldBySystem dit si Windows a refusé de renommer un dossier retenu.
func heldBySystem(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
