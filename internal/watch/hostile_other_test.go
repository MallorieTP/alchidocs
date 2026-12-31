//go:build !windows

package watch

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// redirect fait de link un autre nom du dossier target.
func redirect(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// Des tubes à la place des fichiers de la surveillance, ou parmi les documents, ne la
// bloquent pas.
func TestTubes(t *testing.T) {
	guard := time.AfterFunc(60*time.Second, func() { panic("surveillance bloquée") })
	defer guard.Stop()
	fifo := func(path string) {
		t.Helper()
		os.Remove(path)
		if err := syscall.Mkfifo(path, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b := newBench(t)
	b.real()
	b.photo("0.jpg")
	fifo(b.path("a.jpg"))
	b.photo("b.jpg")
	b.looks(6)
	b.wantFolder(b.w.Options.Out, "0.pdf", "b.pdf")
	b.wantFolder(b.in, "a.jpg")

	j := &journal{out: b.out, path: filepath.Join(t.TempDir(), "j.txt"), now: b.clock.now}
	fifo(j.path)
	if err := j.check(); err == nil {
		t.Error("journal dans un tube")
	}
	fifo(b.path(markerName))
	if err := b.w.beat(); err != errTaken {
		t.Errorf("marque dans un tube : %v", err)
	}
}
