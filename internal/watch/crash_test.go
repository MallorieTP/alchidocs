package watch

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/run"
)

// fell simule la chute du programme pendant le premier document qu'il lit, puis son
// redémarrage dans le même conteneur : même machine, même numéro de processus.
func (b *bench) fell() {
	b.Helper()
	died := false
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		o.End = nil // il n'a pas eu le temps
		begin := o.Begin
		o.Begin = func(doc []run.Entry) {
			begin(doc)
			died = true
			panic("chute")
		}
		return run.Execute(ctx, o)
	}
	for range 10 {
		func() {
			defer func() { recover() }()
			b.looks(1)
		}()
		if died {
			break
		}
	}
	if !died {
		b.Fatal("aucun document lu")
	}
	b.restart()
}

func (b *bench) restart() {
	b.Helper()
	b.out.Reset()
	w, err := start(b.w.Config, b.clock.now)
	if err != nil {
		b.Fatal(err)
	}
	b.w = w
	b.real()
}

// journalLines rend les lignes du journal qui contiennent text, sans date.
func (b *bench) journalLines(text string) []string {
	var list []string
	for line := range strings.Lines(b.out.String()) {
		if strings.Contains(line, text) {
			list = append(list, strings.TrimSpace(line[len(dateFormat)+2:]))
		}
	}
	return list
}

const retried = "Le programme s'était arrêté pendant ce document : nouvel essai (NOTE 1.jpg, NOTE 1 (2).jpg)."

// Un document qui fait tomber le programme est essayé une seconde fois ; à la seconde
// chute, il va dans « Erreurs », et les autres sont convertis.
func TestDeuxChutes(t *testing.T) {
	b := newBench(t)
	b.w.Options.Report = filepath.Join(filepath.Dir(b.in), "suivi.csv")
	b.photo("NOTE 1.jpg")
	b.photo("NOTE 1 (2).jpg")
	b.photo("z.jpg")

	b.fell()
	if got := b.journalLines("arrêté pendant"); !slices.Equal(got, []string{retried}) {
		t.Errorf("première chute : %q", got)
	}
	b.wantFolder(b.in, "NOTE 1.jpg", "NOTE 1 (2).jpg", "z.jpg")

	b.fell()
	for _, name := range []string{"NOTE 1.jpg", "NOTE 1 (2).jpg"} {
		if got := b.journalLines("Laissé de côté : " + name + " (a fait tomber le programme deux fois)"); len(got) != 1 {
			t.Errorf("seconde chute, %s :\n%s", name, b.out)
		}
	}
	b.wantFolder(b.w.Options.Errors, "NOTE 1.jpg", "NOTE 1 (2).jpg")
	if text, _ := os.ReadFile(b.w.Options.Report); strings.Count(string(text), "a fait tomber le programme deux fois") != 2 {
		t.Errorf("suivi %q", text)
	}

	b.looks(6)
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Out, "z.pdf")
}

// Une seule chute (coupure de courant…) : le document est converti au second essai, et
// un autre document qui tombe plus tard repart de zéro.
func TestUneChute(t *testing.T) {
	b := newBench(t)
	b.photo("NOTE 1.jpg")
	b.photo("NOTE 1 (2).jpg")
	b.fell()
	b.looks(6)
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Out, "NOTE 1.pdf")
	b.photo("a.jpg")
	b.fell()
	b.wantFolder(b.in, "a.jpg")
	b.wantFolder(b.w.Options.Errors)
}

// Une fois le document réglé au second essai, ou retiré par quelqu'un, un nouveau
// fichier du même nom a droit lui aussi à deux essais.
func TestMemeNomApresUneChute(t *testing.T) {
	for name, settle := range map[string]func(b *bench){
		"converti": func(b *bench) { b.looks(6) },
		"retiré":   func(b *bench) { os.Remove(b.path("a.jpg")); b.looks(1) },
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.photo("a.jpg")
			b.fell()
			settle(b)
			b.wantFolder(b.in)
			b.photo("a.jpg")
			b.fell()
			b.wantFolder(b.in, "a.jpg")
			b.wantFolder(b.w.Options.Errors)
			if got := b.journalLines("nouvel essai (a.jpg)"); len(got) != 1 {
				t.Errorf("journal %s", b.out)
			}
		})
	}
}

// La note est là pendant la lecture, avec tous les noms, et plus après, même si le
// document échoue.
func TestNoteDuDocumentEnCours(t *testing.T) {
	b := newBench(t)
	b.photo("a.jpg")
	b.photo("a (2).jpg")
	b.put("b.jpg", "illisible")
	var notes []string
	b.w.execute = func(ctx context.Context, o run.Options) (run.Result, error) {
		begin := o.Begin
		o.Begin = func(doc []run.Entry) {
			begin(doc)
			text, _ := os.ReadFile(b.w.notePath())
			notes = append(notes, string(text))
		}
		return run.Execute(ctx, o)
	}
	b.looks(6)
	if name := filepath.Base(b.w.notePath()); !regexp.MustCompile(`^\.alchidocs-en-cours-[0-9a-f]{8}$`).MatchString(name) {
		t.Errorf("note nommée %q", name)
	}
	if want := []string{"1\x00a.jpg\x00a (2).jpg", "1\x00b.jpg"}; !slices.Equal(notes, want) {
		t.Errorf("notes %q, attendu %q", notes, want)
	}
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Errors, "b.jpg")
}

// Chute pendant le rangement : des pages sont déjà parties. Celles qui restent ne font pas
// un PDF amputé, elles vont dans « Erreurs », et le suivi le dit.
func TestChutePendantLeRangement(t *testing.T) {
	const reason = "document interrompu pendant son rangement (ses autres pages sont déjà dans « Traités » ou « Erreurs »)"
	for name, c := range map[string]struct {
		note string
		fall func(b *bench) // laisse le disque comme la chute l'aurait fait
		out  []string       // les PDF attendus : aucun de plus
		errs []string
	}{
		"document converti": {"1\x00NOTE 1.jpg\x00NOTE 1 (2).jpg", func(b *bench) {
			b.photo("NOTE 1.jpg")
			b.photo("NOTE 1 (2).jpg")
			b.looks(6)
			if err := os.Rename(filepath.Join(b.w.Options.Done, "NOTE 1 (2).jpg"), b.path("NOTE 1 (2).jpg")); err != nil {
				b.Fatal(err)
			}
		}, []string{"NOTE 1.pdf"}, []string{"NOTE 1 (2).jpg"}},
		"document en erreur": {"1\x00NOTE 1.jpg\x00NOTE 1 (2).jpg\x00NOTE 1 (3).jpg", func(b *bench) {
			b.photo("NOTE 1 (2).jpg")
			b.photo("NOTE 1 (3).jpg")
		}, nil, []string{"NOTE 1 (2).jpg", "NOTE 1 (3).jpg"}},
		"au second essai": {"2\x00NOTE 1.jpg\x00NOTE 1 (2).jpg", func(b *bench) {
			b.photo("NOTE 1 (2).jpg")
		}, nil, []string{"NOTE 1 (2).jpg"}},
		"page devenue un dossier": {"1\x00NOTE 1.jpg\x00NOTE 1 (2).jpg", func(b *bench) {
			b.photo("NOTE 1 (2).jpg")
			if err := os.Mkdir(b.path("NOTE 1.jpg"), 0o755); err != nil {
				b.Fatal(err)
			}
		}, nil, []string{"NOTE 1 (2).jpg"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.real()
			b.w.Options.Report = filepath.Join(filepath.Dir(b.in), "suivi.csv")
			c.fall(b)
			if err := os.MkdirAll(b.w.Options.Errors, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := writeNote(b.w.notePath(), c.note); err != nil {
				t.Fatal(err)
			}
			b.photo("z.jpg")

			b.restart()
			b.looks(6)

			b.wantFolder(b.w.Options.Out, append(c.out, "z.pdf")...)
			b.wantFolder(b.w.Options.Errors, c.errs...)
			text, _ := os.ReadFile(b.w.Options.Report)
			for _, page := range c.errs {
				if got := b.journalLines("Laissé de côté : " + page + " (" + reason + ")"); len(got) != 1 {
					t.Errorf("journal :\n%s", b.out)
				}
			}
			if strings.Count(string(text), reason) != len(c.errs) {
				t.Errorf("suivi %q", text)
			}
		})
	}
}

// Une note posée par un déposant dans le dossier surveillé n'est pas lue : les documents
// des autres sont convertis, entiers.
func TestNoteForgeeDansLeDepot(t *testing.T) {
	for name, text := range map[string]string{
		"une page": "2\x00NOTE 77.jpg",
		"tout":     "2\x00NOTE 77.jpg\x00NOTE 77 (2).jpg\x00z.jpg",
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.photo("NOTE 77.jpg")
			b.photo("NOTE 77 (2).jpg")
			b.photo("z.jpg")
			b.put(".alchidocs-en-cours", text)
			b.put(filepath.Base(b.w.notePath()), text)
			b.restart()
			b.looks(6)
			b.wantFolder(b.w.Options.Errors)
			b.wantFolder(b.w.Options.Out, "NOTE 77.pdf", "z.pdf")
			b.wantFolder(b.w.Options.Done, "NOTE 77.jpg", "NOTE 77 (2).jpg", "z.jpg")
		})
	}
}

// Un dossier plein, au nom de la note, posé par un déposant : la règle des deux chutes
// joue toujours.
func TestDossierAuNomDeLaNote(t *testing.T) {
	b := newBench(t)
	for _, name := range []string{".alchidocs-en-cours", filepath.Base(b.w.notePath())} {
		if err := os.MkdirAll(filepath.Join(b.path(name), "plein"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b.photo("a.jpg")
	b.fell()
	b.fell()
	b.wantFolder(b.w.Options.Errors, "a.jpg")
}

// « Erreurs » est absent au redémarrage (partage pas encore là) : la note qu'il contient
// n'est pas crue inexistante. Rien n'est converti jusqu'à son retour.
func TestErreursAbsentAuDemarrage(t *testing.T) {
	b := newBench(t)
	errs := b.w.Options.Errors
	b.photo("NOTE 1.jpg")
	b.photo("NOTE 1 (2).jpg")
	b.fell()
	b.w.begin([]run.Entry{{Path: b.path("NOTE 1.jpg")}, {Path: b.path("NOTE 1 (2).jpg")}})
	os.Remove(b.path("NOTE 1.jpg")) // rangée juste avant la seconde chute
	if err := os.Rename(errs, errs+" absent"); err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.photo("z.jpg")
	b.looks(6)
	b.wantFolder(b.w.Options.Out)
	want := "Erreur : Le dossier « Erreurs » est introuvable, et il peut dire quel document était en cours à l'arrêt du programme : rien n'est converti en attendant. Reconnectez-le ou, s'il a été supprimé, recréez-le (" + errs + "). Nouvel essai au prochain regard."
	if got := b.journalLines("introuvable"); !slices.Equal(got, []string{want}) {
		t.Errorf("journal %q, attendu %q", got, want)
	}
	if err := os.Rename(errs+" absent", errs); err != nil {
		t.Fatal(err)
	}
	b.looks(6)
	b.wantFolder(b.w.Options.Out, "z.pdf")
	b.wantFolder(errs, "NOTE 1 (2).jpg")
}

// « Erreurs » ne peut pas être créé : même sans chute connue, il peut revenir avec une note.
// Sinon il est créé au départ, et son absence après une chute n'est jamais normale.
func TestErreursImpossibleACreer(t *testing.T) {
	b := newBench(t)
	if !exists(b.w.Options.Errors) {
		t.Error("« Erreurs » n'est pas créé au départ")
	}
	if err := b.w.marker.release(); err != nil {
		t.Fatal(err)
	}
	share := filepath.Join(filepath.Dir(b.in), "partage")
	if err := os.WriteFile(share, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	b.w.Options.Errors = filepath.Join(share, "Erreurs")
	b.restart()
	if b.w.recovered || len(b.journalLines("introuvable")) != 1 {
		t.Errorf("journal %q", b.out)
	}
	os.Remove(share)
	if err := os.MkdirAll(b.w.Options.Errors, 0o755); err != nil {
		t.Fatal(err)
	}
	b.photo("NOTE 1 (2).jpg")
	if err := writeNote(b.w.notePath(), "1\x00NOTE 1.jpg\x00NOTE 1 (2).jpg"); err != nil {
		t.Fatal(err)
	}
	b.looks(6)
	b.wantFolder(b.w.Options.Out)
	b.wantFolder(b.w.Options.Errors, "NOTE 1 (2).jpg")
}

// Deux surveillances rangent dans le même dossier « Erreurs » : l'une n'efface pas la
// note de l'autre, et ne la lit pas.
func TestDeuxSurveillancesMemesErreurs(t *testing.T) {
	a, other := newBench(t), newBench(t)
	other.w.Options.Errors = a.w.Options.Errors
	a.photo("NOTE 1.jpg")
	a.photo("NOTE 1 (2).jpg")
	a.fell()
	begin := a.w.begin
	begin([]run.Entry{{Path: a.path("NOTE 1.jpg")}, {Path: a.path("NOTE 1 (2).jpg")}}) // seconde chute

	other.photo("NOTE 1.jpg")
	other.restart()
	if got := other.journalLines("arrêté pendant"); len(got) != 0 {
		t.Errorf("note de l'autre lue : %q", got)
	}
	other.looks(6)
	other.wantFolder(other.w.Options.Out, "NOTE 1.pdf")

	a.restart()
	a.wantFolder(a.w.Options.Errors, "NOTE 1.jpg", "NOTE 1 (2).jpg")
}

// Une note illisible ou étrange ne fait sortir ni entrer aucun fichier.
func TestNoteForgee(t *testing.T) {
	b := newBench(t)
	outside := filepath.Join(filepath.Dir(b.in), "dehors.jpg")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.photo("a.jpg")
	put := func(text string) {
		t.Helper()
		if err := writeNote(b.w.notePath(), text); err != nil {
			t.Fatal(err)
		}
	}
	name := filepath.Base(b.w.notePath())
	sub := filepath.Join(b.in, "sous")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for kind, text := range map[string]string{
		"chemin remontant": "2\x00../dehors.jpg",
		"chemin complet":   "2\x00" + outside,
		"avec un vrai nom": "2\x00a.jpg\x00../dehors.jpg",
		"deux points":      "2\x00..",
		"le dossier":       "2\x00.",
		"un sous-dossier":  "2\x00sous",
		"absent":           "2\x00absent.jpg",
		"vide":             "",
		"sans nom":         "2",
		"nom vide":         "2\x00",
	} {
		put(text)
		b.restart()
		if got := b.journalLines(name); len(got) != 1 || got[0] != "Le fichier "+name+" ne désigne aucun document du dossier : il est retiré." {
			t.Errorf("%s : journal %q", kind, got)
		}
		b.wantFolder(b.in, "a.jpg", "sous")
		b.wantFolder(b.w.Options.Errors)
	}
	// La marque de la surveillance n'est pas un document.
	put("2\x00" + markerName)
	b.restart()
	if !exists(b.path(markerName)) || exists(b.w.notePath()) {
		t.Error("la marque a été déplacée, ou la note est restée")
	}

	notRead(t, b.w.notePath(), b.restart)
	b.wantFolder(b.in, "a.jpg", "sous")
	if !exists(outside) {
		t.Error("le fichier du dehors a bougé")
	}
}

// Une conversion qui dure se voit au journal, toutes les 5 minutes, même quand l'arrêt est
// demandé ; un autre document repart de zéro.
func TestConversionLongue(t *testing.T) {
	b := newBench(t)
	doc := []run.Entry{{Path: b.path("NOTE 1.jpg")}, {Path: b.path("NOTE 1 (2).jpg")}}
	beats := func(d time.Duration) {
		t.Helper()
		for range d / beatEvery {
			b.clock.add(beatEvery)
			if err := b.w.beat(); err != nil && err != errStop {
				t.Fatal(err)
			}
		}
	}
	beats(time.Hour) // aucun document
	b.w.begin(doc)
	beats(5*time.Minute - beatEvery)
	b.wantJournal()
	beats(beatEvery)
	b.wantJournal("Conversion en cours depuis 5 minutes : NOTE 1.jpg")
	beats(5*time.Minute - beatEvery)
	b.wantJournal()
	b.put(stopName, "")
	beats(5*time.Minute + beatEvery)
	b.wantJournal("Conversion en cours depuis 10 minutes : NOTE 1.jpg", "Conversion en cours depuis 15 minutes : NOTE 1.jpg")
	b.w.end()
	beats(time.Hour)
	b.w.begin([]run.Entry{{Path: b.path("z.jpg")}})
	beats(4 * time.Minute)
	b.wantJournal()
	beats(time.Minute)
	b.wantJournal("Conversion en cours depuis 5 minutes : z.jpg")
}

// Arrêt demandé pendant un document : il est fini, et aucune note ne reste.
func TestArretSansNote(t *testing.T) {
	b := newBench(t)
	b.real()
	b.photo("a.jpg")
	b.looks(4)
	b.clock.add(b.w.Every)
	ticks, beats, _, stopped := b.running()
	ticks <- time.Time{}
	if err := stop(b.in, b.clock.now()); err != nil {
		t.Fatal(err)
	}
	beats <- time.Time{}
	if err := stopped(); err != nil {
		t.Error(err)
	}
	b.wantFolder(b.in)
	b.wantFolder(b.w.Options.Out, "a.pdf")
	b.wantClean()
}

// Une marque à mon nom et à mon numéro est celle d'un mort : reprise sans attendre.
// Celle d'une autre machine, ou d'un autre processus, est respectée.
func TestRepriseImmediate(t *testing.T) {
	in, c := config(t, &bytes.Buffer{})
	host, _ := os.Hostname()
	mark := filepath.Join(in, markerName)
	for text, taken := range map[string]bool{
		host + ";7;2026-12-22 13:59:00\n":            true,
		host + ";77;2026-12-22 13:59:00\n":           false,
		"autre-" + host + ";7;2026-12-22 13:59:00\n": false,
	} {
		old := getpid
		getpid = func() int { return 7 }
		t.Cleanup(func() { getpid = old })
		if err := os.WriteFile(mark, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		w, err := start(c, time.Now)
		if (err == nil) != taken {
			t.Errorf("%q : %v", text, err)
		}
		if err == nil {
			w.marker.release()
		}
		os.Remove(mark)
	}
}

// Un dossier nommé comme la demande d'arrêt n'arrête rien, et n'empêche pas de
// redémarrer ; une ligne au journal, pas plus.
func TestDossierAuNomDArret(t *testing.T) {
	const line = "Le nom .alchidocs-arret est pris par un dossier, un lien ou un fichier spécial : ce n'est pas une demande d'arrêt, il est ignoré. Retirez-le."
	b := newBench(t)
	b.real()
	if err := os.MkdirAll(filepath.Join(b.path(stopName), "plein"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.photo("a.jpg")
	for range 8 {
		if err := b.w.beat(); err != nil {
			t.Fatalf("arrêt : %v", err)
		}
		b.looks(1)
	}
	if got := b.journalLines(stopName); !slices.Equal(got, []string{line}) {
		t.Errorf("journal %q", got)
	}
	b.wantFolder(b.w.Options.Out, "a.pdf")

	b.restart()
	b.w.beat()
	b.looks(2)
	if got := b.journalLines(stopName); !slices.Equal(got, []string{line}) {
		t.Errorf("journal au redémarrage %q", got)
	}

	// Le dossier retiré, une vraie demande arrête.
	os.RemoveAll(b.path(stopName))
	if err := stop(b.in, b.clock.now()); err != nil {
		t.Fatal(err)
	}
	if err := b.w.beat(); err != errStop {
		t.Errorf("vraie demande : %v", err)
	}
}
