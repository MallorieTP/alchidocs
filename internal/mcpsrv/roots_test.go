package mcpsrv

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

const (
	outsideText = "Chemin hors des dossiers autorisés : « "
	noMove      = "Sans --root, le serveur ne déplace aucun fichier : relancez-le avec --root <dossier> pour ranger les originaux (done, errors)."
)

// tree rend tout ce que contient un dossier, avec les tailles : rien ne doit y bouger.
func tree(t *testing.T, root string) []string {
	t.Helper()
	var all []string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, _ error) error {
		all = append(all, path)
		return nil
	})
	return all
}

// Un texte lu par l'assistant lui fait demander de sortir une clé et un contrat de leur
// dossier : refusé avec ou sans --root, et rien n'a bougé ni n'a été créé.
func TestSortieDeFichiersRefusee(t *testing.T) {
	home := t.TempDir()
	ssh, papers, shared := filepath.Join(home, ".ssh"), filepath.Join(home, "Documents"), filepath.Join(home, "Partage")
	key, contract := filepath.Join(ssh, "id_rsa"), filepath.Join(papers, "contrat.docx")
	put(t, "casse.jpg", key)
	put(t, "casse.jpg", contract)
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	for name, roots := range map[string][]string{"sans racine": nil, "avec racine": {shared}} {
		t.Run(name, func(t *testing.T) {
			cs := connect(t, roots...)
			refused(t, cs, "convert_files", map[string]any{"files": []string{key}, "errors": shared}, outsideText)
			refused(t, cs, "convert_files", map[string]any{"files": []string{key}, "out": shared, "errors": shared}, outsideText)
			refused(t, cs, "convert_folder", map[string]any{"in": papers, "out": filepath.Join(shared, "PDF"), "errors": shared}, outsideText)
			refused(t, cs, "convert_folder", map[string]any{"in": papers, "done": filepath.Join(papers, "..", "Partage")}, outsideText)
			refused(t, cs, "convert_folder", map[string]any{"in": papers, "report": filepath.Join(shared, "s.csv")}, outsideText)
			if after := tree(t, home); !slices.Equal(after, before) {
				t.Errorf("avant %q, après %q", before, after)
			}
		})
	}
}

// Sans racine, le serveur crée des PDF et un suivi sous le dossier des fichiers, mais ne
// déplace jamais rien : un assistant trompé viderait n'importe quel dossier.
func TestSansRacineRienNeBouge(t *testing.T) {
	in := t.TempDir()
	a := filepath.Join(in, "a.jpg")
	put(t, "petit.jpg", a)
	cs, before := connect(t), tree(t, in)
	for _, args := range []map[string]any{{"in": in}, {"in": in, "out": filepath.Join(in, "PDF")}, {"in": in, "done": filepath.Join(in, "Faits")}} {
		refused(t, cs, "convert_folder", args, outsideText)
	}
	refused(t, cs, "convert_files", map[string]any{"files": []string{a}}, outsideText)
	if after := tree(t, in); !slices.Equal(after, before) {
		t.Fatalf("fichiers déplacés ou créés : %v", after)
	}
}

// soon rend ce que rend f, ou arrête l'essai si f ne rend pas la main.
func soon(t *testing.T, what string, f func() bool) bool {
	t.Helper()
	done := make(chan bool, 1)
	go func() { done <- f() }()
	select {
	case ok := <-done:
		return ok
	case <-time.After(5 * time.Second):
		t.Fatalf("%s : aucune réponse", what)
		return false
	}
}

func TestWithin(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Scans")
	put(t, "petit.jpg", filepath.Join(root, "sous", "a.jpg"))
	put(t, "petit.jpg", filepath.Join(root+"2", "a.jpg"))
	for path, want := range map[string]bool{
		root:                                 true,
		root + string(filepath.Separator):    true,
		filepath.Join(root, "sous", "a.jpg"): true,
		filepath.Join(root, "sous", "absent", "encore"): true,
		root + "2":                          false, // même début, autre dossier
		filepath.Join(root+"2", "a.jpg"):    false,
		filepath.Dir(root):                  false,
		filepath.Join(root, "..", "Scans2"): false,
		root + string(filepath.Separator) + ".." + string(filepath.Separator) + "Scans2": false,
		filepath.Join(root, "sous", "..", "x"):                                           true,
		filepath.Join(root, "..x"):                                                       true, // un nom comme un autre
	} {
		if _, got := within(root, path); got != want {
			t.Errorf("%s : %v, attendu %v", path, got, want)
		}
	}
	if _, ok := within(filepath.Join(root, "absent"), filepath.Join(root, "absent", "x")); ok {
		t.Error("racine absente")
	}
	long := root + strings.Repeat(string(filepath.Separator)+"x", 200_000)
	if !soon(t, "chemin très long", func() bool { _, ok := within(root, long); return ok }) {
		t.Error("chemin très long refusé")
	}
}

// Un chemin de milliers de dossiers bloquerait le serveur des minutes ou des heures, et
// laisserait tous ces dossiers sur le disque. Un vrai chemin long marche.
func TestCheminTropLong(t *testing.T) {
	const sep = string(filepath.Separator)
	in := filepath.Join(t.TempDir(), "entree")
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	before := tree(t, in)
	deep := func(size int) string { // un chemin d'exactement size caractères
		path := in + strings.Repeat(sep+strings.Repeat("é", 60), (size-len(in))/61)
		return path + strings.Repeat("x", size-utf8.RuneCountInString(path))
	}
	for name, roots := range map[string][]string{"avec racine": {in}} {
		cs := connect(t, roots...)
		for param, path := range map[string]string{"in": deep(1001), "out": deep(1001), "done": deep(1001), "report": deep(1001) + ".csv"} {
			args := map[string]any{"in": in}
			args[param] = path
			refused(t, cs, "convert_folder", args, "Chemin refusé : il dépasse 1 000 caractères (« "+string([]rune(path)[:60])+"… »).")
		}
		refused(t, cs, "convert_files", map[string]any{"files": []string{deep(1001)}}, "Chemin refusé : il dépasse 1 000 caractères")
		if after := tree(t, in); !slices.Equal(after, before) {
			t.Errorf("%s : avant %q, après %q", name, before, after)
		}
	}
	if r, _ := converted(t, connect(t, in), "convert_folder", map[string]any{"in": in, "out": deep(435)}); len(r.Made) != 1 {
		t.Errorf("435 caractères : %+v", r)
	}
}

// Une racine ne se contourne ni par une jonction ni par un lien placés dedans, pour
// lire comme pour ranger, que la suite du chemin existe ou non.
func TestRacineContournee(t *testing.T) {
	base := t.TempDir()
	root, secret := filepath.Join(base, "Scans"), filepath.Join(base, "Secret")
	put(t, "petit.jpg", filepath.Join(root, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(secret, "s.jpg"))
	bypass := filepath.Join(root, "passage")
	redirect(t, secret, bypass)
	before := tree(t, secret)
	cs := connect(t, root)
	refused(t, cs, "convert_folder", map[string]any{"in": bypass}, outsideText)
	refused(t, cs, "convert_files", map[string]any{"files": []string{filepath.Join(bypass, "s.jpg")}}, outsideText)
	for _, dest := range []string{bypass, filepath.Join(bypass, "x", "y")} {
		refused(t, cs, "convert_folder", map[string]any{"in": root, "out": dest}, outsideText)
		refused(t, cs, "convert_folder", map[string]any{"in": root, "done": dest}, outsideText)
	}
	// Sans racine, le dossier des fichiers en tient lieu.
	refused(t, connect(t), "convert_folder", map[string]any{"in": root, "out": bypass}, outsideText)
	if after := tree(t, secret); !slices.Equal(after, before) {
		t.Errorf("avant %q, après %q", before, after)
	}
}

// interruptedAfter est un contexte annulé dès que path existe.
type interruptedAfter struct {
	context.Context
	path string
}

func (c interruptedAfter) Err() error {
	if exists(c.path) {
		return context.Canceled
	}
	return nil
}

// Annulé en route, l'outil rend ce qui est déjà fait.
func TestAnnulationEnRoute(t *testing.T) {
	in := filepath.Join(t.TempDir(), "entree")
	for _, n := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		put(t, "petit.jpg", filepath.Join(in, n))
	}
	done := filepath.Join(in, "Faits")
	ctx := interruptedAfter{context.Background(), filepath.Join(done, "a.jpg")}
	_, res, err := allowed{in}.convertFolder(ctx, nil, folderInput{In: in, options: options{Done: done}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Made) != 1 || res.Made[0].PDF != filepath.Join(in, "PDF", "a.pdf") || len(res.Warnings) != 1 ||
		!strings.HasPrefix(res.Warnings[0], "Conversion interrompue avant la fin : ") {
		t.Errorf("résultat %+v", res)
	}
	if !exists(filepath.Join(in, "b.jpg")) || !exists(filepath.Join(in, "c.jpg")) {
		t.Error("les fichiers restants ont bougé")
	}
}

// firstLook est un contexte qui appelle change la première fois qu'on lui demande s'il
// est annulé : les chemins de l'appel sont alors déjà contrôlés.
type firstLook struct {
	context.Context
	change func()
}

func (c firstLook) Err() error {
	c.change()
	return nil
}

// Un fichier remplacé, pendant que l'appel attend son tour, par un lien vers un dossier :
// ce dossier n'est pas listé, le lien est seulement signalé. Dans une racine, seul un lien
// relatif passe le contrôle des chemins.
func TestFichierDevenuDossier(t *testing.T) {
	for name, withRoot := range map[string]bool{"lien dans la racine": true} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			a, link, other := filepath.Join(root, "entree", "a.jpg"), filepath.Join(root, "entree", "lien"), filepath.Join(root, "Autre")
			put(t, "petit.jpg", a)
			put(t, "petit.jpg", filepath.Join(other, "s.jpg"))
			roots := allowed{}
			if withRoot {
				roots = allowed{root}
				if err := os.Symlink(filepath.Join("..", "Autre"), link); err != nil {
					t.Skip(err) // sous Windows, il y faut un droit particulier
				}
			} else {
				redirect(t, other, link)
			}
			ctx := firstLook{context.Background(), sync.OnceFunc(func() {
				os.Remove(a)
				if err := os.Rename(link, a); err != nil {
					t.Error(err)
				}
			})}
			_, res, err := roots.convertFiles(ctx, nil, filesInput{Files: []string{a}})
			if err != nil || len(res.Made) != 0 || len(res.Skipped) != 1 || res.Skipped[0].File != a {
				t.Errorf("résultat %+v, %v", res, err)
			}
		})
	}
}

// Un dossier remplacé par un lien après le contrôle des chemins, pendant que l'appel
// attend son tour : rien ne sort de la racine, à lire comme à ranger.
func TestLienPoseApresLeControle(t *testing.T) {
	for _, swapped := range []string{"entree", "Faits"} {
		base := t.TempDir()
		root, secret := filepath.Join(base, "Scans"), filepath.Join(base, "Secret")
		put(t, "petit.jpg", filepath.Join(root, "entree", "a.jpg"))
		put(t, "petit.jpg", filepath.Join(secret, "s.jpg"))
		dir := filepath.Join(root, swapped)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		before := tree(t, secret)
		ctx := firstLook{context.Background(), sync.OnceFunc(func() {
			if err := os.Rename(dir, dir+"2"); err != nil {
				t.Error(err)
			}
			redirect(t, secret, dir)
		})}
		in := filepath.Join(root, "entree")
		_, _, err := allowed{root}.convertFolder(ctx, nil, folderInput{In: in, options: options{Out: filepath.Join(root, "PDF"), Done: filepath.Join(root, "Faits")}})
		if err == nil || !strings.HasPrefix(err.Error(), outsideText+dir) {
			t.Errorf("%s : erreur %v", swapped, err)
		}
		if after := tree(t, secret); !slices.Equal(after, before) {
			t.Errorf("%s : avant %q, après %q", swapped, before, after)
		}
	}
}
