//go:build !windows

package mcpsrv

import (
	"os"
	"testing"
)

// redirect fait de link un autre nom du dossier target.
func redirect(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
