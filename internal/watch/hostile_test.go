package watch

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/linktest"
)

// notRead pose un fichier de 64 Mo à cet endroit, et vérifie que use ne le lit pas.
func notRead(t *testing.T, path string, use func()) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 64<<20); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	use()
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 8<<20 {
		t.Errorf("%d Mo pris : %s a été lu", n>>20, filepath.Base(path))
	}
}

// Une marque énorme est la marque d'un autre : refus au départ, arrêt en route, et
// jamais de lecture entière.
func TestMarqueEnorme(t *testing.T) {
	var out bytes.Buffer
	in, c := config(t, &out)
	mark := filepath.Join(in, markerName)
	notRead(t, mark, func() {
		if _, err := start(c, time.Now); err == nil || err.Error() != "Une surveillance est déjà en cours sur ce dossier (machine inconnue)." {
			t.Errorf("départ : %v", err)
		}
		if err := stop(in, time.Now().Add(staleAfter+time.Minute)); err == nil || !strings.Contains(err.Error(), "ne répond plus (machine inconnue)") {
			t.Errorf("--stop : %v", err)
		}
	})
	// Abandonnée, elle est remplacée.
	old := time.Now().Add(-staleAfter - time.Minute)
	if err := os.Chtimes(mark, old, old); err != nil {
		t.Fatal(err)
	}
	w, err := start(c, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(mark)
	notRead(t, mark, func() {
		if err := w.beat(); !errors.Is(err, errTaken) {
			t.Errorf("en route : %v", err)
		}
	})
	if err := w.marker.release(); err != nil || !exists(mark) {
		t.Errorf("release : %v", err)
	}
}

// Une marque remplacée par un lien vers la nôtre n'est plus la nôtre.
func TestMarqueLien(t *testing.T) {
	b := newBench(t)
	copied := filepath.Join(t.TempDir(), "copie")
	if err := os.Rename(b.path(markerName), copied); err != nil {
		t.Fatal(err)
	}
	linktest.Symlink(t, copied, b.path(markerName))
	if err := b.w.beat(); !errors.Is(err, errTaken) {
		t.Errorf("erreur %v", err)
	}
}

// Un dossier ou un lien au nom de la marque : le refus dit pourquoi, et n'y touche pas.
func TestNomDeLaMarquePris(t *testing.T) {
	for name, make := range map[string]func(t *testing.T, path string){
		"dossier vide":  func(t *testing.T, path string) { os.Mkdir(path, 0o755) },
		"dossier plein": func(t *testing.T, path string) { os.MkdirAll(filepath.Join(path, "plein"), 0o755) },
		"lien":          func(t *testing.T, path string) { redirect(t, t.TempDir(), path) },
	} {
		for _, now := range []time.Time{time.Now(), time.Now().Add(time.Hour)} { // récent, puis ancien
			t.Run(name, func(t *testing.T) {
				in, c := config(t, &bytes.Buffer{})
				path := filepath.Join(in, markerName)
				make(t, path)
				_, err := start(c, func() time.Time { return now })
				if want := "Le nom .alchidocs-surveillance est pris par un dossier, un lien ou un fichier spécial dans le dossier à surveiller : retirez-le, puis recommencez."; err == nil || err.Error() != want {
					t.Errorf("départ : %v", err)
				}
				if err := stop(in, now); err == nil || err.Error() != "Aucune surveillance n'est en cours sur ce dossier : "+in {
					t.Errorf("--stop : %v", err)
				}
				if !exists(path) || exists(filepath.Join(in, stopName)) {
					t.Error("dossier touché")
				}
			})
		}
	}
}

// Une marque datée dans le futur est périmée elle aussi, au-delà de quelques minutes :
// elle bloquerait sinon jusqu'à cette date.
func TestMarqueDuFutur(t *testing.T) {
	now := time.Now()
	for ahead, stale := range map[time.Duration]bool{time.Minute: false, staleAfter + time.Second: true, 24 * 365 * time.Hour: true} {
		in, c := config(t, &bytes.Buffer{})
		mark := filepath.Join(in, markerName)
		if err := os.WriteFile(mark, []byte("SRV2;1;2026-01-01 00:00:00\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(mark, now.Add(ahead), now.Add(ahead)); err != nil {
			t.Fatal(err)
		}
		if err := stop(in, now); (err != nil) != stale {
			t.Errorf("%v, --stop : %v", ahead, err)
		}
		if _, err := start(c, func() time.Time { return now }); (err == nil) != stale {
			t.Errorf("%v, départ : %v", ahead, err)
		}
	}
}

// Si un lien prend la place de la marque, ou de la demande d'arrêt, entre son contrôle et
// le changement de sa date, ce qu'il désigne n'est pas touché.
func TestDateSansSuivreUnLien(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "marque")
	redirect(t, target, link)
	dateStays(t, target, link)
}

func TestDateSansSuivreUnLienDeFichier(t *testing.T) {
	target := filepath.Join(t.TempDir(), "document.jpg")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "marque")
	linktest.Symlink(t, target, link)
	dateStays(t, target, link)
}

// dateStays vérifie que changer la date de link ne change pas celle de target.
func dateStays(t *testing.T, target, link string) {
	t.Helper()
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatal(err)
	}
	setTime(link, time.Now())
	if info, err := os.Stat(target); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("date changée : %v, %v", info.ModTime(), err)
	}
}

// Le texte d'une marque, écrit par n'importe qui, ne commande pas le terminal.
func TestMarqueNettoyee(t *testing.T) {
	if got, want := owner("pirate\x1b[31m\u202eROUGE;1;2026\n"), "pirate?[31m?ROUGE, depuis 2026"; got != want {
		t.Errorf("%q, attendu %q", got, want)
	}
}

// Le journal n'est pas écrit à travers un lien : refus au départ, sans rien laisser.
func TestJournalLien(t *testing.T) {
	var out bytes.Buffer
	in, c := config(t, &out)
	target := filepath.Join(t.TempDir(), "script.sh")
	if err := os.WriteFile(target, []byte("echo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.Options.Log = filepath.Join(filepath.Dir(in), "journal.txt")
	linktest.Symlink(t, target, c.Options.Log)
	_, err := start(c, time.Now)
	if want := "Le journal ne peut pas être un lien ni un fichier spécial : " + c.Options.Log; err == nil || err.Error() != want {
		t.Errorf("erreur %v, attendu %q", err, want)
	}
	if text, _ := os.ReadFile(target); string(text) != "echo\n" || exists(filepath.Join(in, markerName)) {
		t.Errorf("cible %q", text)
	}
}

// Le journal n'est pas écrit non plus derrière un dossier de l'entrée qui mène ailleurs.
func TestJournalDerriereUnLien(t *testing.T) {
	var out bytes.Buffer
	in, c := config(t, &out)
	elsewhere := t.TempDir()
	redirect(t, elsewhere, filepath.Join(in, "Journal"))
	for _, log := range []string{"journal.txt", filepath.Join("2026", "journal.txt")} {
		c.Options.Log = filepath.Join(in, "Journal", log)
		_, err := start(c, time.Now)
		if want := "Le dossier du journal est un raccourci vers un autre dossier : indiquez le vrai dossier."; err == nil || err.Error() != want {
			t.Errorf("erreur %v, attendu %q", err, want)
		}
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 || exists(filepath.Join(in, markerName)) || out.Len() != 0 {
		t.Errorf("écrit ailleurs : %v ; sortie %q", entries, out.String())
	}
}

// Un fichier qui existe et n'est pas un journal du programme n'est pas complété.
func TestJournalEtranger(t *testing.T) {
	for name, c := range map[string]struct {
		text  string
		taken bool
	}{
		"un PDF":                 {"%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n", false},
		"un suivi":               {"\ufeffdate;statut;fichier;pdf;pages;raison\r\n2026-12-22 14:00:00;converti;a.jpg;a.pdf;1;\r\n", false},
		"trois octets":           {"abc", false},
		"une autre date":         {"22/12/2026 14:00:00  Démarrage\n", false},
		"une date, autre suite":  {"2026-12-22 14:00:00;converti;a.jpg\n", false},
		"une date impossible":    {"2026-22-12 14:00:00  Démarrage\n", false},
		"un fichier vide":        {"", true},
		"un journal":             {"2026-12-22 14:00:00  Surveillance démarrée (version 0.1.0).\n", true},
		"un journal d'une ligne": {"2026-12-22 14:00:00  x", true},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			in, conf := config(t, &out)
			conf.Options.Log = filepath.Join(filepath.Dir(in), "fichier")
			if err := os.WriteFile(conf.Options.Log, []byte(c.text), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := start(conf, time.Now)
			text, _ := os.ReadFile(conf.Options.Log)
			if c.taken {
				if err != nil || !strings.HasPrefix(string(text), c.text) || !strings.Contains(string(text), "Surveillance démarrée (version 1.2.3)") {
					t.Errorf("erreur %v, journal %q", err, text)
				}
				return
			}
			if want := "Le fichier donné pour le journal existe déjà et n'est pas un journal d'Alchidocs : rien n'y a été écrit (" + conf.Options.Log + ")."; err == nil || err.Error() != want {
				t.Errorf("erreur %v, attendu %q", err, want)
			}
			if string(text) != c.text || exists(filepath.Join(in, markerName)) || out.Len() != 0 {
				t.Errorf("fichier %q, sortie %q", text, out.String())
			}
		})
	}
}

// Un démarrage refusé parce qu'une autre surveillance tient le dossier laisse une ligne
// au journal demandé, et nulle part ailleurs.
func TestRefusAuJournal(t *testing.T) {
	var out bytes.Buffer
	in, c := config(t, &out)
	root := filepath.Dir(in)
	if err := os.WriteFile(filepath.Join(in, markerName), []byte("SRV2;12;2026-12-22 14:01:00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	refused := now.Format(dateFormat) + "  Démarrage refusé : Une surveillance est déjà en cours sur ce dossier (SRV2, depuis 2026-12-22 14:01:00).\n"
	old := "2026-12-22 14:00:00  Surveillance démarrée (version 0.1.0).\n"
	for name, text := range map[string]string{"ancien.txt": old, "etranger.txt": "précieux", "Suivi/neuf.txt": "", "": ""} {
		c.Options.Log = ""
		if name != "" {
			c.Options.Log = filepath.Join(root, name)
		}
		if text != "" {
			if err := os.WriteFile(c.Options.Log, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := start(c, func() time.Time { return now }); err == nil || !strings.HasPrefix(err.Error(), "Une surveillance est déjà en cours") {
			t.Errorf("%s : erreur %v", name, err)
		}
		want := text + refused
		if text == "précieux" {
			want = text
		}
		if got, _ := os.ReadFile(c.Options.Log); name != "" && string(got) != want {
			t.Errorf("%s : %q, attendu %q", name, got, want)
		}
	}
	if out.Len() != 0 { // l'erreur elle-même y sera écrite
		t.Errorf("sortie %q", out.String())
	}
}

// Tout autre refus laisse la même ligne, et rien d'autre : un partage pas encore connecté,
// des dossiers mal choisis. Rien n'est écrit si le journal est sous le dossier d'entrée, même
// absent, ou refusé lui-même.
func TestToutRefusAuJournal(t *testing.T) {
	for name, c := range map[string]struct {
		change func(root string, c *Config)
		want   string // début de la raison ; vide : aucune ligne
	}{
		"entrée absente":       {func(root string, c *Config) { c.Options.In[0] += "x" }, "Dossier introuvable : "},
		"plusieurs entrées":    {func(root string, c *Config) { c.Options.In = append(c.Options.In, root) }, ""}, // le journal est sous l'une d'elles
		"sortie dans l'entrée": {func(_ string, c *Config) { c.Options.Out = c.Options.In[0] }, "Le dossier de sortie doit être différent du dossier d'entrée."},
		"suivi dans l'entrée":  {func(_ string, c *Config) { c.Options.Report = filepath.Join(c.Options.In[0], "s.csv") }, "Le fichier de suivi ne peut pas être dans"},
		"journal sous l'absente": {func(_ string, c *Config) {
			c.Options.In[0] += "x"
			c.Options.Log = filepath.Join(c.Options.In[0], "Suivi", "j.txt")
		}, ""},
		"journal sous l'entrée": {func(_ string, c *Config) {
			c.Options.Log, c.Options.Out = filepath.Join(c.Options.In[0], "Suivi", "j.txt"), c.Options.In[0]
		}, ""},
		"journal dans « Traités »": {func(_ string, c *Config) {
			c.Options.Log = filepath.Join(c.Options.Done, "j.txt")
			c.Options.In[0] += "x"
		}, ""},
		"journal et suivi": {func(_ string, c *Config) { c.Options.In[0] += "x"; c.Options.Report = c.Options.Log }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			in, conf := config(t, &out)
			root := filepath.Dir(in)
			conf.Options.Log = filepath.Join(root, "Journal", "j.txt")
			c.change(root, &conf)
			_, err := start(conf, newClock().now)
			if err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Errorf("erreur %v", err)
			}
			text, _ := os.ReadFile(conf.Options.Log)
			want, folders := "", 1
			if c.want != "" {
				want, folders = "2026-12-22 14:00:00  Démarrage refusé : "+err.Error()+"\n", 2
			}
			if entries, _ := os.ReadDir(root); string(text) != want || len(entries) != folders || out.Len() != 0 {
				t.Errorf("journal %q, attendu %q ; dossiers %v, sortie %q", text, want, entries, out.String())
			}
		})
	}
}

// Remplacé en route, il n'est plus écrit ; ses lignes attendent.
func TestJournalLienEnRoute(t *testing.T) {
	dir := t.TempDir()
	path, target := filepath.Join(dir, "j.txt"), filepath.Join(dir, "cible")
	j := &journal{out: &bytes.Buffer{}, path: path, now: newClock().now}
	j.line("un")
	os.Remove(path)
	linktest.Symlink(t, target, path)
	j.line("deux")
	if exists(target) || len(j.pending) == 0 {
		t.Error("journal écrit à travers le lien")
	}
	os.Remove(path)
	j.line("trois")
	if text, _ := os.ReadFile(path); strings.Count(string(text), "\n") != 2 {
		t.Errorf("journal %q", text)
	}
}

// La demande d'arrêt ne s'écrit pas à travers un lien, et ne vide rien.
func TestStopDejaPris(t *testing.T) {
	b := newBench(t)
	target := filepath.Join(t.TempDir(), "victime")
	if err := os.WriteFile(target, []byte("précieux"), 0o644); err != nil {
		t.Fatal(err)
	}
	taken := "Le nom .alchidocs-arret est pris par un dossier, un lien ou un fichier spécial dans le dossier surveillé : retirez-le, puis recommencez."
	if err := os.Mkdir(b.path(stopName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := stop(b.in, b.clock.now()); err == nil || err.Error() != taken {
		t.Errorf("dossier : %v", err)
	}
	os.Remove(b.path(stopName))
	linktest.Symlink(t, target, b.path(stopName))
	if err := stop(b.in, b.clock.now()); err == nil || err.Error() != taken {
		t.Errorf("lien : %v", err)
	}
	if text, _ := os.ReadFile(target); string(text) != "précieux" {
		t.Errorf("cible %q", text)
	}
}

// Un fichier toujours ignoré a une ligne au journal et une dans le suivi, même si
// rien d'autre n'arrive, et n'en a pas d'autre ensuite.
func TestLienSignaleUneFois(t *testing.T) {
	b := newBench(t)
	b.real()
	b.w.Options.Report = filepath.Join(filepath.Dir(b.in), "suivi.csv")
	target := filepath.Join(t.TempDir(), "secret.pdf")
	if err := os.WriteFile(target, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	linktest.Symlink(t, target, b.path("a.pdf"))
	b.looks(10)
	b.photo("b.jpg")
	b.looks(10)
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : a.pdf (fichier ignoré (lien ou fichier spécial))",
		"Conversion : 1 PDF créé, 1 fichier laissé de côté (dont 1 déjà signalé), 0 avertissement.")
	if len(b.calls) != 2 {
		t.Errorf("%d appels du moteur", len(b.calls))
	}
	if text, _ := os.ReadFile(b.w.Options.Report); strings.Count(string(text), "a.pdf") != 1 {
		t.Errorf("suivi %q", text)
	}
	b.wantFolder(b.in, "a.pdf")

	// Retiré puis reposé, il est nouveau.
	os.Remove(b.path("a.pdf"))
	b.looks(1)
	linktest.Symlink(t, target, b.path("a.pdf"))
	b.looks(2)
	b.wantJournal("Conversion : 0 PDF créé, 1 fichier laissé de côté, 0 avertissement.",
		"Laissé de côté : a.pdf (fichier ignoré (lien ou fichier spécial))")
}
