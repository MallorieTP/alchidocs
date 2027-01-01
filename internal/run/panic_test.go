package run

import (
	"path/filepath"
	"reflect"
	"testing"

	"alchidocs/internal/imgload"
	"alchidocs/internal/pdfout"
)

const unexpectedReason = "erreur inattendue pendant la conversion (document laissé en place)"

// Un document qui fait paniquer le programme reste en place, entier ; les autres
// sont convertis.
func TestExecutePanique(t *testing.T) {
	in, o := reportDirs(t)
	for _, n := range []string{"a.jpg", "b.jpg", "b (2).jpg", "c.jpg"} {
		put(t, "petit.jpg", filepath.Join(in, n))
	}
	old := loadFile
	loadFile = func(path string, q imgload.Quality) (pdfout.Source, error) {
		if filepath.Base(path) == "b (2).jpg" {
			panic("boum")
		}
		return old(path, q)
	}
	t.Cleanup(func() { loadFile = old })
	calls := recorder(&o)

	res := execute(t, o)

	want := map[string]string{"b.jpg": unexpectedReason, "b (2).jpg": unexpectedReason}
	if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Made) != 2 || len(res.Warnings) != 0 || res.ExitCode() != 1 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
	wantNames(t, in, "b.jpg", "b (2).jpg")
	wantNames(t, o.Out, "a.pdf", "c.pdf")
	wantNames(t, o.Errors)
	if got := rows(t, o.Report); len(got) != 5 {
		t.Errorf("suivi : %q", got)
	}
	if n := len(*calls); n != 5 {
		t.Errorf("%d appels à Progress", n)
	}
}

// Une panique pendant le rangement du groupe impose une vérification.
// Le PDF est annoncé et la page suivante ne part pas seule.
func TestExecutePaniqueAuRangement(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "a (2).jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))
	old := rename
	rename = func(src, dst string) error {
		if n := filepath.Base(src); n == "a.jpg" || n == "notes.docx" {
			panic("boum")
		}
		return old(src, dst)
	}
	t.Cleanup(func() { rename = old })

	res := execute(t, o)

	if len(res.Made) != 1 || res.Made[0].Pages != 2 || !res.ManualReview || len(res.Unmoved) != 2 || len(res.Warnings) != 2 || !reflect.DeepEqual(reasons(res), map[string]string{"notes.docx": unsupported}) {
		t.Errorf("%+v", res)
	}
	wantNames(t, in, "a.jpg", "a (2).jpg", "notes.docx")
	wantNames(t, o.Done)
	wantNames(t, o.Errors)
}
