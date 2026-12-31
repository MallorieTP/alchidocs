//go:build windows || linux

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

const (
	memoryRole = "ALCHIDOCS_ESSAI_MEMOIRE" // le rôle du processus enfant ; vide : le parent
	blockSize  = 32 << 20
	smallCap   = 256 << 20
)

// Le plafond est posé dans des processus enfants : le lanceur des essais ne l'a pas.
func TestPlafondDeMemoire(t *testing.T) {
	if role := os.Getenv(memoryRole); role != "" {
		joinParent(t)
		switch role {
		case "1 Go":
			takeMemory(t, 1<<30)
		case "32 Mo":
			takeMemory(t, blockSize)
		case "démarrage":
			checkStart(t)
		}
		return
	}

	// Ni 0 ni 1, c'est tout ce que promet le mode d'emploi : le code est 2 en général, mais la
	// mémoire peut manquer à la pile (0xC00000FD sous Windows), sans aucun message.
	out, code := child(t, "1 Go")
	if code == 0 || code == 1 {
		t.Errorf("1 Go sous un plafond de 256 Mo : code %d, sortie %.300q", code, out)
	}
	if n := strings.Count(out, "bloc pris"); n == 0 || n*blockSize > smallCap+capSlack {
		t.Errorf("%d blocs de 32 Mo pris sous un plafond de 256 Mo : code %d, sortie %.300q", n, code, out)
	}
	for _, role := range []string{"32 Mo", "démarrage"} {
		if out, code := child(t, role); code != 0 {
			t.Errorf("%s : code %d, sortie %.300q", role, code, out)
		}
	}
}

// child relance cet essai seul dans un autre processus ; il rend ce qu'il écrit et son code.
func child(t *testing.T, role string) (string, int) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute) // un enfant figé est un échec
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), memoryRole+"="+role)
	tieToParent(t, cmd)
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || ctx.Err() != nil {
		t.Fatalf("enfant non lancé ou figé : %v, sortie %.300q", err, out)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

// takeMemory plafonne ce processus à 256 Mo, puis réserve et écrit size octets.
func takeMemory(t *testing.T, size int) {
	if !capMemory(smallCap) {
		t.Fatal("plafond non posé")
	}
	var kept [][]byte
	for range size / blockSize {
		kept = append(kept, bytes.Repeat([]byte{1}, blockSize))
		fmt.Fprintln(os.Stderr, "bloc pris")
	}
	if len(kept) != size/blockSize {
		t.Error("blocs perdus")
	}
}

// checkStart démarre le programme pour de bon, puis relit les limites qu'il a posées.
func checkStart(t *testing.T) {
	if code := start([]string{"--version"}); code != 0 {
		t.Errorf("code %d", code)
	}
	if n := hardCap(t); n != startCap {
		t.Errorf("plafond dur de %d octets", n)
	}
	if n := debug.SetMemoryLimit(-1); n != 4<<30-512<<20 {
		t.Errorf("limite douce de %d octets", n)
	}
}
