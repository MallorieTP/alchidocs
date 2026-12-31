package main

import (
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/unix"
)

const (
	// Linux ne compte qu'à la demande suivante, et Go demande par grands morceaux.
	capSlack = 256 << 20
	// Le plafond posé au démarrage laisse finir ce que le contrôle de mémoire (4 Go) accepte.
	startCap = 5 << 30
)

func dataLimit(t *testing.T) unix.Rlimit {
	t.Helper()
	var r unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_DATA, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// hardCap rend le plafond de ce processus.
func hardCap(t *testing.T) uint64 {
	t.Helper()
	return dataLimit(t).Cur
}

// Un processus Linux à court de mémoire s'arrête toujours : rien à lier.
func tieToParent(*testing.T, *exec.Cmd) {}
func joinParent(*testing.T)             {}

// Une limite déjà plus basse n'est jamais relevée, et la limite dure n'est pas touchée.
func TestPlafondDejaPose(t *testing.T) {
	if os.Getenv(memoryRole) == "" {
		if out, code := child(t, "enfant"); code != 0 {
			t.Errorf("code %d, sortie %.300q", code, out)
		}
		return
	}
	before := dataLimit(t)
	for _, c := range []struct{ limit, want uint64 }{{2 << 30, 2 << 30}, {4 << 30, 2 << 30}, {1 << 30, 1 << 30}} {
		if !capMemory(c.limit) {
			t.Error("plafond non posé")
		}
		if got := dataLimit(t); got.Cur != min(c.want, before.Cur) || got.Max != before.Max {
			t.Errorf("plafond de %d demandé : %+v, avant %+v", c.limit, got, before)
		}
	}
}
