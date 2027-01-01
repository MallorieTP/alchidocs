//go:build !windows && !linux

package run

import (
	"fmt"
	"os"
	"time"
)

func renameExclusive(string, string) error { return errNoExclusive }

// setDate change la date d'un fichier ouvert.
func setDate(f *os.File, date time.Time) error {
	return os.Chtimes(fmt.Sprintf("/dev/fd/%d", f.Fd()), time.Time{}, date)
}
