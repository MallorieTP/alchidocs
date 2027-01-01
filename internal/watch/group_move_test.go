package watch

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"alchidocs/internal/plainfile"
	"alchidocs/internal/run"
)

func TestNoteMillePages(t *testing.T) {
	b := newBench(t)
	doc := make([]run.Entry, 1000)
	names := make([]string, len(doc))
	for i := range doc {
		names[i] = fmt.Sprintf("%s (%04d).jpg", strings.Repeat("é", 244), i+1)
		doc[i].Path = b.path(names[i])
	}
	if !b.w.begin(doc) {
		t.Fatal("La note de mille pages a été refusée.")
	}
	text, err := plainfile.Read(b.w.notePath(), maxNote)
	if err != nil || string(text) != "1\x00"+strings.Join(names, "\x00") {
		t.Fatal("La liste des pages doit être relue en entier.")
	}
	b.w.end()
	if err := writeNote(b.w.notePath(), strings.Repeat("x", 1<<20)); err != nil {
		t.Fatal(err)
	}
	if _, err := plainfile.Read(b.w.notePath(), maxNote); err != nil {
		t.Fatal(err)
	}
	b.w.end()
	if b.w.begin(append(append(doc, doc...), doc...)) || exists(b.w.notePath()) {
		t.Fatal("Une note trop longue ne doit pas être tronquée.")
	}
	if !b.w.begin(doc) {
		t.Fatal("Le document suivant doit pouvoir être traité.")
	}
	b.w.end()
}

// Le moteur a repéré un remplacement que la taille et la date ne révèlent pas.
func TestRangementPageSignaleeRemplacee(t *testing.T) {
	b := newBench(t)
	b.photo("Atelier.jpg")
	b.photo("Atelier (2).jpg")
	b.engine = func(files []string, _ run.Options) (run.Result, error) {
		var res run.Result
		var sources []string
		for _, name := range files {
			path := b.path(name)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			sources = append(sources, path)
			res.Unmoved = append(res.Unmoved, run.Unmoved{Path: path, Info: info})
		}
		res.Made = []run.Made{{Sources: sources, Pages: 2}}
		res.Skipped = []run.Skipped{{File: b.path("Atelier (2).jpg"), Reason: "page remplacée"}}
		b.engine = b.convertAll
		return res, nil
	}
	b.looks(20)
	b.wantCalls("Atelier.jpg+Atelier (2).jpg", "Atelier.jpg+Atelier (2).jpg")
}
