package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/cli"
	"alchidocs/internal/imgload"
	"alchidocs/internal/run"
)

func TestPlafond(t *testing.T) {
	for _, header := range [][]byte{nil, {1}, make([]byte, 8), le.AppendUint64(nil, imgload.MemoryCap+1)} {
		var request bytes.Buffer
		if _, e := protocol(&request, bytes.NewReader(header), []byte("Jardin")); e == nil || request.Len() != 0 {
			t.Fatal("envoi avant confirmation")
		}
	}
	var answer, req bytes.Buffer
	binary.Write(&answer, le, uint64(imgload.MemoryCap))
	answer.WriteString("sortie")
	pdf, e := protocol(&req, &answer, []byte("abc"))
	if e != nil || string(pdf) != "sortie" || req.String() != "\x03\x00\x00\x00abc" {
		t.Fatal(e)
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestSortieBornee(t *testing.T) {
	r := io.MultiReader(bytes.NewReader(le.AppendUint64(nil, 1024)), zeros{})
	if _, err := protocol(io.Discard, r, []byte("x")); err == nil {
		t.Fatal("sortie excessive acceptée")
	}
}

func TestRefusAvantLancement(t *testing.T) {
	never := func(context.Context, []byte) ([]byte, error) { t.Fatal("lancement avant le tri"); return nil, nil }
	for _, data := range [][]byte{nil, []byte("PK"), zipData(t, officeFixture([2]string{"../a.xml", ""})), zipData(t, officeFixture([2]string{"word/extra.xml", "<documentProtection/>"})), []byte("\xd0\xcf\x11\xe0")} {
		if _, _, reason, _ := prepare(t.Context(), "x.docx", data, never); reason == "" {
			t.Error("fichier accepté")
		}
	}
}

func TestSeuils(t *testing.T) {
	j := inspection{}
	if err := j.characters("a", "t", strings.Repeat("A", maxText+1)); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestMacrosEtSortiePartielle(t *testing.T) {
	data := zipData(t, officeFixture([2]string{"word/vbaProject.bin", "inert"}))
	called := false
	pdf, w, r, _ := prepare(t.Context(), "plan.docm", data, func(context.Context, []byte) ([]byte, error) { called = true; return []byte("%PDF-1.7\n%%EOF"), nil })
	if !called || w != "" || pdf != nil || r == "" {
		t.Fatal(called, w, r)
	}
}

func folders(t *testing.T) run.Options {
	dir := t.TempDir()
	o := run.Options{In: []string{filepath.Join(dir, "in")}, Out: filepath.Join(dir, "PDF"), Done: filepath.Join(dir, "Traités"), Errors: filepath.Join(dir, "Erreurs"), RefusePDF: true}
	for _, p := range []string{o.In[0], o.Out, o.Done, o.Errors} {
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	cli.MemoryCapped = true
	t.Cleanup(func() { cli.MemoryCapped = false })
	run.AdditionalFormat, run.AdditionalPDF = recognized, convert
	t.Cleanup(func() { run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	return o
}

func TestRangementEchec(t *testing.T) {
	for _, reason := range []string{"délai dépassé", "auxiliaire arrêté", "plafond non confirmé"} {
		o := folders(t)
		run.AdditionalPDF = func(ctx context.Context, p string) ([]byte, string, string, error) {
			data, e := os.ReadFile(p)
			if e != nil {
				t.Fatal(e)
			}
			return prepare(ctx, p, data, func(context.Context, []byte) ([]byte, error) { return nil, errors.New(reason) })
		}
		name := "plan.docx"
		data := wordDocument(t, "Jardin")
		if e := os.WriteFile(filepath.Join(o.In[0], name), data, 0600); e != nil {
			t.Fatal(e)
		}
		r, e := run.Execute(t.Context(), o)
		if e != nil || len(r.Made) != 0 || len(r.Skipped) != 1 || r.Skipped[0].Reason != reason {
			t.Fatal(e, r)
		}
		saved, e := os.ReadFile(filepath.Join(o.Errors, name))
		if e != nil || !bytes.Equal(data, saved) {
			t.Fatal("original perdu")
		}
		for _, p := range []string{o.Out, o.Done, o.In[0]} {
			if list, e := os.ReadDir(p); e != nil || len(list) != 0 {
				t.Fatal(list, e)
			}
		}
	}
}
