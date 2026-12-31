package run

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/imgload"
	"alchidocs/internal/ocr"
	"alchidocs/internal/pdfout"
)

type lecture func(context.Context, imgload.Page) (ocr.Result, error)

func (l lecture) Read(ctx context.Context, p imgload.Page) (ocr.Result, error) { return l(ctx, p) }
func (l lecture) Stopped() bool                                                { return false }

func mot(s string) ocr.Result { return ocr.Result{Words: []ocr.Word{{Text: s, W: 10, H: 10}}} }

func TestRepliOCR(t *testing.T) {
	for _, cause := range []string{"délai", "panique", "écriture"} {
		t.Run(cause, func(t *testing.T) {
			in, o := dirs(t)
			o.LimitInputs = true
			o.reader = lecture(func(context.Context, imgload.Page) (ocr.Result, error) { return mot("NOTE"), nil })
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			old, limit := build, maxBuild
			t.Cleanup(func() { build, maxBuild = old, limit })
			maxBuild = 250 * time.Millisecond
			calls := 0
			build = func(ctx context.Context, s []pdfout.Source, w io.Writer) (int, error) {
				calls++
				if len(s[0].Text) > 0 {
					switch cause {
					case "délai":
						<-ctx.Done()
						return 0, ctx.Err()
					case "panique":
						panic("ajout impossible")
					default:
						w.(*trackWriter).err = errors.New("écriture interrompue")
						return 0, errBuild
					}
				}
				if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
					t.Fatal("délai manquant ou épuisé")
				}
				return old(ctx, s, w)
			}
			r, err := Execute(context.Background(), o)
			wantNames(t, o.Done, "a.jpg")
			wantNames(t, o.Errors)
			wantNames(t, o.Out, "a.pdf")
			if err != nil || calls != 2 || len(r.Made) != 1 || len(r.Warnings) == 0 || pageCount(t, r.Made[0].PDF) != 1 {
				t.Fatalf("%v, %d appels, %+v", err, calls, r)
			}
			s := r.Made[0].OCR
			if s.Read != 0 || s.Failed != 1 || strings.Contains(s.String(), "cherchable") {
				t.Fatal(s)
			}
		})
	}
}

func TestArretOCR(t *testing.T) {
	in, o := dirs(t)
	o.Finish = true
	for _, name := range []string{"a.jpg", "a (2).jpg", "b.jpg"} {
		put(t, "petit.jpg", filepath.Join(in, name))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	o.reader = lecture(func(page context.Context, _ imgload.Page) (ocr.Result, error) {
		calls++
		cancel()
		select {
		case <-page.Done():
			return ocr.Result{}, page.Err()
		case <-time.After(time.Second):
			t.Error("lecture toujours active après arrêt")
			return mot("NOTE"), nil
		}
	})
	r, err := Execute(ctx, o)
	if !errors.Is(err, ErrInterrupted) || calls != 1 || len(r.Made) != 1 || pageCount(t, r.Made[0].PDF) != 2 {
		t.Fatal(err, calls, r)
	}
	if s := r.Made[0].OCR; s == nil || s.Skipped != 2 || s.Failed+s.Read+s.Empty != 0 {
		t.Fatal(s)
	}
	wantNames(t, o.Done, "a.jpg", "a (2).jpg")
	wantNames(t, o.Errors)
	wantNames(t, in, "b.jpg")
}

func TestArretApresLectureOCR(t *testing.T) {
	in, o := dirs(t)
	o.Finish = true
	for _, name := range []string{"a.jpg", "a (2).jpg", "b.jpg"} {
		put(t, "petit.jpg", filepath.Join(in, name))
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	o.reader = lecture(func(page context.Context, _ imgload.Page) (ocr.Result, error) {
		calls++
		if calls == 1 {
			return mot("PLAN 4512"), nil
		}
		cancel()
		return ocr.Result{}, page.Err()
	})
	r, err := Execute(ctx, o)
	if !errors.Is(err, ErrInterrupted) || calls != 2 || len(r.Made) != 1 || pageCount(t, r.Made[0].PDF) != 2 {
		t.Fatal(err, calls, r)
	}
	s := r.Made[0].OCR
	if s == nil || s.InsertFailed != 1 || s.Failed != 1 || s.Skipped != 1 ||
		s.Read+s.Empty+s.Failed+s.Skipped+s.Unsearchable != 2 || s.Read != s.Preserved+s.Partial || s.Read != 0 {
		t.Fatalf("repli incomplet : %+v", s)
	}
	wantNames(t, o.Done, "a.jpg", "a (2).jpg")
	wantNames(t, o.Errors)
	wantNames(t, in, "b.jpg")
}

func TestBilanOCR(t *testing.T) {
	for _, tc := range []struct{ name, text string }{{"blanche", ""}, {"remplacement", "NOTE Ω"}, {"panne", ""}, {"PDF reçu", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			in, o := dirs(t)
			if tc.name == "PDF reçu" {
				write(t, filepath.Join(in, "a.pdf"), photoPDF(t))
			} else {
				put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			}
			o.reader = lecture(func(context.Context, imgload.Page) (ocr.Result, error) {
				if tc.name == "panne" {
					return ocr.Result{}, errors.New("lecture impossible")
				}
				if tc.text == "" {
					return ocr.Result{}, nil
				}
				return mot(tc.text), nil
			})
			r := execute(t, o)
			s := r.Made[0].OCR
			if tc.name == "PDF reçu" {
				if s != nil {
					t.Fatal(s)
				}
				return
			}
			if s == nil || (tc.text != "" && s.Replaced != 1) || strings.Contains(s.Notice, "cherchable") != (s.Read > 0) || tc.text != "" && !strings.Contains(s.String(), "remplac") {
				t.Fatal(s)
			}
		})
	}
}

func TestTexteConserve(t *testing.T) {
	for _, tc := range []struct {
		text                          string
		read, partial, lost, replaced int
	}{{"NOTE", 1, 0, 0, 0}, {"A\x00B", 1, 1, 0, 1}, {"東 京", 0, 0, 1, 2}} {
		t.Run(tc.text, func(t *testing.T) {
			in, o := dirs(t)
			o.Report = filepath.Join(filepath.Dir(in), "suivi.csv")
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			o.reader = lecture(func(context.Context, imgload.Page) (ocr.Result, error) { return mot(tc.text), nil })
			r := execute(t, o)
			s := r.Made[0].OCR
			raw, err := json.Marshal(s)
			var fields map[string]any
			if err != nil || json.Unmarshal(raw, &fields) != nil || fields["preserved"] != float64(tc.read-tc.partial) || fields["partial"] != float64(tc.partial) || fields["unsearchable"] != float64(tc.lost) || s.Read != tc.read || s.Replaced != tc.replaced || strings.Contains(s.Notice, "cherchable") != (tc.read > 0) {
				t.Fatalf("Bilan incorrect %s", raw)
			}
			csv, err := os.ReadFile(o.Report)
			var total Reading
			total.Add(s)
			for _, line := range []string{string(csv), Bilan(r, o.Out), total.String()} {
				if err != nil || !strings.Contains(line, s.String()) || !strings.Contains(line, "Texte conservé") || !strings.Contains(line, "en partie remplacé") || !strings.Contains(line, "sans texte utilisable") {
					t.Fatal(s, err)
				}
			}
		})
	}
}

func TestBudgetOCR(t *testing.T) {
	for _, tc := range []struct {
		name string
		n    int
		word string
	}{{"mots", 20000, "ok"}, {"octets", 1024, strings.Repeat("x", 1024)}, {"dépassement", 19000, "ok"}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			l := lecture(func(context.Context, imgload.Page) (ocr.Result, error) {
				calls++
				words := make([]ocr.Word, tc.n)
				for i := range words {
					words[i].Text = tc.word
				}
				return ocr.Result{Words: words}, nil
			})
			s := new(Result).recognize(context.Background(), l, []pdfout.Source{{Pages: make([]imgload.Page, 12)}})
			want := map[string]int{"mots": 5, "octets": 8, "dépassement": 6}[tc.name]
			if calls != want || s.Skipped != 12-s.Read || s.Failed != 0 || !strings.Contains(s.String(), "non traitées") {
				t.Fatal(calls, s)
			}
		})
	}
}

func TestRepliMixteOCR(t *testing.T) {
	in, o := dirs(t)
	o.Report = filepath.Join(filepath.Dir(in), "suivi.csv")
	for _, name := range []string{"a.jpg", "a (2).jpg"} {
		put(t, "petit.jpg", filepath.Join(in, name))
	}
	words := []string{"東 京", "NOTE"}
	o.reader = lecture(func(context.Context, imgload.Page) (ocr.Result, error) {
		w := words[0]
		words = words[1:]
		return mot(w), nil
	})
	old := build
	t.Cleanup(func() { build = old })
	build = func(ctx context.Context, s []pdfout.Source, w io.Writer) (int, error) {
		if len(s[1].Text) > 0 {
			return 0, errBuild
		}
		return old(ctx, s, w)
	}
	r, err := Execute(t.Context(), o)
	if err != nil || len(r.Made) != 1 || pageCount(t, r.Made[0].PDF) != 2 {
		t.Fatal(err, r)
	}
	s := r.Made[0].OCR
	raw, _ := json.Marshal(s)

	var f struct {
		Replaced, Unsearchable, Read, Failed int
		Insert                               int `json:"insert_failed"`
	}
	if json.Unmarshal(raw, &f) != nil || f.Replaced != 2 || f.Unsearchable != 1 || f.Insert != 1 || f.Read != 0 || f.Failed != 1 {
		t.Fatalf("%s", raw)
	}
	csv, err := os.ReadFile(o.Report)
	var total Reading
	total.Add(s)
	for _, line := range []string{string(csv), Bilan(r, o.Out), total.String()} {
		if err != nil || !strings.Contains(line, "Caractères non représentables : 2") || !strings.Contains(line, "sans texte utilisable : 1") || !strings.Contains(line, "échec lors de l’ajout du texte : 1") || strings.Contains(line, "cherchable") {
			t.Fatal(line, err)
		}
	}
}
