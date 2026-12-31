package run

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"alchidocs/internal/pdfout"
)

// Une demande d'arrêt pendant la fabrication : avec Finish, le document en cours est
// fini et rangé, le suivant n'est pas commencé. Sans, il est abandonné, entier.
func TestFinish(t *testing.T) {
	for name, finish := range map[string]bool{"finir": true, "abandonner": false} {
		t.Run(name, func(t *testing.T) {
			in, o := reportDirs(t)
			o.Finish = finish
			for _, n := range []string{"a.jpg", "a (2).jpg", "b.jpg"} {
				put(t, "petit.jpg", filepath.Join(in, n))
			}
			ctx, cancel := context.WithCancel(context.Background())
			old := build
			build = func(ctx context.Context, s []pdfout.Source, w io.Writer) (int, error) {
				cancel()
				return old(ctx, s, w)
			}
			t.Cleanup(func() { build = old })

			res, err := Execute(ctx, o)

			if err != ErrInterrupted || len(res.Skipped)+len(res.Warnings) != 0 {
				t.Errorf("%v, %+v", err, res)
			}
			if !finish {
				wantNames(t, in, "a.jpg", "a (2).jpg", "b.jpg")
				wantNames(t, o.Out)
				return
			}
			wantNames(t, in, "b.jpg")
			wantNames(t, o.Out, "a.pdf")
			wantNames(t, o.Done, "a.jpg", "a (2).jpg")
			if len(res.Made) != 1 || pageCount(t, res.Made[0].PDF) != 2 || len(rows(t, o.Report)) != 3 {
				t.Errorf("%+v", res)
			}
		})
	}
}
