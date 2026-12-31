package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/run"
	"alchidocs/internal/watch"
)

func TestPonctuationSignificative(t *testing.T) {
	for _, text := range []string{"Remise de dix %", "Taux en ‰", "Repère ＃", "Intervalle A–B", "Dosage ٪"} {
		i, err := Preflight("fiche.docx", wordDocument(t, text))
		if err != nil {
			t.Fatal(err)
		}
		if note := i.note(); !strings.HasPrefix(note, run.ReviewPrefix) || !strings.Contains(note, "ponctuation") {
			t.Errorf("%q : %s", text, note)
		}
	}
	i, err := Preflight("sentier.docx", wordDocument(t, "Chemin du lac"))
	if err != nil || i.note() != run.WordNotice {
		t.Fatal(err, i.note())
	}
}

// L’arrêt arrive dans le convertisseur. Seul le document déjà engagé doit
// finir, même si d’autres fichiers sont prêts au même passage.
func TestFinDocumentWord(t *testing.T) {
	for _, note := range []string{run.WordNotice, run.ReviewPrefix + " · Ponctuation"} {
		t.Run(note, func(t *testing.T) {
			o := folders(t)
			photo := filepath.Join(t.TempDir(), "lac.jpg")
			data, err := os.ReadFile(filepath.Join("..", "testdata", "petit.jpg"))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(photo, data, 0600); err != nil {
				t.Fatal(err)
			}
			r, err := run.Execute(t.Context(), run.Options{In: []string{photo}, Out: t.TempDir()})
			if err != nil || len(r.Made) != 1 {
				t.Fatal(err, r)
			}
			pdf, err := os.ReadFile(r.Made[0].PDF)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"arbre.docx", "verger.docx"} {
				if err := os.WriteFile(filepath.Join(o.In[0], name), []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			calls := 0
			run.AdditionalPDF = func(active context.Context, path string) ([]byte, string, string, error) {
				calls++
				cancel()
				if active.Err() != nil {
					return nil, "", "interrompu", nil
				}
				return pdf, note, "", nil
			}
			var log bytes.Buffer
			var warning bool
			o.BureauWarning = &warning
			o.Report = filepath.Join(t.TempDir(), "suivi.csv")
			o.Log = filepath.Join(t.TempDir(), "journal.txt")
			err = watch.Run(ctx, watch.Config{Options: o, Every: 20 * time.Millisecond, Stdout: &log})
			if err != nil || calls != 1 || warning != (note != run.WordNotice) {
				t.Fatal(err, calls, warning, log.String())
			}
			for _, name := range []string{o.Report, o.Log} {
				b, err := os.ReadFile(name)
				if err != nil || !bytes.Contains(b, []byte(note)) || !bytes.Contains(b, []byte("arbre.docx")) {
					t.Fatal(err, string(b))
				}
			}
			for _, path := range []string{filepath.Join(o.Done, "arbre.docx"), filepath.Join(o.In[0], "verger.docx")} {
				if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
					t.Fatal(err, path)
				}
			}
			if entries, err := os.ReadDir(o.Errors); err != nil || len(entries) != 0 {
				t.Fatal(err, entries)
			}
			if _, err := os.Stat(filepath.Join(o.Out, "arbre.pdf")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestExpirationWordEnSurveillance(t *testing.T) {
	o := folders(t)
	name := "cartographie.docx"
	if err := os.WriteFile(filepath.Join(o.In[0], name), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	var warning bool
	o.BureauWarning = &warning
	calls := 0
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		calls++
		cancel()
		return nil, "", "délai dépassé ou conversion interrompue", nil
	}
	var log bytes.Buffer
	cfg := watch.Config{Options: o, Every: 20 * time.Millisecond, Stdout: &log}
	if err := watch.Run(ctx, cfg); err != nil || !warning || !strings.Contains(log.String(), "délai dépassé") {
		t.Fatal(err, log.String())
	}
	if data, err := os.ReadFile(filepath.Join(o.Errors, name)); err != nil || string(data) != "original" {
		t.Fatal(err)
	}
	if pdf, err := os.ReadDir(o.Out); err != nil || len(pdf) != 0 {
		t.Fatal(err, pdf)
	}
	// Après redémarrage, l’original refusé ne repasse pas dans le moteur.
	again, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	if err := watch.Run(again, cfg); err != nil || calls != 1 {
		t.Fatal(err, calls, log.String())
	}
}
