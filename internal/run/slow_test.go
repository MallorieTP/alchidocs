package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"alchidocs/internal/imgload"
	"alchidocs/internal/pdfout"
)

// heavyPDF rend un petit PDF de n pages qui nomment toutes les mêmes n polices : pdfcpu
// les contrôle à chaque page, et met n × n fois plus de temps.
func heavyPDF(n int) []byte {
	var names, kids strings.Builder
	for i := range n {
		fmt.Fprintf(&names, "/F%d 4 0 R", i)
		fmt.Fprintf(&kids, "%d 0 R ", 6+i)
	}
	bodies := []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		fmt.Sprintf("<</Type/Pages/Kids[%s]/Count %d>>", kids.String(), n),
		"<</Font<<" + names.String() + ">>>>",
		"<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>",
		"<</Length 3>>\nstream\nq Q\nendstream",
	}
	for range n {
		bodies = append(bodies, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources 3 0 R/Contents 5 0 R>>")
	}
	var b, table bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	for i, body := range bodies {
		fmt.Fprintf(&table, "%010d 00000 n \n", b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	size, start := len(bodies)+1, b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n%strailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", size, table.Bytes(), size, start)
	return b.Bytes()
}

// repairPDF rend un PDF dont la table des objets est introuvable : pdfcpu la reconstruit en
// recollant chaque ligne à toutes les précédentes, sans consulter le contexte. Plus d'une
// dizaine de secondes pour 1 Mo.
func repairPDF() []byte {
	pdf := bytes.Replace(heavyPDF(1), []byte("startxref\n"), []byte("startxref\n9"), 1)
	return append(pdf, "\n"+strings.Repeat("5 0 obj\n", 150_000)+"%%EOF"...)
}

// Un PDF reçu qui occuperait le programme trop longtemps est arrêté pour de bon : son
// document part dans « Erreurs », et les autres sont convertis.
func TestExecutePDFTropLent(t *testing.T) {
	const reason = "PDF trop complexe (plus de 5 minutes de traitement)"
	oldMax, oldBuild, oldLoad := maxBuild, build, loadFile
	t.Cleanup(func() { maxBuild, build, loadFile = oldMax, oldBuild, oldLoad })
	in, o := dirs(t)
	slow := map[string][]byte{"a.pdf": heavyPDF(2000), "b.pdf": heavyPDF(2000), "e.pdf": repairPDF(), "f.pdf": repairPDF()} // plus d'une demi-seconde chacun
	// Le PDF n'est pas posé sur le disque : un antivirus peut y passer bien plus de temps.
	loadFile = func(path string, q imgload.Quality) (pdfout.Source, error) {
		if pdf := slow[filepath.Base(path)]; pdf != nil {
			return pdfout.Source{PDF: pdf}, nil
		}
		return oldLoad(path, q)
	}
	for name := range slow {
		write(t, filepath.Join(in, name), []byte(name))
	}
	put(t, "petit.jpg", filepath.Join(in, "b (2).jpg"))
	put(t, "petit.jpg", filepath.Join(in, "f (2).jpg"))
	put(t, "petit.jpg", filepath.Join(in, "c.jpg"))
	write(t, filepath.Join(in, "d.pdf"), photoPDF(t))
	put(t, "petit.jpg", filepath.Join(in, "d (2).jpg"))

	o.Begin = func(doc []Entry) {
		maxBuild = 20 * time.Millisecond
		if slow[filepath.Base(doc[0].Path)] == nil {
			maxBuild = time.Minute
		}
	}
	calls := map[string]int{}
	build = func(ctx context.Context, s []pdfout.Source, w io.Writer) (int, error) {
		start := time.Now()
		n, err := oldBuild(ctx, s, w)
		if maxBuild < time.Minute {
			calls[fmt.Sprint(errors.Is(err, context.DeadlineExceeded))]++
			if d := time.Since(start); d > 5*time.Second { // large : le PC peut être très occupé
				t.Errorf("arrêté après %v seulement", d)
			}
		}
		return n, err
	}
	routines := runtime.NumGoroutine()
	res := execute(t, o)
	if fmt.Sprint(calls) != "map[true:4]" { // arrêté, une fois par document
		t.Errorf("fabrications arrêtées : %v", calls)
	}
	if n := runtime.NumGoroutine(); n > routines {
		t.Errorf("%d goroutines de plus : un calcul continue", n-routines)
	}

	want := map[string]string{"a.pdf": reason, "b.pdf": reason, "b (2).jpg": "groupe incomplet : b.pdf : " + reason,
		"e.pdf": reason, "f.pdf": reason, "f (2).jpg": "groupe incomplet : f.pdf : " + reason}
	if got := reasons(res); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v, attendu %v", got, want)
	}
	wantNames(t, in)
	wantNames(t, o.Out, "c.pdf", "d.pdf")
	wantNames(t, o.Errors, "a.pdf", "b.pdf", "b (2).jpg", "e.pdf", "f.pdf", "f (2).jpg")
	if string(read(t, filepath.Join(o.Errors, "a.pdf"))) != "a.pdf" {
		t.Error("original modifié")
	}
}

func TestExecutePDFTermineALExpirationDuDelai(t *testing.T) {
	in, o := dirs(t)
	original := photoPDF(t)
	write(t, filepath.Join(in, "plan.pdf"), original)

	synctest.Test(t, func(t *testing.T) {
		oldBuild := build
		t.Cleanup(func() { build = oldBuild })
		expired := false
		build = func(ctx context.Context, s []pdfout.Source, w io.Writer) (int, error) {
			n, err := oldBuild(ctx, s, w)
			if err != nil {
				return 0, err
			}
			// L'horloge avance jusqu'au délai une fois le PDF entièrement écrit.
			<-ctx.Done()
			expired = ctx.Err() == context.DeadlineExceeded
			return n, nil
		}
		res := execute(t, o)
		if !expired {
			t.Error("Le délai de fabrication n'a pas expiré.")
		}
		if len(res.Made) != 1 || len(res.Skipped) != 0 || len(res.Warnings) != 0 {
			t.Errorf("Un seul PDF devait être créé sans avertissement. Résultat obtenu : %+v", res)
		}
	})

	wantNames(t, in)
	wantNames(t, o.Out, "plan.pdf")
	wantNames(t, o.Done, "plan.pdf")
	wantNames(t, o.Errors)
	if n := pageCount(t, filepath.Join(o.Out, "plan.pdf")); n != 1 {
		t.Errorf("Le PDF contient %d pages au lieu d'une.", n)
	}
	if !bytes.Equal(read(t, filepath.Join(o.Done, "plan.pdf")), original) {
		t.Error("L'original a été modifié.")
	}
}

// Le délai ne vaut que pour les PDF reçus, et ne se confond ni avec un arrêt demandé, ni
// avec un dossier de sortie en panne.
func TestExecuteDelaiSansPDF(t *testing.T) {
	oldMax, oldBuild := maxBuild, build
	t.Cleanup(func() { maxBuild, build = oldMax, oldBuild })
	for name, c := range map[string]struct {
		file string
		max  time.Duration
		stop bool // arrêt demandé en route
		err  error
		left []string // ce qui reste dans l'entrée
		errs []string
	}{
		"image lente":   {"a.jpg", 0, false, nil, nil, nil},
		"arrêt demandé": {"a.pdf", time.Hour, true, ErrInterrupted, []string{"a.pdf"}, nil},
		"délai dépassé": {"a.pdf", 50 * time.Millisecond, false, nil, nil, []string{"a.pdf"}},
		"les deux":      {"a.pdf", 0, true, ErrInterrupted, []string{"a.pdf"}, nil},
		"dans le délai": {"a.pdf", time.Hour, false, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			if c.file == "a.jpg" {
				put(t, "petit.jpg", filepath.Join(in, c.file))
			} else {
				write(t, filepath.Join(in, c.file), photoPDF(t))
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			maxBuild = c.max
			build = func(ctx context.Context, s []pdfout.Source, w io.Writer) (int, error) {
				if c.stop {
					cancel()
				}
				select { // une fabrication qui dure 100 ms
				case <-ctx.Done():
				case <-time.After(100 * time.Millisecond):
				}
				return oldBuild(ctx, s, w)
			}
			_, err := Execute(ctx, o)
			if err != c.err {
				t.Errorf("erreur %v, attendu %v", err, c.err)
			}
			wantNames(t, in, c.left...)
			wantNames(t, o.Errors, c.errs...)
			if entries, _ := os.ReadDir(o.Out); len(entries) != 1-len(c.left)-len(c.errs) {
				t.Errorf("PDF : %v", entries)
			}
		})
	}
}
