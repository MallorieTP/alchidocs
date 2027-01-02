package rendu

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/auxiliaire"
	"alchidocs/internal/imgload"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == Command {
		// Simuler un arrêt brutal puis un blocage, uniquement dans le binaire de test.
		if auxiliaire.Announce(os.Stdout, imgload.MemoryCap) == nil {
			var req request
			if binary.Read(os.Stdin, binary.LittleEndian, &req) == nil && req.Size <= MaxBytes {
				io.CopyN(io.Discard, os.Stdin, int64(req.Size))
				if req.Page == 0 {
					if reply(os.Stdout, 0, []byte{3}, nil) != nil {
						os.Exit(2)
					}
					binary.Read(os.Stdin, binary.LittleEndian, &req.Page)
				}
				if req.DPI == 201 {
					// La première image arrive, mais le tube des demandes est déjà fermé.
					if req.Page == 1 {
						os.Stdin.Close()
					}
					var b bytes.Buffer
					if png.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 1))) != nil || reply(os.Stdout, req.Page, b.Bytes(), nil) != nil {
						os.Exit(2)
					}
					if binary.Read(os.Stdin, binary.LittleEndian, &req.Page) == nil && req.Page == 0 {
						os.Exit(0)
					}
					os.Exit(2)
				}
				if req.Page == 2 {
					time.Sleep(time.Minute)
				}
			}
		}
		os.Exit(2)
	}
	os.Exit(m.Run())
}

func TestDemandeNonTransmise(t *testing.T) {
	var pages []int
	r, err := Render(t.Context(), sample("/MediaBox [0 0 72 72]"), Options{DPI: 201, Pages: []int{1, 2}}, func(n int, data []byte) error {
		pages = append(pages, n)
		return nil
	})
	if err != nil || fmt.Sprint(pages) != "[1 2]" || r.Rendered != 2 || len(r.Failed) != 0 {
		t.Fatal(pages, r, err)
	}
}

func helper(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "alchidocs.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-tags", "noasm purego", "-ldflags", "-H=windowsgui", "-o", exe, "../../cmd/alchidocs")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compilation %v %.500s", err, out)
	}
	old := command
	t.Cleanup(func() { command = old })
	command = func(ctx context.Context) (*exec.Cmd, error) {
		cmd, err := old(ctx)
		if err == nil {
			cmd.Path, cmd.Args[0] = exe, exe
		}
		return cmd, err
	}
}

// Un carré rouge en bas à gauche de la zone visible.
func sample(boxes ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := []int{}
	obj := func(s string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	var kids strings.Builder
	for i := range boxes {
		fmt.Fprintf(&kids, "%d 0 R ", 4+i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(boxes), kids.String()))
	content := "1 0 0 rg 20 30 36 36 re f\n"
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	for _, box := range boxes {
		obj("<< /Type /Page /Parent 2 0 R /Resources << >> /Contents 3 0 R " + box + " >>")
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}

func TestNatif(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_OCR") != "1" {
		t.Skip("essais Windows désactivés")
	}
	helper(t)
	const box = "/MediaBox [0 0 300 400] /CropBox [20 30 164 246]"
	pdf := sample(box, box+" /Rotate 90", "/MediaBox [0 0 288 144]")
	for _, format := range []string{"png", "jpeg"} {
		t.Run(format, func(t *testing.T) {
			next := 1
			r, err := Render(t.Context(), pdf, Options{Format: format}, func(n int, data []byte) error {
				if n != next {
					t.Fatalf("page %d au lieu de %d", n, next)
				}
				next++
				im, f, e := image.Decode(bytes.NewReader(data))
				if e != nil || f != format {
					t.Fatal(f, e)
				}
				checkDPI(t, data, format, 150)
				want := []image.Point{{300, 450}, {450, 300}, {600, 300}}[n-1]
				if im.Bounds().Size() != want {
					t.Fatalf("page %d : %v au lieu de %v", n, im.Bounds(), want)
				}
				pt := []image.Point{{35, 415}, {35, 35}, {75, 200}}[n-1]
				red := color.NRGBAModel.Convert(im.At(pt.X, pt.Y)).(color.NRGBA)
				white := color.NRGBAModel.Convert(im.At(200, 150)).(color.NRGBA)
				if red.R < 240 || red.G > 15 || red.B > 15 || red.A != 255 || min(white.R, white.G, white.B, white.A) < 245 {
					t.Fatalf("page %d : rouge %v blanc %v", n, red, white)
				}
				return nil
			})
			if err != nil || r.Pages != 3 || r.Rendered != 3 {
				t.Fatal(r, err)
			}
		})
	}
	t.Run("résolution et sélection", func(t *testing.T) {
		for _, dpi := range []int{72, 151, 600} {
			r, err := Render(t.Context(), sample(box, box+" /Rotate 270"), Options{Pages: []int{2}, DPI: dpi}, func(n int, data []byte) error {
				checkDPI(t, data, "png", dpi)
				im, _, err := image.Decode(bytes.NewReader(data))
				if err != nil {
					return err
				}
				if n != 2 || im.Bounds().Size() != image.Pt(3*dpi, 2*dpi) {
					t.Fatal(n, im.Bounds())
				}
				c := color.NRGBAModel.Convert(im.At(3*dpi-dpi/4, 2*dpi-dpi/4)).(color.NRGBA)
				if c.R < 240 || c.G > 15 || c.B > 15 {
					t.Fatal(c)
				}
				return nil
			})
			if err != nil || r.Rendered != 1 {
				t.Fatal(dpi, r, err)
			}
		}
	})
	t.Run("protégé", func(t *testing.T) {
		for _, pwd := range []string{"", "lecture"} {
			var b bytes.Buffer
			conf := model.NewAESConfiguration(pwd, "édition", 128)
			conf.Offline = true
			if err := api.Encrypt(t.Context(), bytes.NewReader(pdf), &b, conf); err != nil {
				t.Fatal(err)
			}
			_, err := Render(t.Context(), b.Bytes(), Options{}, func(int, []byte) error { t.Fatal("image protégée"); return nil })
			if !errors.Is(err, ErrEncrypted) {
				t.Error(err)
			}
		}
	})
	t.Run("erreurs", func(t *testing.T) {
		for _, tc := range []struct {
			pdf  []byte
			o    Options
			want error
		}{
			{pdf, Options{Pages: []int{1, 4}}, ErrMissing},
			{pdf, Options{Pages: []int{0}}, ErrPages},
			{pdf, Options{Pages: []int{2, 2}}, ErrPages},
			{pdf, Options{Pages: []int{3, 1}}, ErrPages},
			{pdf, Options{Pages: make([]int, 201)}, ErrTooBig},
			{[]byte("%PDF-1.4\nillisible\n%%EOF"), Options{}, ErrUnreadable},
			{sample(make([]string, 201)...), Options{}, ErrTooBig},
		} {
			_, err := Render(t.Context(), tc.pdf, tc.o, func(int, []byte) error { t.Fatal("image inattendue"); return nil })
			if !errors.Is(err, tc.want) {
				t.Errorf("%v au lieu de %v", err, tc.want)
			}
		}
	})
	t.Run("plafond et suite", func(t *testing.T) {
		if !errors.Is(Serve(nil, nil, false), auxiliaire.ErrNoCap) {
			t.Fatal("absence de plafond acceptée")
		}
		r, err := Render(t.Context(), sample("/MediaBox [0 0 10000 10000]", box), Options{DPI: 72}, func(n int, b []byte) error {
			if n != 2 {
				t.Fatal(n)
			}
			return nil
		})
		if !errors.Is(err, ErrPixels) || r.Rendered != 1 || len(r.Failed) != 1 || r.Failed[0] != 1 {
			t.Fatal(r, err)
		}
	})
	t.Run("mémoire", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd, err := command(ctx)
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stdin = bytes.NewReader(nil)
		b, err := cmd.Output()
		if err == nil || len(b) != 8 || binary.LittleEndian.Uint64(b) != imgload.MemoryCap {
			t.Fatal("plafond non confirmé", err)
		}
		old := imgload.MemoryBudget
		defer func() { imgload.MemoryBudget = old }()
		imgload.MemoryBudget = 1
		_, err = Render(ctx, pdf, Options{}, func(int, []byte) error { t.Fatal("budget dépassé"); return nil })
		if !errors.Is(err, imgload.ErrMemory) {
			t.Fatal(err)
		}
	})
	t.Run("arrêt du destinataire", func(t *testing.T) {
		stop := errors.New("écriture interrompue")
		r, err := Render(t.Context(), pdf, Options{}, func(int, []byte) error { return stop })
		if !errors.Is(err, stop) || r.Rendered != 0 {
			t.Fatal(r, err)
		}
	})
	t.Run("arrêt brutal puis délai par page", func(t *testing.T) {
		real := command
		defer func() { command = real }()
		calls := 0
		command = func(ctx context.Context) (*exec.Cmd, error) {
			calls++
			// Le premier compte puis tombe, le second bloque, le troisième reprend.
			if calls <= 2 {
				return auxiliaire.Command(ctx, Command)
			}
			return real(ctx)
		}
		r, err := Render(t.Context(), pdf, Options{}, func(n int, _ []byte) error {
			if n != 3 {
				t.Fatal("page interrompue livrée")
			}
			return nil
		})
		if calls != 3 || !errors.Is(err, ErrInterrupted) || !errors.Is(err, ErrTimeout) || r.Rendered != 1 || len(r.Failed) != 2 || r.Failed[0] != 1 || r.Failed[1] != 2 {
			t.Fatal(r, err)
		}
	})
	t.Run("arrêt", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r, err := Render(ctx, pdf, Options{Pages: []int{2, 3}}, func(n int, b []byte) error {
			if n != 2 {
				t.Fatal(n)
			}
			cancel()
			return nil
		})
		if !errors.Is(err, context.Canceled) || r.Rendered != 1 {
			t.Fatal(r, err)
		}
	})
	t.Run("échéance", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		_, err := Render(ctx, pdf, Options{}, func(int, []byte) error { t.Fatal("image après échéance"); return nil })
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
}

func TestBanc(t *testing.T) {
	dir := os.Getenv("ALCHIDOCS_ESSAI_RENDU")
	if dir == "" {
		t.Skip("banc désactivé")
	}
	if filepath.Clean(dir) == ".banc" {
		dir = filepath.Join("..", "..", ".banc")
	}
	helper(t)
	out := filepath.Join(dir, "sortie")
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path == out {
			return filepath.SkipDir
		}
		if !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".pdf") {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		t.Run(rel, func(t *testing.T) {
			info, err := entry.Info()
			if err != nil || info.Size() > MaxBytes {
				t.Fatal("fichier hors limite", err)
			}
			pdf, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(out, filepath.Dir(rel))
			if err = os.MkdirAll(folder, 0700); err != nil {
				t.Fatal(err)
			}
			for _, format := range []string{"png", "jpeg"} {
				_, err = Render(t.Context(), pdf, Options{Format: format}, func(n int, data []byte) error {
					name := fmt.Sprintf("%s-%03d.%s", strings.TrimSuffix(entry.Name(), filepath.Ext(path)), n, format)
					return os.WriteFile(filepath.Join(folder, name), data, 0600)
				})
				if err != nil {
					t.Error(err)
				}
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSessionScans(t *testing.T) {
	if os.Getenv("ALCHIDOCS_ESSAI_OCR") != "1" {
		t.Skip("essais Windows désactivés")
	}
	helper(t)
	launch := command
	var child *exec.Cmd
	command = func(ctx context.Context) (*exec.Cmd, error) {
		if child != nil {
			t.Fatal("deuxième session")
		}
		var err error
		child, err = launch(ctx)
		return child, err
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const box = "/MediaBox [0 0 72 72]"
	page, stop := Scans(ctx, sample(box, box, box, box))
	defer stop()
	if child != nil {
		t.Fatal("démarrage anticipé")
	}
	for _, n := range []int{1, 3} {
		cfg, err := png.DecodeConfig(bytes.NewReader(page(n)))
		if err != nil || cfg.Width != 200 || cfg.Height != 200 {
			t.Fatal(n, cfg, err)
		}
	}
	cancel()
	if page(4) != nil {
		t.Fatal("rendu après arrêt")
	}
	stop()
	if child == nil || child.ProcessState == nil {
		t.Fatal("auxiliaire encore actif")
	}
}
