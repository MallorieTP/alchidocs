package cli

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"alchidocs/internal/run"
)

func TestExcelSignaux(t *testing.T) {
	root, in, out := dirs(t)
	old := exportPDF
	t.Cleanup(func() { exportPDF = old })
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		exportPDF = func(ctx context.Context, o run.PDFOptions) (run.PDFResult, error) {
			if ctx.Done() == nil {
				t.Fatal("aucune écoute", sig)
			}
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("signal ignoré", sig)
			}
			return run.PDFResult{}, run.ErrInterrupted
		}
		for _, mode := range []string{"--excel", "--word"} {
			if code, s, e := call(t, root, mode, "--in", in, "--out", out); code != 2 || s != "" || e == "" {
				t.Fatal(mode, code, s, e)
			}
		}
	}
}
