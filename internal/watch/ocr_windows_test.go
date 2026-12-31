package watch

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/ocr"
	"alchidocs/internal/run"
)

// L’auxiliaire simule une panne après le contrôle initial.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == ocr.Command {
		binary.Write(os.Stdout, binary.LittleEndian, uint64(4<<30))
		var size [2]uint32
		if binary.Read(os.Stdin, binary.LittleEndian, &size) != nil {
			os.Exit(2)
		}
		if os.Getenv("ESSAI_OCR_ABSENT") == "oui" {
			os.Exit(3)
		}
		if size[0] != 0 {
			if _, err := io.CopyN(io.Discard, os.Stdin, int64(size[0])*int64(size[1])); err != nil {
				os.Exit(2)
			}
			if os.Getenv("ESSAI_OCR_ABSENT") == "non" {
				fmt.Print("{\"Words\":[{\"Text\":\"NOTE\",\"W\":10,\"H\":10}]}")
				os.Exit(0)
			}
			// Délai accéléré. L’horloge de la surveillance avance de 30 secondes.
			time.AfterFunc(30*time.Millisecond, func() { os.Exit(2) })
			time.Sleep(time.Minute)
			os.Exit(2)
		}
		fmt.Print("{\"Words\":[]}")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestSuspensionEntreLots(t *testing.T) {
	b := newBench(t)
	data, err := os.ReadFile("../../testdata/petit.jpg")
	if err != nil {
		t.Fatal(err)
	}
	b.w.Options.OCR = true
	b.w.Settle = 0
	t.Setenv("ESSAI_OCR_ABSENT", "bloqué")
	var lost time.Duration
	var batches, made int
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		batches++
		// Deux délais de 30 s épuisent la minute du découpage.
		o.Progress = func(n, total int) {
			if n > 0 {
				b.clock.add(30 * time.Second)
			}
		}
		r, e := run.Execute(ctx, o)
		for _, m := range r.Made {
			made++
			lost += time.Duration(m.OCR.Failed) * 30 * time.Second
		}
		return r, e
	}
	for i := range 8 {
		b.put(fmt.Sprintf("lot%d.jpg", i), string(data))
	}
	b.round()
	b.round()
	if made != 8 || batches < 2 || lost != 90*time.Second || !strings.Contains(b.out.String(), "Trois échecs") {
		t.Fatalf("%d PDF, %d lots, %v perdus", made, batches, lost)
	}
	b.put("suivant.jpg", string(data))
	b.round()
	b.round()
	if lost != 120*time.Second {
		t.Fatal("Pas de reprise", lost)
	}
}

func TestRetourFrancais(t *testing.T) {
	b := newBench(t)
	data, err := os.ReadFile("../../testdata/petit.jpg")
	if err != nil {
		t.Fatal(err)
	}
	b.w.Options.OCR = true
	b.w.Settle = 0
	b.w.execute = run.Execute
	t.Setenv("ESSAI_OCR_ABSENT", "oui")
	b.put("avant.jpg", string(data))
	b.round()
	b.round()
	if !strings.Contains(b.out.String(), "sans OCR") || strings.Contains(b.out.String(), "cherchable") {
		t.Fatal(b.out.String())
	}
	t.Setenv("ESSAI_OCR_ABSENT", "non")
	b.put("après.jpg", string(data))
	b.round()
	b.round()
	if !strings.Contains(b.out.String(), "Pages lues : 1") {
		t.Fatal("lecture non reprise", b.out.String())
	}
	b.wantFolder(b.w.Options.Done, "avant.jpg", "après.jpg")
}
