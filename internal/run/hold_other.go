//go:build !windows

package run

import (
	"io/fs"
	"os"
)

// pin : hors de Windows, rien n'empêche de renommer un dossier.
func pin(string) (*os.File, error) { return nil, nil }

func inPlace(*os.File, string, fs.FileInfo) bool { return true }

// Unix directory replacement is prevented by deployment ACLs, not by pin().
func inPlaceStrict(f *os.File, base string, was fs.FileInfo, _ bool) bool {
	return inPlace(f, base, was)
}
