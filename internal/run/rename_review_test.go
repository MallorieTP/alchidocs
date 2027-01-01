package run

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestRenommageIncertain(t *testing.T) {
	for _, name := range []string{"Plan.jpg", "Plan (2).jpg"} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			for _, page := range []string{"Plan.jpg", "Plan (2).jpg", "Vitrine.jpg"} {
				put(t, "petit.jpg", filepath.Join(in, page))
			}
			src, dst := filepath.Join(in, name), filepath.Join(o.Done, name)
			old := rename
			t.Cleanup(func() { rename = old })
			rename = func(from, to string) error {
				err := old(from, to)
				if from == src && err == nil {
					return syscall.EIO
				}
				return err
			}
			res := execute(t, o)
			warnings := strings.Join(res.Warnings, " ")
			if !res.ManualReview || !strings.Contains(warnings, src) || !strings.Contains(warnings, dst) {
				t.Errorf("Le déplacement incertain doit indiquer les deux emplacements. %v", res.Warnings)
			}
			wantNames(t, o.Out, "Plan.pdf")
			if pageCount(t, filepath.Join(o.Out, "Plan.pdf")) != 2 {
				t.Fatal("Le PDF doit contenir les deux pages.")
			}
		})
	}
}

func TestRenommageEtRemplacementAMemeDate(t *testing.T) {
	in, o := dirs(t)
	src := filepath.Join(in, "Devis.jpg")
	put(t, "petit.jpg", src)
	put(t, "petit.jpg", filepath.Join(in, "Devis (2).jpg"))
	next := strings.Repeat("x", len(read(t, src)))
	replace := twinOf(t, src, next)
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(from, to string) error {
		err := old(from, to)
		if from == src && err == nil {
			replace()
			return syscall.EEXIST
		}
		return err
	}
	res := execute(t, o)
	if !res.ManualReview || string(read(t, src)) != next {
		t.Fatal("La page de remplacement doit rester en place pour vérification.")
	}
	wantNames(t, o.Done, "Devis.jpg")
	wantNames(t, in, "Devis.jpg", "Devis (2).jpg")
}
