package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"alchidocs/internal/imgload"
	"alchidocs/internal/watch"
)

// fakeWatch remplace la surveillance et note ses réglages.
func fakeWatch(t *testing.T, err error) *[]watch.Config {
	t.Helper()
	old := runWatch
	got := &[]watch.Config{}
	runWatch = func(ctx context.Context, c watch.Config) error {
		if ctx.Err() != nil {
			t.Error("contexte déjà annulé")
		}
		*got = append(*got, c)
		return err
	}
	t.Cleanup(func() { runWatch = old })
	return got
}

// La surveillance sait si le plafond de mémoire est posé.
func TestMainWatchPlafondDeMemoire(t *testing.T) {
	root, in, out := dirs(t)
	got := fakeWatch(t, nil)
	t.Cleanup(func() { MemoryCapped = false })
	for _, MemoryCapped = range []bool{true, false} {
		call(t, root, "--watch", "--in", in, "--out", out, "--done", filepath.Join(root, "Faits"), "--errors", filepath.Join(root, "Rates"))
		if last := len(*got) - 1; last < 0 || (*got)[last].MemoryCapped != MemoryCapped {
			t.Errorf("plafond posé %v : %+v", MemoryCapped, *got)
		}
	}
}

func TestMainWatch(t *testing.T) {
	root, in, out := dirs(t)
	done, errs := filepath.Join(root, "Faits"), filepath.Join(root, "Rates")
	base := []string{"--watch", "--in", in, "--out", out, "--done", done, "--errors", errs}

	got := fakeWatch(t, nil)
	if code, stdout, stderr := call(t, root, base...); code != 0 || stdout != "" || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, _, stderr := call(t, root, append(base, "--ocr", "--every", "5", "--settle=0", "--log", "j.txt", "--report", "s.csv", "--group", "no", "--quality", "original")...)
	if code != 0 || len(*got) != 2 {
		t.Fatalf("code %d, stderr %q, %d appels", code, stderr, len(*got))
	}

	c := (*got)[0]
	if c.Every != 30*time.Second || c.Settle != 2*time.Minute || c.Version != Version || c.Stdout == nil ||
		len(c.Options.In) != 1 || c.Options.In[0] != in || c.Options.Out != out || c.Options.Done != done || c.Options.Errors != errs ||
		c.Options.OCR || !c.Options.Group || c.Options.Log != "" || c.Options.Report != "" {
		t.Errorf("par défaut : %+v", c)
	}
	if c = (*got)[1]; c.Every != 5*time.Second || c.Settle != 0 || c.Options.Log != "j.txt" || c.Options.Report != "s.csv" ||
		!c.Options.OCR || c.Options.Group || c.Options.Quality != imgload.Original {
		t.Errorf("avec options : %+v", c)
	}
}

// Le fichier de réglages ne donne aucun dossier à la surveillance.
func TestMainWatchIni(t *testing.T) {
	exeDir, in, out := dirs(t)
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("entree = entree\nsortie = PDF\ntraites = Faits\nerreurs = Rates\nsuivi = s.csv\n"))
	got := fakeWatch(t, nil)
	for want, args := range map[string][]string{
		"Indiquez le dossier de sortie avec --out.\n":                {"--watch", "--in", in},
		"Indiquez le dossier des originaux convertis avec --done.\n": {"--watch", "--in", in, "--out", out},
		"Donnez avec --in le dossier à surveiller, et un seul.\n":    {"--watch"},
	} {
		if code, _, stderr := call(t, exeDir, args...); code != 2 || stderr != want {
			t.Errorf("%q : code %d, stderr %q", args, code, stderr)
		}
	}
	code, _, stderr := call(t, exeDir, "--watch", "--in", in, "--out", out, "--done", "d", "--errors", "e")
	if code != 0 || len(*got) != 1 || (*got)[0].Options.Report != "" {
		t.Errorf("code %d, stderr %q, %+v", code, stderr, *got)
	}
}

func TestMainWatchRefus(t *testing.T) {
	root, in, out := dirs(t, "a.jpg")
	done, errs := filepath.Join(root, "Faits"), filepath.Join(root, "Rates")
	all := []string{"--watch", "--in", in, "--out", out, "--done", done, "--errors", errs}
	for want, args := range map[string][]string{
		"Donnez avec --in le dossier à surveiller, et un seul.":                        append(all, "--in", root),
		"L'option --json ne va pas avec --watch.":                                      append(all, "--json"),
		"Les options --watch et --stop ne vont pas ensemble.":                          append(all, "--stop"),
		"Indiquez le dossier de sortie avec --out.":                                    {"--watch", "--in", in, "--done", done, "--errors", errs},
		"Indiquez le dossier des originaux convertis avec --done.":                     {"--watch", "--in", in, "--out", out, "--errors", errs},
		"Indiquez le dossier des fichiers non convertis avec --errors.":                {"--watch", "--in", in, "--out", out, "--done", done},
		"Valeur invalide pour --every : 4 (un nombre de secondes, de 5 à 86400).":      append(all, "--every", "4"),
		"Valeur invalide pour --every : 1m (un nombre de secondes, de 5 à 86400).":     append(all, "--every", "1m"),
		"Valeur invalide pour --settle : -1 (un nombre de secondes, de 0 à 86400).":    append(all, "--settle", "-1"),
		"Valeur invalide pour --settle : 86401 (un nombre de secondes, de 0 à 86400).": append(all, "--settle", "86401"),
		"L'option --watch ne prend pas de valeur.":                                     {"--watch=oui", "--in", in},
		"L'option --every ne va qu'avec --watch.":                                      {"--in", in, "--out", out, "--every", "30"},
		"L'option --settle ne va qu'avec --watch.":                                     {"--in", in, "--out", out, "--settle", "30"},
		"L'option --log ne va qu'avec --watch.":                                        {"--in", in, "--out", out, "--log", "j.txt"},
		"L'option --stop ne va qu'avec --in, une seule fois.":                          {"--stop", "--in", in, "--out", out},
		"L'option --stop ne va qu'avec --in, une seule fois. ":                         {"--stop"},
		"L'option --stop ne va qu'avec --in, une seule fois.  ":                        {"--stop", "--in", in, "--in", root},
	} {
		got := fakeWatch(t, nil)
		code, stdout, stderr := call(t, root, args...)
		if code != 2 || stdout != "" || stderr != strings.TrimRight(want, " ")+"\n" || len(*got) != 0 {
			t.Errorf("%q : code %d, stdout %q, stderr %q, attendu %q", args, code, stdout, stderr, want)
		}
	}
	wantFolder(t, root, "entree")
	wantFolder(t, in, "a.jpg")
}

// Un refus de la surveillance elle-même : code 2, et rien n'est créé.
func TestMainWatchRefusDuMoteur(t *testing.T) {
	root, in, out := dirs(t, "a.jpg")
	done, errs := filepath.Join(root, "Faits"), filepath.Join(root, "Rates")
	for want, args := range map[string][]string{
		"Seul un dossier peut être surveillé : ":                  {"--watch", "--in", filepath.Join(in, "a.jpg"), "--out", out, "--done", done, "--errors", errs},
		"Dossier introuvable : ":                                  {"--watch", "--in", filepath.Join(root, "absent"), "--out", out, "--done", done, "--errors", errs},
		"Le dossier « Traités » doit être différent du dossier d": {"--watch", "--in", in, "--out", out, "--done", in, "--errors", errs},
		"Le journal ne peut pas être dans le dossier":             {"--watch", "--in", in, "--out", out, "--done", done, "--errors", errs, "--log", filepath.Join(in, "j.txt")},
	} {
		if code, stdout, stderr := call(t, root, args...); code != 2 || stdout != "" || !strings.HasPrefix(stderr, want) {
			t.Errorf("code %d, stdout %q, stderr %q, attendu %q", code, stdout, stderr, want)
		}
	}
	wantFolder(t, root, "entree")
	wantFolder(t, in, "a.jpg")

	fakeWatch(t, errors.New("Refusé."))
	if code, _, stderr := call(t, root, "--watch", "--in", in, "--out", out, "--done", done, "--errors", errs); code != 2 || stderr != "Refusé.\n" {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
}

// Une tâche planifiée n'a pas de terminal : un réglage refusé laisse aussi sa ligne au journal.
func TestMainWatchRefusAuJournal(t *testing.T) {
	root, in, out := dirs(t)
	log := filepath.Join(root, "Journal", "j.txt")
	all := []string{"--watch", "--in", in, "--out", out, "--done", filepath.Join(root, "Faits"), "--errors", filepath.Join(root, "Rates"), "--log", log}
	want := ""
	for _, c := range []struct {
		reason string
		args   []string
	}{
		{"L'option --json ne va pas avec --watch.", append(slices.Clone(all), "--json")},
		{"Indiquez le dossier de sortie avec --out.", []string{"--watch", "--in", in, "--log", log}},
		{"Indiquez le dossier des originaux convertis avec --done.", []string{"--watch", "--in", in, "--out", out, "--log", log}},
		{"Valeur invalide pour --every : 1 (un nombre de secondes, de 5 à 86400).", append(slices.Clone(all), "--every", "1")},
		{"Dossier introuvable : " + in + "x", append([]string{"--watch", "--in", in + "x"}, all[3:]...)},
	} {
		code, _, stderr := call(t, root, c.args...)
		if code != 2 || stderr != c.reason+"\n" {
			t.Errorf("code %d, stderr %q", code, stderr)
		}
		want += "Démarrage refusé : " + c.reason + "\n"
	}
	text, _ := os.ReadFile(log)
	got := ""
	for line := range strings.Lines(string(text)) {
		_, reason, _ := strings.Cut(line, "  ")
		got += reason
	}
	if got != want {
		t.Errorf("journal :\n%s\nattendu :\n%s", got, want)
	}
	wantFolder(t, root, "Journal", "entree")
}

func TestMainStop(t *testing.T) {
	root, in, _ := dirs(t)
	code, stdout, stderr := call(t, root, "--stop", "--in", in)
	if code != 2 || stdout != "" || stderr != "Aucune surveillance n'est en cours sur ce dossier : "+in+"\n" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	put(t, filepath.Join(in, ".alchidocs-surveillance"), []byte("SRV;1;2026-12-22 14:00:00\n"))
	code, stdout, stderr = call(t, root, "--stop", "--in", in)
	if code != 0 || stdout != "Arrêt demandé : la surveillance s'arrêtera après le document en cours. Si elle a été coupée de force il y a moins de 5 minutes, elle est déjà arrêtée.\n" || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if info, err := os.Stat(filepath.Join(in, ".alchidocs-arret")); err != nil || info.Size() != 0 {
		t.Errorf("demande d'arrêt : %v, %v", info, err)
	}
}

func TestMainAideWatch(t *testing.T) {
	_, stdout, _ := call(t, t.TempDir(), "--help")
	for _, want := range []string{"--watch", "--stop", "--every", "--settle", "--log"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%s absent de l'aide", want)
		}
	}
}
