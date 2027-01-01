package watch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"alchidocs/internal/run"
)

// clock est une horloge que les tests avancent.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// bench est une surveillance d'essai : horloge avancée à la main, moteur simulé.
type bench struct {
	*testing.T
	w      *watcher
	clock  *clock
	in     string
	out    *bytes.Buffer // le journal
	calls  [][]string    // les fichiers vus par le moteur, à chaque appel
	engine func(files []string, o run.Options) (run.Result, error)
}

func config(t *testing.T, out io.Writer) (in string, c Config) {
	t.Helper()
	root := t.TempDir()
	in = filepath.Join(root, "entree")
	if err := os.Mkdir(in, 0o755); err != nil {
		t.Fatal(err)
	}
	return in, Config{
		Options: run.Options{
			In: []string{in}, Out: filepath.Join(root, "PDF"),
			Done: filepath.Join(root, "Traités"), Errors: filepath.Join(root, "Erreurs"), Group: true,
		},
		Every: 30 * time.Second, Settle: 2 * time.Minute, Version: "1.2.3", Stdout: out,
	}
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 22, 14, 0, 0, 0, time.Local)} }

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{T: t, clock: newClock(), out: &bytes.Buffer{}}
	in, c := config(t, b.out)
	b.in = in
	w, err := start(c, b.clock.now)
	if err != nil {
		t.Fatal(err)
	}
	b.w = w
	w.execute = func(_ context.Context, o run.Options) (run.Result, error) {
		var files []string
		held := 0
		list := o
		list.Ready = func(doc, incoming []run.Entry) bool {
			if !o.Ready(doc, incoming) {
				held++
				return false
			}
			for _, e := range doc {
				files = append(files, filepath.Base(e.Path))
			}
			return true
		}
		if _, _, err := run.Preview(list); err != nil {
			t.Error(err)
		}
		b.calls = append(b.calls, files)
		res, err := b.engine(files, o)
		res.Held = held
		return res, err
	}
	b.engine = b.convertAll
	b.out.Reset()
	return b
}

func (b *bench) path(name string) string { return filepath.Join(b.in, name) }

func (b *bench) put(name, content string) {
	b.Helper()
	if err := os.WriteFile(b.path(name), []byte(content), 0o644); err != nil {
		b.Fatal(err)
	}
}

// convertAll fait un PDF par fichier et retire l'original.
func (b *bench) convertAll(files []string, _ run.Options) (run.Result, error) {
	var res run.Result
	for _, n := range files {
		os.Remove(b.path(n))
		res.Made = append(res.Made, run.Made{PDF: n + ".pdf", Pages: 1, Sources: []string{b.path(n)}})
	}
	return res, nil
}

// leave laisse tout en place, pour cette raison.
func (b *bench) leave(reason string, warnings ...string) func([]string, run.Options) (run.Result, error) {
	return func(files []string, _ run.Options) (run.Result, error) {
		res := run.Result{Warnings: warnings}
		for _, n := range files {
			res.Skipped = append(res.Skipped, run.Skipped{File: b.path(n), Reason: reason})
		}
		return res, nil
	}
}

// looks fait n regards, chacun un tour d'horloge après le précédent.
func (b *bench) looks(n int) {
	for range n {
		b.clock.add(b.w.Every)
		b.w.look(context.Background())
	}
}

func (b *bench) wantCalls(want ...string) {
	b.Helper()
	var got []string
	for _, c := range b.calls {
		got = append(got, strings.Join(c, "+"))
	}
	if !slices.Equal(got, want) {
		b.Errorf("appels du moteur : %q, attendu %q", got, want)
	}
}

// wantJournal compare le journal écrit depuis le dernier appel, sans les dates.
func (b *bench) wantJournal(want ...string) {
	b.Helper()
	var got []string
	for line := range strings.Lines(b.out.String()) {
		got = append(got, strings.TrimSuffix(line[len(dateFormat)+2:], "\n"))
	}
	b.out.Reset()
	if !slices.Equal(got, want) {
		b.Errorf("journal :\n%s\nattendu :\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRienAFaire(t *testing.T) {
	b := newBench(t)
	b.put("desktop.ini", "x") // ignoré par le moteur
	b.looks(20)
	b.wantCalls()
	b.wantJournal()
}

// Le premier regard voit le fichier ; 120 s de calme plus tard, un seul appel.
func TestCalmeAvantConversion(t *testing.T) {
	b := newBench(t)
	b.put("NOTE 1.jpg", "a")
	b.looks(4)
	b.wantCalls()
	b.looks(1)
	b.wantCalls("NOTE 1.jpg")
	b.looks(10)
	b.wantCalls("NOTE 1.jpg")
	b.wantJournal("Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.")
}

// Un regard prend quelques millisecondes : le délai ne doit pas en être allongé d'un
// regard entier.
func TestCalmeALaSeconde(t *testing.T) {
	b := newBench(t)
	b.w.now = func() time.Time { b.clock.add(time.Millisecond); return b.clock.now() }
	b.w.Settle = 60 * time.Second
	b.put("a.jpg", "a")
	for range 3 {
		b.wantCalls()
		b.w.look(context.Background())
		b.clock.add(b.w.Every - 5*time.Millisecond)
	}
	b.wantCalls("a.jpg")
}

// Une page qui arrive, grandit ou s'en va pendant l'attente la fait recommencer.
func TestAttenteRecommencee(t *testing.T) {
	b := newBench(t)
	b.put("NOTE 1.jpg", "a")
	b.looks(4)
	b.put("NOTE 1 (2).jpg", "b")
	b.looks(4)
	b.put("NOTE 1 (2).jpg", "bbb") // elle finit d'arriver
	b.looks(4)
	date := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(b.path("NOTE 1 (2).jpg"), date, date); err != nil {
		t.Fatal(err)
	}
	b.looks(4)
	b.wantCalls()
	b.looks(1)
	b.wantCalls("NOTE 1.jpg+NOTE 1 (2).jpg")
}

// Avec un délai nul, il faut encore deux regards identiques.
func TestDelaiNul(t *testing.T) {
	b := newBench(t)
	b.w.Settle = 0
	b.put("a.jpg", "a")
	b.looks(1)
	b.wantCalls()
	b.looks(1)
	b.wantCalls("a.jpg")
}

// real remplace le moteur simulé par le vrai.
func (b *bench) real() {
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		b.calls = append(b.calls, nil)
		return run.Execute(ctx, o)
	}
}

func (b *bench) photo(name string) {
	b.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "petit.jpg"))
	if err != nil {
		b.Fatal(err)
	}
	b.put(name, string(data))
}

func (b *bench) wantFolder(dir string, want ...string) {
	b.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		b.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if e.Name() != markerName {
			got = append(got, e.Name())
		}
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		b.Errorf("%s contient %q, attendu %q", filepath.Base(dir), got, want)
	}
}

// Seule l'horloge de la surveillance avance ici. L'expiration pendant la
// fabrication est vérifiée dans le paquet run.
func TestPDFPublieApresCinqMinutesSansNouvelleConversion(t *testing.T) {
	b := newBench(t)
	b.w.Settle = 0
	b.w.Options.LimitInputs = true
	b.photo("plan.jpg")
	calls := 0
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		calls++
		res, err := run.Execute(ctx, o)
		b.clock.add(5 * time.Minute)
		return res, err
	}

	b.looks(2)
	b.wantFolder(b.w.Options.Done, "plan.jpg")
	b.wantFolder(b.w.Options.Errors)
	b.wantFolder(b.in)
	b.wantJournal("Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.")
	b.looks(1)
	if calls != 1 {
		t.Errorf("Le moteur a été appelé %d fois au lieu d'une.", calls)
	}
	b.wantFolder(b.w.Options.Out, "plan.pdf")
	b.wantJournal()
}

// Des fichiers sans rapport arrivent sans arrêt : un document qui ne bouge plus est
// converti à son heure, entier, et les autres attendent la leur.
func TestDossierJamaisCalme(t *testing.T) {
	b := newBench(t)
	b.real()
	for i := range 60 {
		switch i {
		case 40:
			b.photo("NOTE 9.jpg")
		case 41:
			b.photo("NOTE 9 (2).jpg")
		}
		b.photo(fmt.Sprintf("flux %c%02d.jpg", 'a'+i%7, i))
		b.looks(1)
		if exists(filepath.Join(b.w.Options.Out, "NOTE 9.pdf")) != (i >= 45) {
			t.Fatalf("regard %d : NOTE 9.pdf au mauvais moment", i)
		}
	}
	b.wantFolder(b.in, "flux a56.jpg", "flux b57.jpg", "flux c58.jpg", "flux d59.jpg")
	if exists(filepath.Join(b.w.Options.Out, "NOTE 9 (2).pdf")) {
		t.Error("document coupé en deux")
	}
	if text := b.out.String(); !strings.Contains(text, "Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement, 4 documents en attente.\n") {
		t.Errorf("journal :\n%s", text)
	}
}

// Une page retirée fait attendre à nouveau celles qui restent : elle est peut-être en
// train d'être remplacée.
func TestPageRetiree(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("NOTE 9.jpg")
	b.looks(3)
	b.photo("NOTE 9 (2).jpg")
	b.looks(1)
	os.Remove(b.path("NOTE 9 (2).jpg"))
	b.looks(1) // NOTE 9.jpg n'a pas changé depuis 120 s
	b.photo("NOTE 9 (2).jpg")
	b.looks(4)
	b.wantFolder(b.w.Options.Out)
	b.looks(1)
	b.wantFolder(b.w.Options.Out, "NOTE 9.pdf")
	b.wantFolder(b.in)
}

// Le retrait fait attendre une seule fois, et la page peut aussi ne jamais revenir.
func TestPageRetireePourDeBon(t *testing.T) {
	b := newBench(t)
	b.put("NOTE 9.jpg", "a")
	b.put("NOTE 9_2.jpg", "b")
	b.looks(3)
	os.Remove(b.path("NOTE 9.jpg")) // NOTE 9_2 change de document : seul, il garde son nom
	b.looks(4)
	b.wantCalls()
	b.looks(1)
	b.wantCalls("NOTE 9_2.jpg")
}

// Une page ajoutée fait attendre tout le document ; une page disparue pendant une
// conversion, ou juste avant, aussi.
func TestPageAjouteeOuDisparueEnRoute(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.looks(4)
	b.put("a (2).jpg", "b")
	b.looks(4)
	b.wantCalls()

	for name, before := range map[string]bool{"avant la liste du moteur": true, "pendant la conversion": false} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.photo("BL 1.jpg")
			b.photo("NOTE 9.jpg")
			b.photo("NOTE 9 (2).jpg")
			vanish := func() { os.Remove(b.path("NOTE 9 (2).jpg")) }
			b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
				b.w.execute = run.Execute
				if before {
					vanish()
				} else {
					ready := o.Ready
					o.Ready = func(doc, incoming []run.Entry) bool {
						if len(doc) == 2 {
							defer vanish()
						}
						return ready(doc, incoming)
					}
				}
				return run.Execute(ctx, o)
			}
			b.looks(5)
			b.wantFolder(b.w.Options.Out, "BL 1.pdf")
			b.looks(1)
			b.photo("NOTE 9 (2).jpg")
			b.looks(5)
			b.wantFolder(b.w.Options.Out, "BL 1.pdf", "NOTE 9.pdf")
		})
	}
}

// Une page vue il y a peu n'est pas dite stable parce qu'un autre document a pris du
// temps : pendant la conversion, personne n'a regardé si la page suivante arrivait.
func TestLongueConversionNeVautPasAttente(t *testing.T) {
	b := newBench(t)
	b.photo("BL 1.jpg")
	b.looks(4)
	b.photo("NOTE 9.jpg") // vu au regard qui convertit BL 1
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		b.w.execute = run.Execute
		ready := o.Ready
		o.Ready = func(doc, incoming []run.Entry) bool {
			ok := ready(doc, incoming)
			b.clock.add(10 * time.Minute)
			return ok
		}
		return run.Execute(ctx, o)
	}
	b.looks(1)
	b.wantFolder(b.w.Options.Out, "BL 1.pdf")
	b.wantFolder(b.in, "NOTE 9.jpg")
	b.photo("NOTE 9 (2).jpg") // arrivée pendant ces dix minutes
	b.looks(5)
	b.wantFolder(b.w.Options.Out, "BL 1.pdf", "NOTE 9.pdf")
}

// Une page envoyée lentement sous un nom provisoire, puis renommée : un seul PDF. Le
// journal dit que le document attend, si l'envoi dure.
func TestNomProvisoire(t *testing.T) {
	for _, c := range []struct {
		first, temporary, final string
		looks                   int
	}{
		{"NOTE 9.jpg", "NOTE 9 (2).jpg.part", "NOTE 9 (2).jpg", 6},
		{"NOTE 9.jpg", "note 9_2.jpg.TMP", "note 9_2.jpg", 6},
		{"NOTE 9.jpg", "NOTE 9 (2).crdownload", "NOTE 9 (2).jpg", 40},
		{"NOTE 9_2.jpg", "NOTE 9.jpg.filepart", "NOTE 9.jpg", 6}, // la première page arrive après
	} {
		t.Run(c.temporary, func(t *testing.T) {
			b := newBench(t)
			b.real()
			b.photo(c.first)
			for i := range c.looks {
				b.put(c.temporary, strings.Repeat("x", i+1))
				b.looks(1)
			}
			b.wantFolder(b.in, c.first, c.temporary)
			if text := b.out.String(); strings.Contains(text, c.first+" change encore depuis 15 minutes") != (c.looks > 31) {
				t.Errorf("journal :\n%s", text)
			}
			os.Remove(b.path(c.temporary))
			b.photo(c.final)
			b.looks(5)
			b.wantFolder(b.in)
			b.wantFolder(b.w.Options.Out, "NOTE 9.pdf")
			b.wantFolder(b.w.Options.Errors)
		})
	}
}

// Le fichier provisoire disparaît un instant avant que la page n'arrive : l'attente
// recommence.
func TestNomProvisoireDisparu(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("NOTE 9.jpg")
	for i := range 6 {
		b.put("NOTE 9 (2).jpg.part", strings.Repeat("x", i+1))
		b.looks(1)
	}
	os.Remove(b.path("NOTE 9 (2).jpg.part"))
	b.looks(4)
	b.wantFolder(b.w.Options.Out)
	b.photo("NOTE 9 (2).jpg")
	b.looks(5)
	b.wantFolder(b.w.Options.Out, "NOTE 9.pdf")
}

// Il disparaît entre le regard et la liste du moteur, appelé pour un autre document :
// ce que le regard a vu compte toujours.
func TestNomProvisoireDisparuEnRoute(t *testing.T) {
	b := newBench(t)
	b.photo("BL 1.jpg")
	b.photo("NOTE 9.jpg")
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		b.w.execute = run.Execute
		os.Remove(b.path("NOTE 9 (2).jpg.part"))
		return run.Execute(ctx, o)
	}
	for i := range 5 {
		b.put("NOTE 9 (2).jpg.part", strings.Repeat("x", i+1))
		b.looks(1)
	}
	b.wantFolder(b.w.Options.Out, "BL 1.pdf")
	b.photo("NOTE 9 (2).jpg")
	b.looks(5)
	b.wantFolder(b.w.Options.Out, "BL 1.pdf", "NOTE 9.pdf")
}

// Un envoi abandonné ne retient le document que le temps d'attente ordinaire, puis va
// dans « Erreurs » comme tout format non pris en charge.
func TestNomProvisoireAbandonne(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("NOTE 9.jpg")
	b.looks(3)
	b.put("NOTE 9 (2).jpg.part", "x")
	b.looks(4)
	b.wantFolder(b.w.Options.Out)
	b.looks(1)
	b.wantFolder(b.w.Options.Out, "NOTE 9.pdf")
	b.wantFolder(b.w.Options.Errors, "NOTE 9 (2).jpg.part")
}

// Un fichier provisoire sans rapport ne retient rien.
func TestNomProvisoireSansRapport(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("NOTE 9.jpg")
	for i := range 5 {
		for _, n := range []string{"NOTE 10.jpg.part", "x.tmp", "NOTE 9 (2).jpg.partiel", ".NOTE 9 (2).jpg.part"} {
			b.put(n, strings.Repeat("x", i+1))
		}
		b.looks(1)
	}
	b.wantFolder(b.w.Options.Out, "NOTE 9.pdf")
	b.wantFolder(b.w.Options.Errors)
}

// Un document laissé en place par le moteur garde ses pages : il est réessayé à chaque
// regard, sans nouvelle attente, même si d'autres documents vont et viennent.
func TestReessaiSansAttente(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.put("a (2).jpg", "b")
	b.engine = b.leave("indisponible")
	b.looks(5)
	b.put("b.jpg", "x")
	b.looks(2)
	os.Remove(b.path("b.jpg"))
	b.looks(2)
	doc := "a.jpg+a (2).jpg"
	b.wantCalls(doc, doc, doc, doc, doc)
}

// Une page stable, l'autre qui vient d'arriver : tout le document attend.
func TestDocumentEntier(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("NOTE 9.jpg")
	b.photo("autre.jpg")
	b.looks(4)
	b.photo("NOTE 9 (2).jpg")
	b.looks(1)
	b.wantFolder(b.w.Options.Out, "autre.pdf")
	b.looks(3)
	b.wantFolder(b.in, "NOTE 9.jpg", "NOTE 9 (2).jpg")
	b.looks(1)
	b.wantFolder(b.w.Options.Out, "autre.pdf", "NOTE 9.pdf")
	b.wantFolder(b.in)
}

// Une page arrive entre le regard et la liste du moteur, ou pendant une longue
// conversion : elle n'a pas été vue, son document attend. Un fichier qui change au
// même moment aussi.
func TestArriveeEntreRegardEtMoteur(t *testing.T) {
	for name, change := range map[string]func(b *bench){
		"nouvelle page": func(b *bench) { b.photo("NOTE 9 (2).jpg") },
		"page changée":  func(b *bench) { b.put("NOTE 9.jpg", "début") },
		"nouveau document": func(b *bench) {
			b.put("NOTE 9.jpg", "début")
			b.put("notes.docx", "début")
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.photo("BL 1.jpg")
			if name != "nouveau document" {
				b.photo("NOTE 9.jpg")
			}
			b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
				change(b)
				b.w.execute = run.Execute
				b.clock.add(time.Hour) // la conversion dure : ce n'est pas du calme observé
				return run.Execute(ctx, o)
			}
			b.looks(5)
			b.wantFolder(b.w.Options.Out, "BL 1.pdf")
			b.wantFolder(b.w.Options.Errors)
			b.photo("NOTE 9.jpg")
			b.photo("NOTE 9 (2).jpg")
			b.looks(5)
			b.wantFolder(b.w.Options.Out, "BL 1.pdf", "NOTE 9.pdf")
		})
	}
}

// Un fichier à moitié écrit ne va jamais dans « Erreurs » tant qu'il change, qu'il
// soit d'un format pris en charge ou non.
func TestFichierAMoitieEcrit(t *testing.T) {
	b := newBench(t)
	b.real()
	for i := range 50 {
		b.put("NOTE 9.jpg", strings.Repeat("x", i+1))
		b.put("notes.docx", strings.Repeat("x", i+1))
		b.photo(fmt.Sprintf("flux%02d.jpg", i))
		b.looks(1)
	}
	b.wantFolder(b.w.Options.Errors)
	b.photo("NOTE 9.jpg")
	b.looks(5)
	b.wantFolder(b.w.Options.Errors, "notes.docx")
	if !exists(filepath.Join(b.w.Options.Out, "NOTE 9.pdf")) {
		t.Error("NOTE 9.pdf absent")
	}
}

// Une copie garde souvent une date ancienne : c'est le moment où la surveillance l'a
// vue qui compte.
func TestDateAncienne(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	date := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(b.path("a.jpg"), date, date); err != nil {
		t.Fatal(err)
	}
	b.looks(4)
	b.wantCalls()
	b.looks(1)
	b.wantCalls("a.jpg")
}

// Le même fichier, à la date près, redéposé juste après sa conversion : il attend
// comme un nouveau, au cas où d'autres pages le suivent.
func TestMemeFichierRedepose(t *testing.T) {
	b := newBench(t)
	date := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	drop := func(name string) {
		b.photo(name)
		os.Chtimes(b.path(name), date, date)
	}
	drop("NOTE 9.jpg")
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		b.calls = append(b.calls, nil)
		res, err := run.Execute(ctx, o)
		if len(b.calls) == 1 {
			drop("NOTE 9.jpg")
		}
		return res, err
	}
	b.looks(6)
	b.photo("NOTE 9 (2).jpg")
	b.looks(5)
	b.wantFolder(b.w.Options.Out, "NOTE 9.pdf", "NOTE 9 (2).pdf") // le second : les deux pages
	if len(b.calls) != 2 {
		t.Errorf("%d appels", len(b.calls))
	}
}

// Un document qui n'en finit pas de changer est signalé après 15 minutes, puis une
// fois par heure, même si rien d'autre n'est converti.
func TestDocumentQuiChangeSansFin(t *testing.T) {
	b := newBench(t)
	grow := func(looks int) {
		for range looks {
			info, _ := os.Stat(b.path("NOTE 9.jpg"))
			size := 1
			if info != nil {
				size = int(info.Size()) + 1
			}
			b.put("NOTE 9.jpg", strings.Repeat("x", size))
			b.looks(1)
		}
	}
	b.put("NOTE 9 (2).jpg", "x")
	grow(31) // 15 minutes tout juste
	b.wantJournal()
	grow(1)
	b.wantJournal("NOTE 9.jpg change encore depuis 15 minutes : il sera converti quand il ne bougera plus.")
	grow(119)
	b.wantJournal()
	grow(1)
	b.wantJournal("NOTE 9.jpg change encore depuis 75 minutes : il sera converti quand il ne bougera plus.")
	b.wantCalls()
	b.looks(4)
	b.wantCalls("NOTE 9.jpg+NOTE 9 (2).jpg")
	b.wantJournal("Conversion : 2 PDF créés, 0 fichier laissé de côté, 0 avertissement.")
}

// Resté longtemps indisponible sans changer, un document n'est pas dit « change
// encore » dès qu'il change ; un long délai demandé non plus.
func TestAttenteOrdinaire(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.engine = b.leave("indisponible")
	b.looks(100)
	b.out.Reset()
	b.put("a.jpg", "aa")
	b.looks(3)
	b.wantJournal()

	b = newBench(t)
	b.w.Settle = 20 * time.Minute
	b.put("a.jpg", "a")
	b.looks(40)
	b.wantCalls()
	b.wantJournal()
	b.looks(1)
	b.wantCalls("a.jpg")
}

// Un document laissé en place est réessayé à chaque regard ; le journal n'en
// reparle que si la raison change ou s'il est enfin converti.
func TestLaisseEnPlace(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.engine = b.leave("fichier indisponible")
	b.looks(5)
	b.wantCalls("a.jpg")
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : a.jpg (fichier indisponible)")
	b.looks(3)
	b.wantCalls("a.jpg", "a.jpg", "a.jpg", "a.jpg")
	b.wantJournal()

	b.engine = b.leave("mémoire insuffisante")
	b.looks(2)
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : a.jpg (mémoire insuffisante)")

	b.engine = b.convertAll
	b.looks(1)
	b.wantJournal("Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.",
		"Converti après attente : a.jpg")
	b.looks(3)
	if len(b.w.left) != 0 {
		t.Errorf("mémoire non vidée : %v", b.w.left)
	}
}

// Un nouveau fichier à côté d'un ancien laissé en place.
func TestLaisseEnPlaceEtNouveau(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.engine = b.leave("fichier indisponible")
	b.looks(5)
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : a.jpg (fichier indisponible)")
	b.put("b.jpg", "b")
	b.engine = func(files []string, o run.Options) (run.Result, error) {
		res, _ := b.leave("fichier indisponible")(files[:1], o)
		made, _ := b.convertAll(files[1:], o)
		res.Made = made.Made
		return res, nil
	}
	b.looks(5)
	b.wantJournal("Conversion : 1 PDF créé, 1 fichier laissé de côté (dont 1 déjà signalé), 0 avertissement.")
}

// Rangé dans « Erreurs », un fichier est oublié : le même nom, plus tard, est à
// nouveau signalé. Pareil pour un fichier retiré du dossier par quelqu'un.
func TestMemeNomPlusTard(t *testing.T) {
	want := []string{"Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : notes.docx (format non pris en charge)"}
	b := newBench(t)
	b.engine = func(files []string, o run.Options) (run.Result, error) {
		defer os.Remove(b.path("notes.docx"))
		return b.leave("format non pris en charge")(files, o)
	}
	for range 2 {
		b.put("notes.docx", "x")
		b.looks(5)
		b.wantJournal(want...)
	}

	b.looks(1)
	b.engine = b.leave("format non pris en charge")
	for range 2 {
		b.put("notes.docx", "x")
		b.looks(5)
		b.wantJournal(want...)
		os.Remove(b.path("notes.docx"))
		b.looks(1)
	}
}

// Une ligne déjà écrite dans le fichier de suivi n'est pas répétée ; elle l'est
// tant que l'écriture n'a pas réussi.
func TestSuiviNonRepete(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	written := ""
	var noted []bool
	b.engine = func(files []string, o run.Options) (run.Result, error) {
		res, _ := b.leave("indisponible")(files, o)
		noted = append(noted, o.Noted(res.Skipped[0]))
		if noted[len(noted)-1] {
			return res, nil // rien de neuf : le moteur n'écrit pas
		}
		res.ReportWritten = written
		return res, nil
	}
	b.looks(6) // deux lancements, suivi impossible à écrire
	written = "suivi.csv"
	b.looks(3)
	if want := []bool{false, false, false, true, true}; !slices.Equal(noted, want) {
		t.Errorf("déjà notée : %v, attendu %v", noted, want)
	}
	if b.w.Options.Noted != nil || b.w.Options.Skip != nil {
		t.Error("réglages modifiés")
	}
}

// Converti mais impossible à ranger : plus jamais donné au moteur, signalé une
// fois. S'il change, c'est un nouveau fichier.
func TestConvertiNonRange(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	stuck := func(files []string, _ run.Options) (run.Result, error) {
		info, err := os.Stat(b.path("a.jpg"))
		return run.Result{
			Made:     []run.Made{{PDF: "a.pdf", Pages: 1, Sources: []string{b.path("a.jpg")}}},
			Warnings: []string{"PDF créé, mais a.jpg n'a pas pu être rangé."},
			Unmoved:  []run.Unmoved{{Path: b.path("a.jpg"), Info: info}},
		}, err
	}
	b.engine = stuck
	want := []string{"Conversion : 1 PDF créé, 0 fichier laissé de côté, 1 avertissement.",
		"Attention : PDF créé, mais a.jpg n'a pas pu être rangé.",
		"a.jpg est converti mais reste dans le dossier : il ne sera pas converti à nouveau tant qu'il ne change pas. Rangez-le vous-même."}
	b.looks(20)
	b.wantCalls("a.jpg")
	b.wantJournal(want...)

	b.put("b.jpg", "b")
	b.engine = b.convertAll
	b.looks(6)
	b.wantCalls("a.jpg", "b.jpg")
	b.wantJournal("Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.")

	b.put("a.jpg", "une autre photo")
	b.engine = stuck
	b.looks(10)
	b.wantCalls("a.jpg", "b.jpg", "a.jpg")
	b.wantJournal(want...)

	os.Remove(b.path("a.jpg"))
	b.looks(1)
	if len(b.w.done) != 0 {
		t.Errorf("mémoire non vidée : %v", b.w.done)
	}
}

// Refusé, et ses droits empêchent de le ranger : signalé une fois, plus jamais donné au
// moteur tant qu'il ne change pas.
func TestRefuseNonRange(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "abîmé")
	stuck := func(files []string, _ run.Options) (run.Result, error) {
		info, err := os.Stat(b.path("a.jpg"))
		return run.Result{
			Skipped:  []run.Skipped{{File: b.path("a.jpg"), Reason: "fichier illisible"}},
			Warnings: []string{"a.jpg n'a pas pu être rangé."},
			Stuck:    []run.Unmoved{{Path: b.path("a.jpg"), Info: info}},
		}, err
	}
	b.engine = stuck
	want := []string{"Conversion : 0 PDF créé, 1 fichier laissé de côté, 1 avertissement.",
		"Laissé de côté : a.jpg (fichier illisible)",
		"Attention : a.jpg n'a pas pu être rangé.",
		"a.jpg reste dans le dossier : il ne sera pas essayé à nouveau tant qu'il ne change pas. Rangez-le vous-même."}
	b.looks(20)
	b.wantCalls("a.jpg")
	b.wantJournal(want...)

	b.put("a.jpg", "abîmé autrement")
	b.looks(10)
	b.wantCalls("a.jpg", "a.jpg")
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté (dont 1 déjà signalé), 1 avertissement.", want[2], want[3])
	b.put("a.jpg", "bon")
	b.engine = b.convertAll
	b.looks(5)
	b.wantCalls("a.jpg", "a.jpg", "a.jpg")
	b.wantFolder(b.in)
}

// Un fichier refusé et resté là n'attend rien : le journal ne le compte pas avec les
// documents en attente.
func TestRefusePasEnAttente(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "abîmé")
	b.engine = func([]string, run.Options) (run.Result, error) {
		info, err := os.Stat(b.path("a.jpg"))
		return run.Result{
			Skipped: []run.Skipped{{File: b.path("a.jpg"), Reason: "fichier illisible"}},
			Stuck:   []run.Unmoved{{Path: b.path("a.jpg"), Info: info}},
		}, err
	}
	b.looks(5)
	b.out.Reset()
	b.engine = b.convertAll
	b.put("b.jpg", "b")
	b.looks(4)
	b.put("c.jpg", "c")
	b.looks(1)
	b.wantCalls("a.jpg", "b.jpg")
	b.wantJournal("Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement, 1 document en attente.")
}

// Le fichier a changé pendant la conversion des autres : ce qui est retenu est ce
// que le moteur a lu, pas ce qui est là après.
func TestConvertiPuisRemplace(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.engine = func([]string, run.Options) (run.Result, error) {
		info, err := os.Stat(b.path("a.jpg"))
		b.put("a.jpg", "un autre document")
		return run.Result{Made: []run.Made{{Sources: []string{b.path("a.jpg")}}}, Unmoved: []run.Unmoved{{Path: b.path("a.jpg"), Info: info}}}, err
	}
	b.looks(5)
	b.engine = b.convertAll
	b.looks(5)
	b.wantCalls("a.jpg", "a.jpg")
}

// Une version que le système refuse de donner n'est pas un changement.
func TestConvertiVersionInconnue(t *testing.T) {
	w := &watcher{done: map[string]stamp{"a": {known: true, size: 1}}}
	for s, want := range map[stamp]bool{{}: true, {known: true, size: 1}: true, {known: true, size: 2}: false} {
		if got := w.converted("a", s); got != want {
			t.Errorf("%+v : %v", s, got)
		}
	}
	if w.converted("b", stamp{}) {
		t.Error("b n'a jamais été converti")
	}
}

// lasting fait durer chaque document autant, pour le moteur simulé ; ceux de stay restent en
// place.
func (b *bench) lasting(each time.Duration, stay ...string) {
	b.w.execute = func(_ context.Context, o run.Options) (run.Result, error) {
		var files []string
		b.clock.add(5 * time.Minute) // lire un grand dossier peut durer : cela ne compte pas
		ready := o.Ready
		o.Ready = func(doc, incoming []run.Entry) bool {
			if !ready(doc, incoming) {
				return false
			}
			files = append(files, filepath.Base(doc[0].Path))
			b.clock.add(each)
			return true
		}
		if _, _, err := run.Preview(o); err != nil {
			b.Error(err)
		}
		b.calls = append(b.calls, files)
		var left []string
		done := slices.DeleteFunc(slices.Clone(files), func(name string) bool {
			if slices.Contains(stay, name) {
				left = append(left, name)
				return true
			}
			return false
		})
		res, _ := b.convertAll(done, o)
		kept, err := b.leave("indisponible")(left, o)
		res.Skipped = kept.Skipped
		return res, err
	}
}

// Un gros retard : après une minute, ce qui est fait est noté, et la suite part au regard
// suivant, qui n'attend pas l'heure habituelle. Un document au moins passe à chaque regard,
// même si chacun dure plus longtemps ; un fichier d'un format inconnu compte aussi.
func TestGrosRetard(t *testing.T) {
	for each, want := range map[time.Duration]string{25 * time.Second: "1.docx+3.docx+5.docx", 2 * time.Minute: "1.docx"} {
		b := newBench(t)
		for i := range 6 {
			b.put(fmt.Sprintf("%d.%s", i, []string{"jpg", "docx"}[i%2]), "x")
		}
		b.lasting(each)
		b.looks(4)
		b.round()
		if len(b.calls) == 0 || strings.Join(b.calls[0], "+") != want {
			t.Errorf("%v par document : %q, attendu d'abord %q", each, b.calls, want)
		}
		b.wantFolder(b.in)
		if lines, n := strings.Count(b.out.String(), "Conversion : "), 6/len(strings.Split(want, "+")); lines != n || len(b.calls) != n {
			t.Errorf("%v par document : %d appels, %d lignes au journal, attendu %d", each, len(b.calls), lines, n)
		}
	}
}

// round fait le tour suivant : un regard à son heure, et ceux qui le suivent aussitôt.
func (b *bench) round() {
	b.clock.add(b.w.Every)
	b.w.cycle(context.Background())
}

// Un document long qui reste en place n'est essayé qu'une fois par tour : il ne retient pas
// les suivants, et n'est pas refait à chaque minute d'un gros retard.
func TestGrosRetardDocumentBloque(t *testing.T) {
	b := newBench(t)
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		b.put(name, "x")
	}
	b.lasting(2*time.Minute, "a.jpg")
	b.looks(4)
	b.round()
	b.wantCalls("a.jpg", "b.jpg", "c.jpg")
	b.wantFolder(b.in, "a.jpg")
	b.round()
	b.wantCalls("a.jpg", "b.jpg", "c.jpg", "a.jpg")
}

// Un retard fait de documents déjà essayés (le disque était plein) est noté au fur et à
// mesure lui aussi.
func TestGrosRetardDejaEssaye(t *testing.T) {
	b := newBench(t)
	for i := range 20 {
		b.put(fmt.Sprintf("%02d.jpg", i), "x")
	}
	b.engine = b.leave("PDF non écrit")
	b.looks(6)
	b.calls = nil
	b.out.Reset()
	b.lasting(30 * time.Second)
	b.round()
	b.wantFolder(b.in)
	if lines := strings.Count(b.out.String(), "Conversion : "); lines != 10 || len(b.calls) != 10 {
		t.Errorf("%d regards, %d lignes au journal, attendu 10", len(b.calls), lines)
	}
}

// Des documents arrivent plus vite qu'ils ne sont convertis : un tour se limite à ceux qui
// étaient prêts à son début, et finit. Le dernier de l'alphabet passe, et celui qui a été
// laissé en place est essayé à nouveau au tour suivant.
func TestGrosRetardSansFin(t *testing.T) {
	b := newBench(t)
	b.w.Settle = 0
	for _, name := range []string{"a0.jpg", "a1.jpg", "m.jpg", "z.jpg"} {
		b.put(name, "x")
	}
	b.lasting(25*time.Second, "m.jpg")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	execute, added := b.w.execute, 0
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		ready := o.Ready
		o.Ready = func(doc, incoming []run.Entry) bool {
			ok := ready(doc, incoming)
			if ok {
				for range 2 {
					added++
					b.put(fmt.Sprintf("b%04d.jpg", added), "x")
				}
			}
			return ok
		}
		if len(b.calls) > 20 {
			cancel() // le tour ne finit pas
		}
		return execute(ctx, o)
	}
	b.looks(1)
	b.clock.add(b.w.Every)
	b.w.cycle(ctx)
	b.wantCalls("a0.jpg+a1.jpg+m.jpg", "z.jpg")
	b.calls = nil
	b.clock.add(b.w.Every)
	b.w.cycle(ctx)
	var second []string
	for _, c := range b.calls {
		second = append(second, c...)
	}
	if len(second) != 7 || second[6] != "m.jpg" { // les deux derniers arrivés n'ont pas encore été vus deux fois
		t.Errorf("deuxième tour : %q, attendu 6 arrivés, puis m.jpg", second)
	}
}

// Un avertissement qui se répète sans nouveau PDF n'est écrit qu'une fois.
func TestAvertissementRepete(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.engine = b.leave("PDF non écrit", "a.pdf n'a pas pu être écrit dans le dossier de sortie.")
	b.looks(8)
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 1 avertissement.",
		"Laissé de côté : a.jpg (PDF non écrit)",
		"Attention : a.pdf n'a pas pu être écrit dans le dossier de sortie.")
}

// Une erreur du moteur n'arrête rien : nouvel essai à chaque regard, et une ligne
// au plus par quart d'heure.
func TestErreurDuMoteur(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.engine = func([]string, run.Options) (run.Result, error) {
		return run.Result{}, errors.New("Impossible de créer le dossier : PDF")
	}
	const line = "Erreur : Impossible de créer le dossier : PDF. Nouvel essai au prochain regard."
	b.looks(5)
	b.wantJournal(line)
	b.looks(29) // 14 min 30 s
	b.wantJournal()
	b.looks(1)
	b.wantJournal(line)
	if len(b.calls) != 31 {
		t.Errorf("%d appels, attendu 31", len(b.calls))
	}
	b.engine = b.convertAll
	b.looks(1)
	b.wantJournal("Fin de l'erreur : Impossible de créer le dossier : PDF.",
		"Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.")
}

// Une erreur qui va et vient ne remplit pas le journal.
func TestErreurIntermittente(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	broken := false
	b.engine = func(files []string, o run.Options) (run.Result, error) {
		if broken = !broken; broken {
			return run.Result{}, errors.New("Réseau coupé.")
		}
		return b.leave("indisponible")(files, o)
	}
	b.looks(6)
	b.wantJournal("Erreur : Réseau coupé. Nouvel essai au prochain regard.",
		"Fin de l'erreur : Réseau coupé.",
		"Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : a.jpg (indisponible)")
	b.looks(28)
	b.wantJournal()
	b.looks(2) // un quart d'heure plus tard
	b.wantJournal("Erreur : Réseau coupé. Nouvel essai au prochain regard.", "Fin de l'erreur : Réseau coupé.")
}

// Un partage qui refuse les changements de date : la marque est réécrite. Si cela
// échoue aussi, le journal le dit.
func TestMarqueSansDate(t *testing.T) {
	b := newBench(t)
	oldDate, oldRewrite := setTime, rewrite
	t.Cleanup(func() { setTime, rewrite = oldDate, oldRewrite })
	path := b.path(markerName)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(path)

	setTime = func(string, time.Time) error { return fs.ErrPermission }
	if err := b.w.beat(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if after, _ := os.ReadFile(path); err != nil || time.Since(info.ModTime()) > time.Minute || !bytes.Equal(text, after) {
		t.Errorf("marque %q, %v, %v", after, info, err)
	}
	b.looks(1)
	b.wantJournal()

	rewrite = func(string, string) error { return fs.ErrPermission }
	for range 3 {
		if err := b.w.beat(); err != nil {
			t.Fatal(err)
		}
		b.looks(1)
	}
	b.wantJournal("Erreur : Le fichier .alchidocs-surveillance ne peut pas être rafraîchi : une autre surveillance pourrait démarrer sur ce dossier. Nouvel essai au prochain regard.")
	setTime, rewrite = oldDate, oldRewrite
	b.w.beat()
	b.looks(1)
	b.wantJournal("Fin de l'erreur : Le fichier .alchidocs-surveillance ne peut pas être rafraîchi : une autre surveillance pourrait démarrer sur ce dossier.")
}

// Une panique pendant un regard n'arrête pas la surveillance : elle est notée une
// fois, et le regard suivant réessaie.
func TestPanique(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.looks(3)
	tries := 0
	b.w.execute = func(context.Context, run.Options) (run.Result, error) {
		tries++
		panic("boum")
	}
	b.w.Every = 30 * time.Second
	ticks, _, cancel, stopped := b.running()
	for range 5 {
		b.clock.add(b.w.Every)
		ticks <- time.Time{}
	}
	cancel()
	if err := stopped(); err != nil {
		t.Error(err)
	}
	if tries < 2 {
		t.Errorf("%d essais", tries)
	}
	b.wantClean()
	b.wantJournal("Erreur : Erreur inattendue du programme (boum). Nouvel essai au prochain regard.",
		"Surveillance arrêtée (Ctrl+C ou demande du système).")
}

// Le partage disparaît puis revient : le calme est compté à nouveau.
func TestDossierInaccessible(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.looks(4)
	away := b.in + " absent"
	if err := os.Rename(b.in, away); err != nil {
		t.Fatal(err)
	}
	b.looks(2)
	b.wantJournal("Erreur : Fichier ou dossier introuvable : " + b.in + ". Nouvel essai au prochain regard.")
	if err := os.Rename(away, b.in); err != nil {
		t.Fatal(err)
	}
	b.looks(4)
	b.wantCalls()
	b.wantJournal("Fin de l'erreur : Fichier ou dossier introuvable : " + b.in + ".")
	b.looks(1)
	b.wantCalls("a.jpg")
}

// La marque n'est plus la nôtre, ou a disparu : aucune conversion.
func TestPasDeConversionSansMarque(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.looks(4)
	os.Remove(b.path(markerName))
	b.looks(1)
	b.wantCalls()
	b.wantJournal("Erreur : Le fichier .alchidocs-surveillance ne peut pas être relu. Nouvel essai au prochain regard.")
	b.put(markerName, "SRV2;12;2026-12-22 14:01:00\n")
	b.looks(1)
	b.wantCalls()
	os.Remove(b.path(markerName))
	if err := b.w.beat(); err != nil { // reposée
		t.Fatal(err)
	}
	b.looks(1)
	b.wantCalls("a.jpg")
}

// running lance la boucle complète ; stopped rend son résultat.
func (b *bench) running() (ticks, beats chan time.Time, cancel func(), stopped func() error) {
	ticks, beats = make(chan time.Time), make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	b.Cleanup(cancel)
	result := make(chan error, 1)
	go func() { result <- b.w.run(ctx, ticks, beats) }()
	return ticks, beats, cancel, func() error {
		b.Helper()
		select {
		case err := <-result:
			return err
		case <-time.After(10 * time.Second):
			b.Fatal("la surveillance ne s'arrête pas")
			return nil
		}
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func (b *bench) wantClean() {
	b.Helper()
	for _, n := range []string{markerName, stopName} {
		if exists(b.path(n)) {
			b.Errorf("%s est resté", n)
		}
	}
}

func TestArretParFichier(t *testing.T) {
	b := newBench(t)
	ticks, beats, _, stopped := b.running()
	ticks <- time.Time{}
	if err := stop(b.in, b.clock.now()); err != nil {
		t.Fatal(err)
	}
	beats <- time.Time{}
	if err := stopped(); err != nil {
		t.Error(err)
	}
	b.wantClean()
	b.wantJournal("Surveillance arrêtée (demande par le fichier .alchidocs-arret).")
}

func TestArretParSignal(t *testing.T) {
	b := newBench(t)
	_, _, cancel, stopped := b.running()
	cancel()
	if err := stopped(); err != nil {
		t.Error(err)
	}
	b.wantClean()
	b.wantJournal("Surveillance arrêtée (Ctrl+C ou demande du système).")
}

// Pendant une longue conversion, la marque est rafraîchie ; une demande d'arrêt
// annule le contexte du moteur, et ce qu'il a fait avant est noté.
func TestLongueConversion(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.looks(4)
	started := make(chan struct{})
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		close(started)
		<-ctx.Done()
		res, _ := b.convertAll([]string{"a.jpg"}, o)
		return res, errors.New("Conversion interrompue.")
	}
	b.clock.add(b.w.Every)
	_, beats, _, stopped := b.running()
	<-started
	for range 3 {
		b.clock.add(4 * time.Minute)
		beats <- time.Time{}
		beats <- time.Time{} // reçu : le précédent est terminé
		info, err := os.Stat(b.path(markerName))
		if err != nil || !info.ModTime().Equal(b.clock.now()) {
			t.Errorf("marque non rafraîchie : %v, %v", info, err)
		}
	}
	b.put(stopName, "")
	select {
	case beats <- time.Time{}:
	case <-time.After(time.Second): // le signe de vie précédent l'a déjà vu
	}
	if err := stopped(); err != nil {
		t.Error(err)
	}
	b.wantClean()
	b.wantJournal("Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.",
		"Surveillance arrêtée (demande par le fichier .alchidocs-arret).")
}

// Après une demande d'arrêt, la marque reste fraîche tant que le document en cours n'est
// pas fini : aucune autre surveillance ne prend la suite avant.
func TestMarqueJusquALaFin(t *testing.T) {
	for _, how := range []string{"fichier", "signal"} {
		t.Run(how, func(t *testing.T) {
			b := newBench(t)
			b.put("a.jpg", "a")
			b.looks(4)
			started, finish := make(chan struct{}), make(chan struct{})
			b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
				close(started)
				<-ctx.Done()
				<-finish
				return b.convertAll([]string{"a.jpg"}, o)
			}
			b.clock.add(b.w.Every)
			_, beats, cancel, stopped := b.running()
			<-started
			if how == "signal" {
				cancel()
			} else {
				b.put(stopName, "")
			}
			beat := func() {
				t.Helper()
				select {
				case beats <- time.Time{}:
				case <-time.After(time.Second):
					t.Error("plus aucun signe de vie")
				}
			}
			for range 3 {
				b.clock.add(4 * time.Minute)
				beat()
				beat() // reçu : le précédent est terminé
			}
			pid := getpid
			getpid = func() int { return pid() + 1 }
			_, _, err := claim(b.in, b.clock.now())
			getpid = pid
			if err == nil || !strings.HasPrefix(err.Error(), "Une surveillance est déjà en cours") {
				t.Errorf("seconde surveillance : %v", err)
			}
			close(finish)
			if err := stopped(); err != nil {
				t.Error(err)
			}
			b.wantFolder(b.in)
			b.wantClean()
		})
	}
}

// Une autre surveillance a pris la suite pendant le document en cours, puis s'est
// arrêtée : la nôtre ne repose pas sa marque.
func TestMarquePriseNonReposee(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "a")
	b.looks(4)
	started := make(chan struct{})
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		close(started)
		<-ctx.Done()
		os.Remove(b.path(markerName))
		time.Sleep(50 * time.Millisecond) // le temps d'un autre signe de vie
		return b.convertAll([]string{"a.jpg"}, o)
	}
	b.clock.add(b.w.Every)
	_, beats, _, stopped := b.running()
	<-started
	b.put(markerName, "SRV2;12;2026-12-22 14:01:00\n")
	go func() {
		for {
			select {
			case beats <- time.Time{}:
			case <-t.Context().Done():
				return
			}
		}
	}()
	if err := stopped(); !errors.Is(err, errTaken) {
		t.Errorf("erreur %v", err)
	}
	if exists(b.path(markerName)) {
		t.Error("marque reposée")
	}
}

// Le vrai moteur, arrêté pendant la fabrication d'un long document : le PDF est fini,
// les originaux sont rangés, le document suivant attend, et le journal le dit avant
// l'arrêt.
func TestArretPendantUnDocument(t *testing.T) {
	b := newBench(t)
	b.real()
	photo, err := os.ReadFile(filepath.Join("..", "..", "testdata", "photo.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	const pages = 15
	b.put("a.jpg", string(photo))
	for i := 2; i <= pages; i++ {
		b.put(fmt.Sprintf("a (%d).jpg", i), string(photo))
	}
	b.photo("b.jpg")
	b.looks(4)
	b.clock.add(b.w.Every)

	_, _, cancel, stopped := b.running()
	out := b.w.Options.Out
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
		found, _ := filepath.Glob(filepath.Join(out, ".alchidocs-*.tmp"))
		if slices.ContainsFunc(found, func(path string) bool { return !strings.HasSuffix(path, ".tenu.tmp") }) {
			break
		}
		if exists(filepath.Join(out, "a.pdf")) || time.Now().After(deadline) {
			t.Fatal("fabrication non surprise")
		}
	}
	cancel()
	if err := stopped(); err != nil {
		t.Error(err)
	}

	b.wantFolder(out, "a.pdf")
	b.wantFolder(b.in, "b.jpg")
	if entries, _ := os.ReadDir(b.w.Options.Done); len(entries) != pages {
		t.Errorf("%d originaux rangés, attendu %d", len(entries), pages)
	}
	b.wantJournal("Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.",
		"Surveillance arrêtée (Ctrl+C ou demande du système).")
}

// Une autre surveillance a pris la suite (machine restée en veille) : arrêt, sans
// toucher à sa marque.
func TestMarquePriseParUneAutre(t *testing.T) {
	b := newBench(t)
	_, beats, _, stopped := b.running()
	b.put(markerName, "SRV2;12;2026-12-22 14:01:00\n")
	beats <- time.Time{}
	if err := stopped(); !errors.Is(err, errTaken) {
		t.Errorf("erreur %v", err)
	}
	if !exists(b.path(markerName)) {
		t.Error("la marque de l'autre a été retirée")
	}
	b.wantJournal("Surveillance arrêtée : une autre a pris la suite sur ce dossier.")
}

// Le journal dit si le plafond de mémoire est posé.
func TestStartPlafondDeMemoire(t *testing.T) {
	capped := "mémoire plafonnée à 4 Go"
	if runtime.GOOS != "windows" {
		capped = "mémoire plafonnée à 5 Go environ (limite du processus)"
	}
	if got := cappedMemory("windows"); got != "mémoire plafonnée à 4 Go" {
		t.Errorf("Windows : %q", got)
	}
	if got := cappedMemory("linux"); got != "mémoire plafonnée à 5 Go environ (limite du processus)" {
		t.Errorf("Linux : %q", got)
	}
	for capped, want := range map[bool]string{
		true:  " s sans changement ; " + capped + ".\n",
		false: " s sans changement ; sans plafond dur de mémoire (limitez le conteneur ou le service).\n",
	} {
		var out bytes.Buffer
		_, c := config(t, &out)
		c.MemoryCapped = capped
		if _, err := start(c, newClock().now); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(out.String(), want) {
			t.Errorf("plafond posé %v : %q", capped, out.String())
		}
	}
}

func TestStart(t *testing.T) {
	var out bytes.Buffer
	in, c := config(t, &out)
	root := filepath.Dir(in)
	c.Options.Log = filepath.Join(root, "Suivi", "journal.txt")
	clock := newClock()
	if err := os.WriteFile(filepath.Join(in, stopName), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	w, err := start(c, clock.now)

	if err != nil {
		t.Fatal(err)
	}
	host, _ := os.Hostname()
	if text, err := os.ReadFile(filepath.Join(in, markerName)); err != nil || !strings.HasPrefix(string(text), host+";") || !strings.HasSuffix(string(text), ";2026-12-22 14:00:00\n") {
		t.Errorf("marque %q, %v", text, err)
	}
	want := "2026-12-22 14:00:00  Surveillance démarrée (version 1.2.3) : dossier " + in + " ; PDF dans " + filepath.Join(root, "PDF") +
		" ; originaux dans " + filepath.Join(root, "Traités") + " ; erreurs dans " + filepath.Join(root, "Erreurs") +
		" ; un regard toutes les 30 s, conversion d'un document après 120 s sans changement ; sans plafond dur de mémoire (limitez le conteneur ou le service).\n" +
		"2026-12-22 14:00:00  Une ancienne demande d'arrêt a été effacée.\n"
	if text, err := os.ReadFile(c.Options.Log); err != nil || string(text) != want || out.String() != want {
		t.Errorf("journal %q, sortie %q, %v", text, out.String(), err)
	}
	if exists(filepath.Join(in, stopName)) || w.dir != in {
		t.Error("l'ancienne demande d'arrêt est restée")
	}

	// Une seconde surveillance, un autre processus, est refusée, sans rien changer.
	other, old := os.Getpid()+1, getpid
	getpid = func() int { return other }
	t.Cleanup(func() { getpid = old })
	out.Reset()
	clock.add(staleAfter - time.Second)
	_, err = start(c, clock.now)
	if want := "Une surveillance est déjà en cours sur ce dossier (" + host + ", depuis 2026-12-22 14:00:00)."; err == nil || err.Error() != want {
		t.Errorf("erreur %v, attendu %q", err, want)
	}
	if out.Len() != 0 || !exists(filepath.Join(in, markerName)) {
		t.Errorf("sortie %q", out.String())
	}

	// La première ne donne plus signe de vie : la suivante prend la suite.
	clock.add(time.Second)
	next, err := start(c, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "2026-12-22 14:05:00  Une surveillance précédente s'était arrêtée brutalement ("+host+", depuis 2026-12-22 14:00:00) : celle-ci prend la suite.\n") {
		t.Errorf("journal %q", out.String())
	}
	if err := w.beat(); !errors.Is(err, errTaken) {
		t.Errorf("la première devrait s'arrêter : %v", err)
	}
	if err := next.beat(); err != nil {
		t.Error(err)
	}
	if err := w.marker.release(); err != nil || !exists(filepath.Join(in, markerName)) {
		t.Errorf("marque de l'autre retirée, %v", err)
	}
}

// En cas de refus, rien n'est créé.
func TestStartRefus(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, in string, c *Config)
		want   string
	}{
		"dossier absent": {func(_ *testing.T, in string, c *Config) { c.Options.In[0] = in + "x" }, "Dossier introuvable : "},
		"un fichier": {func(t *testing.T, in string, c *Config) {
			c.Options.In[0] = filepath.Join(in, "a.jpg")
		}, "Seul un dossier peut être surveillé : "},
		"sortie dans l'entrée":          {func(_ *testing.T, in string, c *Config) { c.Options.Out = in }, "Le dossier de sortie doit être différent"},
		"journal dans l'entrée":         {func(_ *testing.T, in string, c *Config) { c.Options.Log = filepath.Join(in, "j.txt") }, "Le journal ne peut pas être dans"},
		"journal impossible":            {func(_ *testing.T, _ string, c *Config) { c.Options.Log = filepath.Join(os.Args[0], "sous", "j.txt") }, "Le journal ne peut pas être écrit : "},
		"dossier du journal impossible": {func(_ *testing.T, in string, c *Config) { c.Options.Log = filepath.Join(in, "a.jpg", "sous", "j.txt") }, "Impossible de créer le dossier : "},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			in, conf := config(t, &out)
			if err := os.WriteFile(filepath.Join(in, "a.jpg"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			c.change(t, in, &conf)
			_, err := start(conf, time.Now)
			if err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Errorf("erreur %v, attendu %q", err, c.want)
			}
			entries, _ := os.ReadDir(in)
			siblings, _ := os.ReadDir(filepath.Dir(in))
			if len(entries) != 1 || len(siblings) != 1 || out.Len() != 0 {
				t.Errorf("il reste %v et %v, sortie %q", entries, siblings, out.String())
			}
		})
	}
}

func TestStop(t *testing.T) {
	dir := t.TempDir()
	now := newClock().now()
	check := func(want string) {
		t.Helper()
		if err := stop(dir, now); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("erreur %v, attendu %q", err, want)
		}
		if exists(filepath.Join(dir, stopName)) {
			t.Error("demande d'arrêt posée")
		}
	}
	check("Aucune surveillance n'est en cours sur ce dossier : ")
	m, _, err := claim(dir, now.Add(-staleAfter))
	if err != nil {
		t.Fatal(err)
	}
	check("La surveillance de ce dossier ne répond plus (")
	if err := m.refresh(now); err != nil {
		t.Fatal(err)
	}
	for range 2 { // une seconde demande ne gêne pas
		if err := stop(dir, now); err != nil || !exists(filepath.Join(dir, stopName)) {
			t.Errorf("Stop : %v", err)
		}
	}
	if err := stop(filepath.Join(dir, "absent"), now); err == nil || !strings.HasPrefix(err.Error(), "Dossier introuvable : ") {
		t.Errorf("erreur %v", err)
	}
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, errors.New("fermée") }

// Le fichier devient impossible à écrire : les lignes attendent son retour. Une fin
// de ligne dans un nom ne coupe pas la ligne.
func TestJournal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Suivi")
	path := filepath.Join(dir, "j.txt")
	j := &journal{out: closedWriter{}, path: path, now: newClock().now}
	if err := j.check(); err != nil {
		t.Fatal(err)
	}
	j.line("un")
	if err := os.Rename(dir, dir+" absent"); err != nil {
		t.Fatal(err)
	}
	j.line("deux %s", "a\nb.jpg")
	if err := os.Rename(dir+" absent", dir); err != nil {
		t.Fatal(err)
	}
	j.flush()
	j.line("trois")
	const at = "2026-12-22 14:00:00  "
	want := at + "un\n" + at + "deux a?b.jpg\n" + at + "trois\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Errorf("journal %q, attendu %q", got, want)
	}
}

func TestJournalAttenteBornee(t *testing.T) {
	j := &journal{out: io.Discard, path: filepath.Join(t.TempDir(), "absent", "j.txt"), now: newClock().now}
	for i := range 3000 {
		j.line("%d %s", i, strings.Repeat("x", 1000))
	}
	text := string(j.pending)
	if len(text) > maxPending || len(text) < maxPending-2000 || !strings.HasPrefix(text, "2026-") || !strings.Contains(text, "  2999 x") {
		t.Errorf("%d octets, début %.40q", len(text), text)
	}
}

// blockedWriter est une sortie que personne ne lit, jusqu'à ce que open soit fermé.
type blockedWriter struct {
	open chan struct{}
	mu   sync.Mutex
	text bytes.Buffer
}

func (w *blockedWriter) Write(p []byte) (int, error) {
	<-w.open
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text.Write(p)
}

func (w *blockedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text.String()
}

// La sortie ne se vide pas : les lignes ne l'attendent pas, celles de trop manquent, et la
// première qui passe ensuite dit combien. L'ordre est gardé.
func TestSortiePleine(t *testing.T) {
	w := &blockedWriter{open: make(chan struct{})}
	o := newOutput(w)
	j := &journal{out: o, path: filepath.Join(t.TempDir(), "j.txt"), now: newClock().now}
	const at = "2026-12-22 14:00:00  "
	var want strings.Builder
	total := maxWaiting + 1000
	for i := range total {
		fmt.Fprintf(o, "%s%d\n", at, i)
		// La sortie doit avoir pris sa première ligne avant que la file se remplisse : sur une
		// machine chargée, elle se réveillait trop tard et une ligne de plus était comptée.
		for deadline := time.Now().Add(10 * time.Second); i == 0 && len(o.lines) > 0 && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	}
	j.line("dans le fichier")
	if text, _ := os.ReadFile(j.path); string(text) != at+"dans le fichier\n" {
		t.Errorf("fichier %q", text)
	}
	close(w.open)
	for deadline := time.Now().Add(10 * time.Second); len(o.lines) > 0 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
	}
	j.line("après")
	j.line("encore")
	o.close(10 * time.Second)

	kept := strings.Count(w.String(), "\n") - 3   // la ligne qui dit le manque, et les deux dernières
	if kept < maxWaiting || kept > maxWaiting+1 { // une ligne de plus : celle que la sortie retenait
		t.Fatalf("%d lignes gardées", kept)
	}
	for i := range kept {
		fmt.Fprintf(&want, "%s%d\n", at, i)
	}
	fmt.Fprintf(&want, "%[1]sSortie non lue : %[2]d lignes du journal manquent ici.\n%[1]saprès\n%[1]sencore\n", at, total+1-kept)
	if got := w.String(); got != want.String() {
		t.Errorf("fin de la sortie : %q", got[max(0, len(got)-300):])
	}
}

// Une sortie que personne ne lit ne retient ni la conversion, ni l'arrêt.
func TestSortieJamaisLue(t *testing.T) {
	w := &blockedWriter{open: make(chan struct{})}
	defer close(w.open)
	in, c := config(t, w)
	c.Every, c.Settle = 50*time.Millisecond, 0
	c.Options.Log = filepath.Join(filepath.Dir(in), "journal.txt")
	photo, err := os.ReadFile(filepath.Join("..", "..", "testdata", "petit.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(in, "a.jpg"), photo, 0o644); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- Run(context.Background(), c) }()
	for deadline := time.Now().Add(10 * time.Second); !exists(filepath.Join(c.Options.Done, "a.jpg")); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("rien n'est converti")
		}
	}
	if err := Stop(in); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("la surveillance ne s'arrête pas")
	}
	if text, _ := os.ReadFile(c.Options.Log); !strings.HasSuffix(string(text), "Surveillance arrêtée (demande par le fichier .alchidocs-arret).\n") {
		t.Errorf("journal %q", text)
	}
}

// Une sortie lente, mais lue, reçoit tout, jusqu'à la dernière ligne.
func TestSortieComplete(t *testing.T) {
	w := &blockedWriter{open: make(chan struct{})}
	in, c := config(t, w)
	c.Every = time.Hour
	time.AfterFunc(300*time.Millisecond, func() { close(w.open) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, c); err != nil {
		t.Fatal(err)
	}
	got := w.String()
	if !strings.Contains(got, "Surveillance démarrée") || !strings.HasSuffix(got, "Surveillance arrêtée (Ctrl+C ou demande du système).\n") || strings.Count(got, "\n") != 2 {
		t.Errorf("%s : sortie %q", in, got)
	}
}

// Le vrai moteur, de vrais fichiers, des délais courts : deux pages arrivées l'une
// après l'autre donnent un seul PDF.
func TestDeBoutEnBout(t *testing.T) {
	in, c := config(t, io.Discard)
	c.Every, c.Settle = 50*time.Millisecond, 1500*time.Millisecond
	c.Options.Log = filepath.Join(filepath.Dir(in), "journal.txt")
	c.Options.Report = filepath.Join(filepath.Dir(in), "suivi.csv")
	photo, err := os.ReadFile(filepath.Join("..", "..", "testdata", "petit.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(in, name), photo, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(path string) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); !exists(path); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s n'arrive pas", path)
			}
		}
	}
	result := make(chan error, 1)
	go func() { result <- Run(context.Background(), c) }()
	wait(filepath.Join(in, markerName))

	put("NOTE 1.jpg")
	time.Sleep(200 * time.Millisecond)
	put("NOTE 1 (2).jpg")
	wait(filepath.Join(c.Options.Done, "NOTE 1 (2).jpg"))
	put("notes.docx")
	wait(filepath.Join(c.Options.Errors, "notes.docx"))
	if err := Stop(in); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("la surveillance ne s'arrête pas")
	}

	if entries, _ := os.ReadDir(in); len(entries) != 0 {
		t.Errorf("il reste %v", entries)
	}
	if entries, _ := os.ReadDir(c.Options.Out); len(entries) != 1 || entries[0].Name() != "NOTE 1.pdf" {
		t.Errorf("PDF : %v", entries)
	}
	text, _ := os.ReadFile(c.Options.Report)
	if strings.Count(string(text), "NOTE 1.pdf;2;") != 2 || strings.Count(string(text), "\r\n") != 4 {
		t.Errorf("suivi %q", text)
	}
	text, _ = os.ReadFile(c.Options.Log)
	for _, want := range []string{"Surveillance démarrée", "Conversion : 1 PDF créé, 0 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : notes.docx (format non pris en charge)", "Surveillance arrêtée"} {
		if strings.Count(string(text), want) != 1 {
			t.Errorf("%q absent ou répété dans le journal :\n%s", want, text)
		}
	}
}

// Un résultat ambigu doit arrêter la surveillance, pas replanifier le lot.
func TestManualReviewStopsWatch(t *testing.T) {
	b := newBench(t)
	b.put("a.jpg", "fixture")
	b.engine = func(files []string, o run.Options) (run.Result, error) {
		return run.Result{ManualReview: true, Warnings: []string{"résidu fictif"}}, nil
	}
	b.looks(5)
	if !b.w.manualReview || len(b.calls) != 1 {
		t.Fatalf("unexpected calls %d", len(b.calls))
	}
	b.put("b.jpg", "other fixture")
	b.looks(5)
	if len(b.calls) != 1 {
		t.Fatalf("unexpected retry %d", len(b.calls))
	}
	if err := b.w.run(context.Background(), nil, nil); err == nil {
		t.Fatal("manual review returned success")
	}
	if !strings.Contains(b.out.String(), "vérifier manuellement") {
		t.Fatal("missing stop message")
	}
}

func TestAncienneMarqueActive(t *testing.T) {
	dir := t.TempDir()
	now := newClock().now()
	old := marker{filepath.Join(dir, ".toutenpdf-surveillance"), "poste;42;début"}
	if err := old.create(now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := claim(dir, now); err == nil || !strings.Contains(err.Error(), "déjà en cours") || exists(filepath.Join(dir, markerName)) {
		t.Fatalf("seconde surveillance : %v", err)
	}
	if err := stop(dir, now); err != nil || !exists(filepath.Join(dir, ".toutenpdf-arret")) {
		t.Fatalf("arrêt de l'ancienne surveillance : %v", err)
	}
}

func TestAncienneMarquePerimee(t *testing.T) {
	dir := t.TempDir()
	now := newClock().now()
	old := marker{filepath.Join(dir, ".toutenpdf-surveillance"), "poste;42;début"}
	if err := old.create(now.Add(-staleAfter)); err != nil {
		t.Fatal(err)
	}
	m, owner, err := claim(dir, now)
	if err != nil || owner == "" || exists(old.path) || !exists(filepath.Join(dir, ".alchidocs-surveillance")) {
		t.Fatalf("reprise : %q, %v", owner, err)
	}
	if err := m.release(); err != nil {
		t.Fatal(err)
	}
}

func TestAncienneDemandeArret(t *testing.T) {
	b := newBench(t)
	ticks, beats, _, stopped := b.running()
	ticks <- time.Time{}
	b.put(".toutenpdf-arret", "")
	beats <- time.Time{}
	if err := stopped(); err != nil {
		t.Fatal(err)
	}
	b.wantClean()
	if exists(b.path(".toutenpdf-arret")) {
		t.Fatal("ancienne demande encore présente")
	}
	b.wantJournal("Surveillance arrêtée (demande par le fichier .toutenpdf-arret).")
}

func TestAncienneNoteReprise(t *testing.T) {
	b := newBench(t)
	b.photo("photo.jpg")
	name := strings.Replace(b.w.noteName(), ".alchidocs-", ".toutenpdf-", 1)
	if err := writeNote(filepath.Join(b.w.Options.Errors, name), "2\x00photo.jpg"); err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.wantFolder(b.w.Options.Errors, "photo.jpg")
	b.wantFolder(b.in)
}
