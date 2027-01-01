package cli

import (
	"io"
	"testing"

	"alchidocs/internal/config"
)

func TestIdentitePremierApercu(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	before := config.Packaged
	defer func() { config.Packaged = before }()
	calls := 0
	config.Packaged = func() bool {
		calls++
		return true
	}
	d := &fakeDisplay{answer: closeForm}
	if code := Main(nil, t.TempDir(), t.TempDir(), io.Discard, io.Discard, d); code != 0 || calls != 1 {
		t.Fatalf("Premier aperçu, code %d, identité demandée %d fois.", code, calls)
	}
}
