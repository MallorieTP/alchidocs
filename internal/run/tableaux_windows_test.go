package run

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/windows"
)

func TestTableauxOuvertEtZone(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	a, b := filepath.Join(in, "stock.pdf"), filepath.Join(in, "températures.pdf")
	write(t, a, []byte("stock"))
	write(t, b, []byte("relevés"))
	setZone(t, b, "[ZoneTransfer]\r\nZoneId=3\r\n")
	lock(t, a, windows.FILE_SHARE_READ)
	res, err := ExportPDF(t.Context(), PDFOptions{In: o.In, Out: o.Out})
	if err != nil || res.ExitCode() != 1 || len(res.Files) != 2 || res.Files[0].XLSX != "" || res.Files[0].Issues[0].Reason != unavailable {
		t.Fatal(res, err)
	}
	if zoneOf(res.Files[1].XLSX) != 3 {
		t.Error("marque absente")
	}
}

func TestPDFDetectionOuverte(t *testing.T) {
	simulateTables(t)
	in, o := dirs(t)
	path := filepath.Join(in, "stock.pdf")
	write(t, path, []byte("16"))
	old := probe
	t.Cleanup(func() { probe = old })
	synctest.Test(t, func(t *testing.T) {
		first := true
		closed := make(chan struct{})
		probe = func(p string) error {
			if first {
				first = false
				defer close(closed)
				f, err := os.Open(p)
				if err != nil {
					t.Error(err)
					return err
				}
				defer f.Close()
				var b [1]byte
				if _, err := f.Read(b[:]); err != nil {
					t.Error(err)
					return err
				}
				if !inUse(old(p)) {
					t.Error("le fichier ouvert ne bloque pas le contrôle")
				}
				time.Sleep(2500 * time.Millisecond)
				return nil
			}
			return old(p)
		}
		_, released := PreferExcel(path)
		res, err := ExportPDF(t.Context(), PDFOptions{In: []string{path}, Out: o.Out, Detection: released})
		<-closed
		if err != nil || len(res.Files) != 1 || res.Files[0].XLSX == "" {
			t.Error(res, err)
		}
	})
}
