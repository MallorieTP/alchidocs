package ocr_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/ocr"
	"alchidocs/internal/run"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func compileAuxiliaire(t *testing.T) string {
	if runtime.GOOS != "windows" {
		t.Skip("Cet essai nécessite Windows.")
	}

	exe := filepath.Join(t.TempDir(), "alchidocs.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-p", "1", "-tags", "noasm purego", "-ldflags", "-H=windowsgui -X alchidocs/internal/cli.Version=0.4.0", "-o", exe, "../../cmd/alchidocs")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("Compilation impossible %v %.500s", err, out)
	}
	return exe
}

func TestAuxiliaireReel(t *testing.T) {
	exe := compileAuxiliaire(t)
	t.Run("plafond", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, ocr.Command)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cmd.ProcessState == nil {
				cmd.Process.Kill()
				cmd.Wait()
			}
		}()
		var limit uint64
		if err := binary.Read(out, binary.LittleEndian, &limit); err != nil || limit != 4<<30 {
			t.Fatalf("plafond avant image %d, %v", limit, err)
		}
		in.Close()
		if err := cmd.Wait(); err == nil || ctx.Err() != nil {
			t.Fatal("entrée fermée", err, ctx.Err())
		}
	})
	t.Run("vie bornée", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, ocr.Command)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		start := time.Now()
		if err := cmd.Run(); err == nil || ctx.Err() != nil || time.Since(start) <= 30*time.Second {
			t.Fatal("durée", time.Since(start), err)
		}
	})

	// Contrôle à dimensions nulles avec l’auxiliaire réel.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	probe := exec.CommandContext(ctx, exe, ocr.Command)
	probe.Stdin = bytes.NewReader(make([]byte, 8))
	var result bytes.Buffer
	probe.Stdout = &result
	err := ocr.RunProtected(probe)
	if probe.ProcessState != nil && probe.ProcessState.ExitCode() == 3 {
		const message = "Le français de Windows est absent. Diagnostic et repli OCR réels non qualifiés."
		if os.Getenv("ALCHIDOCS_ESSAI_OCR") == "1" {
			t.Fatal(message)
		}
		t.Skip(message)
	}
	var r ocr.Result
	if err != nil || json.Unmarshal(result.Bytes(), &r) != nil || r.Words == nil || len(r.Words) != 0 {
		t.Fatal("contrôle initial", result.String(), err)
	}
	// Une échéance neuve par commande, avec de la marge pour lancer le programme.
	runCommand := func(args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, exe, args...).Output()
	}
	for _, args := range [][]string{{"--diagnostic"}, {"--diagnostic", "--json"}} {
		out, err := runCommand(args...)
		if err != nil || !bytes.Contains(out, []byte("0.4.0")) {
			t.Fatalf("Diagnostic manquant %q %v", out, err)
		}
		if len(args) == 2 {
			var d map[string]any
			if json.Unmarshal(out, &d) != nil || d["memory_capped"] != true || d["ocr_available"] != true || d["system"] != "windows/"+runtime.GOARCH {
				t.Fatal(string(out))
			}
			text, _ := d["recognized"].(string)
			if strings.Join(strings.Fields(text), "") != "PLAN4512" {
				t.Fatal(text)
			}
		} else if !strings.Contains(strings.Join(strings.Fields(string(out)), ""), "PLAN4512") {
			t.Fatal(string(out))
		}
	}
	testRepliReel(t, exe)
}

func testRepliReel(t *testing.T, exe string) {
	killed := false
	ocr.SetRunner(t, func(cmd *exec.Cmd) error {
		cmd.Path, cmd.Args[0] = exe, exe
		var header [8]byte
		if _, err := io.ReadFull(cmd.Stdin, header[:]); err != nil {
			t.Fatal(err)
		}
		if binary.LittleEndian.Uint32(header[:4]) == 0 {
			cmd.Stdin = bytes.NewReader(header[:])
			return ocr.RunProtected(cmd)
		}
		// Le tube reste ouvert. Le fils attend le reste de l'image pendant l'arrêt.
		cmd.Stdout = nil
		body := cmd.Stdin
		cmd.Stdin = nil
		pipe, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer pipe.Close()
		var limit uint64
		if err := binary.Read(out, binary.LittleEndian, &limit); err != nil || limit != 4<<30 {
			cmd.Process.Kill()
			cmd.Wait()
			t.Fatal(limit, err)
		}
		_, sendErr := io.CopyN(pipe, io.MultiReader(bytes.NewReader(header[:]), body), 65536)
		killErr := cmd.Process.Kill()
		err = cmd.Wait()
		if sendErr != nil || killErr != nil || err == nil {
			t.Fatal(sendErr, killErr, err)
		}
		killed = true
		return err
	})
	dir := t.TempDir()
	input := filepath.Join(t.TempDir(), "scan.png")
	data, err := os.ReadFile("../../testdata/scan.png")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	o := run.Options{In: []string{input}, Out: filepath.Join(dir, "PDF"), Done: filepath.Join(dir, "Traités"), Errors: filepath.Join(dir, "Erreurs"), OCR: true, Report: filepath.Join(dir, "suivi.csv")}
	r, err := run.Execute(t.Context(), o)
	if err != nil || len(r.Made) != 1 || len(r.Skipped) != 0 || r.Made[0].OCR == nil {
		t.Fatal(err, r)
	}
	if err = api.ValidateFile(t.Context(), r.Made[0].PDF, nil, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(o.Done, "scan.png"))
	if err != nil || !bytes.Equal(saved, data) {
		t.Fatal("Original absent ou modifié", err)
	}
	s := r.Made[0].OCR
	report, err := os.ReadFile(o.Report)
	if err != nil || !strings.Contains(string(report), s.String()) || !strings.Contains(run.Bilan(r, dir), s.String()) {
		t.Fatal("Bilan incomplet", err)
	}
	if !killed || s.Failed != 1 || s.Read != 0 || !strings.Contains(s.Reason, "interrompu") {
		t.Fatal(killed, s)
	}
}
