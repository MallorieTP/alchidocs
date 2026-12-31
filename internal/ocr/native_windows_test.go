package ocr_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/cli"
	"alchidocs/internal/imgload"
	"alchidocs/internal/ocr"
	"alchidocs/internal/run"
	"alchidocs/internal/watch"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	"golang.org/x/sys/windows"
)

// Le binaire de test remplace l'exécutable pour provoquer de vraies pannes
// dans le processus fils. Aucun de ces réglages ne figure dans le programme.
func TestMain(m *testing.M) {
	if exe := os.Getenv("ESSAI_PARENT_OCR"); exe != "" {
		cmd := exec.Command(exe, ocr.Command)
		cmd.Stdin = os.Stdin
		if err := cmd.Start(); err != nil {
			os.Exit(2)
		}
		fmt.Println(cmd.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(2)
	}
	if len(os.Args) != 2 || os.Args[1] != ocr.Command {
		os.Exit(m.Run())
	}
	mode := os.Getenv("ESSAI_AUXILIAIRE")
	if mode == "arrêt avant réponse" {
		os.Exit(2)
	}
	if mode == "tâche sans plafond" {
		// Isoler le fils dans une tâche Windows sans limite mémoire.
		// Même si le démarrage annonce un succès, Serve doit interroger Windows.
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil || windows.AssignProcessToJobObject(job, windows.CurrentProcess()) != nil {
			os.Exit(2)
		}
		cli.MemoryCapped = true
		os.Exit(cli.Main(os.Args[1:], "", "", os.Stdout, os.Stderr, nil))
	}
	if mode == "" {
		if err := ocr.ServeTest(); err != nil {
			if !errors.Is(err, ocr.Unavailable) {
				os.Exit(2)
			}
			os.Exit(3)
		}
		os.Exit(0)
	}
	if mode == "plafond excessif" || mode == "plafond nul" || mode == "plafond manquant" {
		limit := uint64(0)
		if mode == "plafond excessif" {
			limit = 4<<30 + 1
		}
		if mode != "plafond manquant" {
			binary.Write(os.Stdout, binary.LittleEndian, limit)
		} else {
			os.Stdout.Close()
		}
		os.Exit(4)
	}
	binary.Write(os.Stdout, binary.LittleEndian, uint64(imgload.MemoryCap))
	var size [2]uint32
	if binary.Read(os.Stdin, binary.LittleEndian, &size) != nil {
		os.Exit(2)
	}
	switch mode {
	case "refus", "moteur absent":
		code := uint32(0x80070005)
		if mode == "moteur absent" {
			code = 0x80040154
		}
		fmt.Printf(`{"hresult":%d}`, code)
		os.Exit(2)
	case "sans plafond":
		os.Exit(4)
	case "lent":
		time.Sleep(5 * time.Second)
		fallthrough
	case "sans espace":
		io.Copy(io.Discard, io.LimitReader(os.Stdin, int64(size[0])*int64(size[1])))
		fmt.Print(`{"Words":[{"Text":"PLAN4512","W":10,"H":10}]}`)
		os.Exit(0)
	case "mauvaise lecture":
		io.CopyN(io.Discard, os.Stdin, int64(size[0])*int64(size[1]))
		fmt.Print(`{"Words":[{"Text":"NOTE","W":10,"H":10}]}`)
		os.Exit(0)
	}
	if mode == "panne initiale" {
		os.Exit(2)
	}
	if mode == "absent" {
		os.Exit(3)
	}
	if mode == "disparition" {
		f, err := os.OpenFile(os.Getenv("ESSAI_TEMOIN"), os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			os.Exit(3)
		}
		f.Close()
	}
	if size[0] != 0 {
		switch mode {
		case "tué":
			self, _ := os.FindProcess(os.Getpid())
			_ = self.Kill()
			os.Exit(2)
		case "arrêt":
			if os.WriteFile(os.Getenv("ESSAI_TEMOIN"), nil, 0600) != nil {
				os.Exit(2)
			}
			time.Sleep(time.Minute)
		case "bloqué":
			time.Sleep(time.Minute)
		case "illisible":
			io.CopyN(io.Discard, os.Stdin, int64(size[0])*int64(size[1]))
			fmt.Print("{")
			os.Exit(0)
		case "langue perdue":
			os.Exit(3)
		}
	}
	fmt.Print(`{"Words":[],"Angle":0}`)
	os.Exit(0)
}

func page(t *testing.T, dir string, width int) string {
	t.Helper()
	g := image.NewGray(image.Rect(0, 0, width, 320))
	draw.Draw(g, g.Rect, image.White, image.Point{}, draw.Src)
	if width == 12000 {
		mask := image.NewGray(image.Rect(0, 0, 100, 20))
		d := font.Drawer{Dst: mask, Src: image.White, Face: basicfont.Face7x13, Dot: fixed.P(2, 15)}
		d.DrawString("PLAN 4512")
		for y := range 100 {
			for x := range 500 {
				g.Pix[width*(y+100)+5500+x] = 255 - mask.Pix[(y/5)*100+x/5]
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, g); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, fmt.Sprintf("page-%d.png", width))
	if err := os.WriteFile(f, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return f
}
func convert(t *testing.T, width int) run.Reading {
	t.Helper()
	dir := t.TempDir()
	report := filepath.Join(t.TempDir(), "suivi.csv")
	file := page(t, dir, width)
	done, bad := t.TempDir(), t.TempDir()
	r, err := run.Execute(context.Background(), run.Options{In: []string{file}, Out: filepath.Join(dir, "pdf"), OCR: true, Quality: imgload.Original, Report: report, Done: done, Errors: bad})
	if _, e := os.Stat(filepath.Join(done, filepath.Base(file))); e != nil {
		t.Fatal(e)
	}
	if entries, e := os.ReadDir(bad); e != nil || len(entries) != 0 {
		t.Fatal(e, entries)
	}
	if err != nil || len(r.Made) != 1 || len(r.Skipped) > 0 || r.Made[0].OCR == nil {
		t.Fatalf("%+v %v", r, err)
	}
	data, err := os.ReadFile(r.Made[0].PDF)
	if err != nil {
		t.Fatal(err)
	}
	if err := api.Validate(context.Background(), bytes.NewReader(data), nil, nil); err != nil {
		t.Fatal(err)
	}
	s := r.Made[0].OCR
	if (s.Read > 0) != strings.Contains(s.Notice, "cherchable") {
		t.Fatal(s)
	}
	if width == 12000 {
		doc, err := api.ReadContext(context.Background(), bytes.NewReader(data), nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = doc.EnsurePageCount(); err != nil {
			t.Fatal(err)
		}
		d, _, _, err := doc.PageDict(context.Background(), 1, false)
		if err != nil {
			t.Fatal(err)
		}
		content, err := doc.PageContent(d, 1)
		if err != nil || !bytes.Contains(content, []byte("504C414E")) || !bytes.Contains(content, []byte("34353132")) {
			t.Fatalf("PLAN 4512 absent : %s, %v", content, err)
		}
	}
	csv, err := os.ReadFile(report)
	if err != nil || !strings.Contains(string(csv), s.String()) || !strings.Contains(run.Bilan(r, dir), s.String()) {
		t.Fatal("bilan incomplet", err)
	}
	t.Log(s.String())
	return *s
}

func TestDiagnosticPannes(t *testing.T) {
	for mode, want := range map[string]string{"refus": "refusée (0x80070005)", "moteur absent": "absent ou non enregistré (0x80040154)", "absent": "langue française", "sans plafond": "plafond", "mauvaise lecture": "ne correspond pas"} {
		t.Setenv("ESSAI_AUXILIAIRE", mode)
		_, err := ocr.Diagnose(t.Context())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s, erreur %v", mode, err)
		}
	}
}

func TestPannesOCR(t *testing.T) {
	for mode, want := range map[string]string{"tué": "interrompu", "bloqué": "délai", "illisible": "illisible", "langue perdue": ocr.Unavailable.Error()} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("ESSAI_AUXILIAIRE", mode)
			s := convert(t, 512)
			if s.Failed != 1 || s.Read+s.Empty != 0 || !strings.Contains(s.Reason, want) {
				t.Fatal(s)
			}
		})
	}
}

func TestFrancaisAbsent(t *testing.T) {
	for _, mode := range []string{"absent", "moteur absent", "panne initiale"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("ESSAI_AUXILIAIRE", mode)
			for _, asJSON := range []bool{false, true} {
				dir := t.TempDir()
				input := page(t, dir, 512)
				done := t.TempDir()
				out := t.TempDir()
				args := []string{"--ocr", "--in", input, "--out", out, "--done", done, "--errors", t.TempDir()}
				if asJSON {
					args = append(args, "--json")
				}
				var buf bytes.Buffer
				code := cli.Main(args, dir, "", &buf, &buf, nil)
				if code != 1 || strings.Contains(buf.String(), "cherchable") {
					t.Fatalf("code %d %s", code, buf.String())
				}
				if asJSON {
					var r run.Result
					if json.Unmarshal(buf.Bytes(), &r) != nil || len(r.Warnings) == 0 || len(r.Made) != 1 || r.Made[0].OCR == nil || r.Made[0].OCR.Skipped != 1 {
						t.Fatal(buf.String())
					}
				} else if !strings.Contains(buf.String(), "sans OCR") {
					t.Fatal(buf.String())
				}
				if err := api.ValidateFile(t.Context(), filepath.Join(out, "page-512.pdf"), nil, nil); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(done, filepath.Base(input))); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestCauseRepliOCR(t *testing.T) {
	for _, tc := range []struct {
		word ocr.Word
		want string
	}{
		{ocr.Word{Text: strings.Repeat("PLAN 4512", 456), W: 50, H: 10}, "mot de plus de 4 096 octets"},
		{ocr.Word{Text: "PLAN 4512", W: 1e-10, H: 10}, "matrice de texte dégénérée"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			ocr.SetRunner(t, func(cmd *exec.Cmd) error {
				var size [2]uint32
				if err := binary.Read(cmd.Stdin, binary.LittleEndian, &size); err != nil {
					return err
				}
				words := []ocr.Word{}
				if size[0] != 0 {
					words = append(words, tc.word)
				}
				return json.NewEncoder(cmd.Stdout).Encode(ocr.Result{Words: words})
			})
			root, in := t.TempDir(), t.TempDir()
			o := run.Options{OCR: true, In: []string{in}, Out: filepath.Join(root, "pdf"), Done: filepath.Join(root, "traités"), Errors: filepath.Join(root, "erreurs"), Report: filepath.Join(root, "suivi.csv")}
			page(t, in, 512)
			r, err := run.Execute(t.Context(), o)
			if err != nil || len(r.Made) != 1 || r.Made[0].OCR == nil || r.Made[0].OCR.InsertFailed != 1 {
				t.Fatal(err, r)
			}
			csv, err := os.ReadFile(o.Report)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(r.Made[0].OCR)
			if err != nil {
				t.Fatal(err)
			}
			page(t, in, 513)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			o.Progress = func(n, total int) {
				if n == total {
					cancel()
				}
			}
			var log bytes.Buffer
			if err := watch.Run(ctx, watch.Config{Options: o, Every: 50 * time.Millisecond, Stdout: &log}); err != nil {
				t.Fatal(err)
			}
			for name, out := range map[string]string{"CSV": string(csv), "JSON": string(raw), "bilan": run.Bilan(r, root), "journal": log.String()} {
				if !strings.Contains(out, tc.want) {
					t.Errorf("%s sans cause précise", name)
				}
			}
		})
	}
}

func TestSurveillanceOCR(t *testing.T) {
	root, in := t.TempDir(), t.TempDir()
	t.Setenv("ESSAI_AUXILIAIRE", "disparition")
	t.Setenv("ESSAI_TEMOIN", filepath.Join(root, "démarré"))
	name := filepath.Base(page(t, in, 512))
	o := run.Options{OCR: true, In: []string{in}, Out: filepath.Join(root, "pdf"), Done: filepath.Join(root, "traités"), Errors: filepath.Join(root, "erreurs")}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	o.Progress = func(n, total int) {
		if n == total {
			cancel()
		}
	}
	var log bytes.Buffer
	err := watch.Run(ctx, watch.Config{Options: o, Every: 50 * time.Millisecond, Stdout: &log})
	if err != nil || !strings.Contains(log.String(), "indisponible") {
		t.Fatal(err, log.String())
	}
	if _, err := os.Stat(filepath.Join(o.Done, name)); err != nil {
		t.Fatal(err, log.String())
	}
}
func TestArretSurveillanceOCR(t *testing.T) {
	root, in := t.TempDir(), t.TempDir()
	t.Setenv("ESSAI_AUXILIAIRE", "arrêt")
	marker := filepath.Join(root, "en lecture")
	t.Setenv("ESSAI_TEMOIN", marker)
	name := filepath.Base(page(t, in, 512))
	o := run.Options{In: []string{in}, Out: filepath.Join(root, "pdf"), Done: filepath.Join(root, "traités"), Errors: filepath.Join(root, "erreurs"), OCR: true}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var log bytes.Buffer
	finished := make(chan error, 1)
	go func() {
		finished <- watch.Run(ctx, watch.Config{Options: o, Every: 50 * time.Millisecond, Stdout: &log})
	}()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("auxiliaire non démarré")
		case err := <-finished:
			t.Fatal("arrêt prématuré", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-time.After(3 * time.Second):
		t.Fatal("arrêt bloqué dans l'auxiliaire")
	case err := <-finished:
		if err != nil || !strings.Contains(log.String(), "non traitées : 1") || strings.Contains(log.String(), "cherchable") {
			t.Fatal(err, log.String())
		}
	}
	if _, err := os.Stat(filepath.Join(o.Done, name)); err != nil {
		t.Fatal(err)
	}
}
func TestTroisChutes(t *testing.T) {
	t.Setenv("ESSAI_AUXILIAIRE", "tué")
	dir := t.TempDir()
	var input []string
	for i := range 4 {
		input = append(input, page(t, dir, 512+i))
	}
	r, err := run.Execute(context.Background(), run.Options{In: input, Out: filepath.Join(dir, "pdf"), OCR: true})
	if err != nil || len(r.Made) != 4 || len(r.Warnings) != 1 || r.Made[3].OCR.Reason != "lecture désactivée" {
		t.Fatal(r, err)
	}
}
func TestPagesWindows(t *testing.T) {
	t.Setenv("ESSAI_AUXILIAIRE", "")
	if err := ocr.Check(context.Background()); err != nil {
		if !errors.Is(err, ocr.Unavailable) || os.Getenv("ALCHIDOCS_ESSAI_OCR") == "1" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	t.Run("blanche", func(t *testing.T) {
		if s := convert(t, 500); s.Empty != 1 || s.Failed+s.Read != 0 {
			t.Fatal(s)
		}
	})
	t.Run("large", func(t *testing.T) {
		if s := convert(t, 12000); s.Read != 1 || s.Empty+s.Failed != 0 {
			t.Fatal(s)
		}
	})
}

func TestDiagnosticEspaces(t *testing.T) {
	t.Setenv("ESSAI_AUXILIAIRE", "sans espace")
	old := cli.MemoryCapped
	defer func() { cli.MemoryCapped = old }()
	cli.MemoryCapped = true
	for _, args := range [][]string{{"--diagnostic"}, {"--diagnostic", "--json"}} {
		var out bytes.Buffer
		if code := cli.Main(args, "", "", &out, &out, nil); code != 0 {
			t.Fatal(code, out.String())
		}
		if len(args) == 2 {
			var d struct{ Recognized string }
			if json.Unmarshal(out.Bytes(), &d) != nil || d.Recognized != "PLAN4512" {
				t.Error(out.String())
			}
		} else if !strings.Contains(out.String(), "« PLAN4512 »") {
			t.Error(out.String())
		}
	}
}

func TestAvantReponse(t *testing.T) {
	for mode, want := range map[string]string{"arrêt avant réponse": "interrompu avant", "tâche sans plafond": "plafond de mémoire"} {
		t.Setenv("ESSAI_AUXILIAIRE", mode)
		_, err := ocr.Diagnose(t.Context())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s : %v", mode, err)
		}
	}
}

// Le grand-parent garde le tube ouvert pour distinguer la mort du parent
// de la simple fermeture de l’entrée.
func TestMortParentReel(t *testing.T) {
	exe := compileAuxiliaire(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	parent := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	parent.Env = append(os.Environ(), "ESSAI_PARENT_OCR="+exe)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	parent.Stdin = r
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { parent.Process.Kill(); parent.Wait() }()
	var pid uint32
	if _, err = fmt.Fscanln(out, &pid); err != nil {
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	defer windows.TerminateProcess(h, 2)
	if state, _ := windows.WaitForSingleObject(h, 300); state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("arrêt prématuré")
	}
	if err = parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if state, err := windows.WaitForSingleObject(h, 2000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatal("auxiliaire encore vivant", state, err)
	}
}

func TestDiagnosticDemarrage(t *testing.T) {
	t.Setenv("ESSAI_AUXILIAIRE", "lent")
	old := cli.MemoryCapped
	defer func() { cli.MemoryCapped = old }()
	cli.MemoryCapped = true
	var out bytes.Buffer
	if code := cli.Main([]string{"--diagnostic"}, "", "", &out, &out, nil); code != 0 {
		t.Fatal(code, out.String())
	}
}

func TestRefusAvantImage(t *testing.T) {
	for _, mode := range []string{"plafond excessif", "plafond nul", "plafond manquant", "tâche sans plafond"} {
		t.Setenv("ESSAI_AUXILIAIRE", mode)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], ocr.Command)
		request := bytes.NewReader(make([]byte, 8+400*120))
		cmd.Stdin, cmd.Stdout = request, io.Discard
		err := ocr.RunProtected(cmd)
		cancel()
		if mode == "tâche sans plafond" && (cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 4) {
			t.Error("refus réel attendu avec le code 4", cmd.ProcessState)
		}
		if request.Len() != int(request.Size()) || !errors.Is(err, ocr.ErrNoCap) {
			t.Error(mode, "image transmise ou mauvaise erreur", request.Len(), err)
		}
	}
}

type ecranOCR struct {
	message string
	kind    cli.Kind
}

func (d *ecranOCR) ShowForm(f cli.Form, _ func(cli.Form) (string, bool)) (cli.Form, bool, error) {
	f.OCR = true
	return f, true, nil
}
func (*ecranOCR) Progress(int, int)             {}
func (*ecranOCR) CloseProgress()                {}
func (d *ecranOCR) Show(msg string, k cli.Kind) { d.message, d.kind = msg, k }

func TestAvertissementEcran(t *testing.T) {
	t.Setenv("ESSAI_AUXILIAIRE", "absent")
	dir := t.TempDir()
	page(t, dir, 512)
	d := &ecranOCR{}
	code := cli.Main(nil, dir, t.TempDir(), io.Discard, io.Discard, d)
	if code != 1 || d.kind != cli.Warning || !strings.Contains(d.message, "sans OCR") || strings.Contains(d.message, "cherchable") || !strings.Contains(d.message, "1 PDF créé") {
		t.Fatal(code, d.message)
	}
}
