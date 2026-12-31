package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// folders rend les réglages par défaut avec d'autres dossiers ; un chemin
// relatif part de dir.
func folders(dir, in, out, done, errs string) Config {
	c := Default(dir)
	c.In, c.Out, c.Done, c.Errors = resolve(dir, in), resolve(dir, out), resolve(dir, done), resolve(dir, errs)
	return c
}

func iniText(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// save enregistre c dans le fichier personnel, celui de user, puis vérifie son texte, sa
// relecture, l'absence de fichier temporaire, et que rien n'est écrit dans exe, le
// dossier du programme.
func save(t *testing.T, exe, user string, c Config, want string) {
	t.Helper()
	before, _ := os.ReadDir(exe)
	changed, err := Save(exe, user, c)
	if err != nil || !changed {
		t.Errorf("Save = %v, %v", changed, err)
	}
	if got := iniText(t, user); got != want {
		t.Errorf("fichier %q, attendu %q", got, want)
	}
	got, err := Load(exe, user)
	if err != nil || !strings.EqualFold(got.In, c.In) || !strings.EqualFold(got.Out, c.Out) ||
		got.Done != c.Done || got.Errors != c.Errors {
		t.Errorf("relu %+v, %v ; attendu %+v", got, err, c)
	}
	if entries, _ := os.ReadDir(user); len(entries) != 1 {
		t.Errorf("il reste d'autres fichiers : %v", entries)
	}
	if after, _ := os.ReadDir(exe); len(after) != len(before) {
		t.Errorf("écrit à côté du programme : %v", after)
	}
}

// Le dossier du profil est créé au besoin, et seuls les dossiers changés sont écrits.
func TestSaveNouveauFichier(t *testing.T) {
	dir, user := t.TempDir(), filepath.Join(t.TempDir(), "Local", "Alchidocs")
	save(t, dir, user, folders(dir, ".", "Sortie", "Traités", "Ratés"), "sortie = Sortie\r\nerreurs = Ratés\r\n")
}

// Le fichier du programme n'est pas touché ; le personnel dit seulement ce qui diffère.
func TestSaveAvecFichierDuProgramme(t *testing.T) {
	const given = "sortie = Commun\ntraites = Faits\nsuivi = s.csv\n"
	dir, user := writeIni(t, given), t.TempDir()
	save(t, dir, user, folders(dir, ".", "Commun", "Autre", "Erreurs"), "traites = Autre\r\n")
	save(t, dir, user, folders(dir, ".", "Commun", "Faits", "Erreurs"), "traites = Faits\r\n")
	if got := iniText(t, dir); got != given {
		t.Errorf("fichier du programme %q", got)
	}
}

// Espaces et accents se relisent sans guillemets.
func TestSaveRelatifOuAbsolu(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Dir(dir)
	c := folders(dir, `Reçus d'été\à faire`, parent, dir+" bis", `Q:\Mes PDF\Ratés & co`)
	save(t, dir, t.TempDir(), c, `entree = Reçus d'été\à faire`+"\r\nsortie = "+parent+"\r\ntraites = "+dir+" bis\r\n"+
		`erreurs = Q:\Mes PDF\Ratés & co`+"\r\n")
}

// Windows ne distingue pas les majuscules : le dossier reste dans celui du
// programme.
func TestSaveAutreCasse(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("majuscules sous Windows")
	}
	dir := t.TempDir()
	c := Default(dir)
	c.In, c.Out = strings.ToUpper(dir), filepath.Join(strings.ToUpper(dir), "Sortie")
	save(t, dir, t.TempDir(), c, "sortie = Sortie\r\n")
}

// Seules les lignes des dossiers changés bougent ; une clé absente s'ajoute.
func TestSaveMiseAJour(t *testing.T) {
	for name, c := range map[string]struct{ before, after string }{
		"fins de ligne Unix": {
			"# mes réglages\n\nqualite = originale\n  sortie=\"PDF\"\n; fin\nsuivi = Suivi\\s.csv\nerreurs = Erreurs\n",
			"# mes réglages\n\nqualite = originale\nsortie = Sortie\n; fin\nsuivi = Suivi\\s.csv\nerreurs = Erreurs\n"},
		"BOM et fins de ligne Windows": {
			"\ufeffsortie = PDF\r\n\r\n# x\r\nentree = .\r\ntraites = \"Traités\"\r\nerreurs = Erreurs",
			"\ufeffsortie = Sortie\r\n\r\n# x\r\nentree = .\r\ntraites = \"Traités\"\r\nerreurs = Erreurs"},
		"dernière ligne non terminée": {
			"entree = .\r\nsortie = PDF",
			"entree = .\r\nsortie = Sortie"},
		"clé absente, dernière ligne non terminée": {
			"entree = .", "entree = .\r\nsortie = Sortie\r\n"},
		"clé répétée ou vide": { // la dernière valeur non vide compte à la lecture
			"sortie = A\nsortie = B\nsortie =\nentree =\ntraites = Traités\nerreurs = Erreurs\n",
			"sortie = A\nsortie = Sortie\nsortie =\nentree =\ntraites = Traités\nerreurs = Erreurs\n"},
		"fichier vide": {
			"", "sortie = Sortie\r\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, user := t.TempDir(), writeIni(t, c.before)
			save(t, dir, user, folders(dir, ".", "Sortie", "Traités", "Erreurs"), c.after)
		})
	}
}

// Rien de nouveau : aucun fichier créé, ni réécrit, quelle que soit sa façon de dire
// les mêmes dossiers.
func TestSaveSansChangement(t *testing.T) {
	dir, user := t.TempDir(), filepath.Join(t.TempDir(), "Alchidocs")
	if changed, err := Save(dir, user, Default(dir)); changed || err != nil {
		t.Errorf("Save = %v, %v", changed, err)
	}
	if _, err := os.Lstat(user); err == nil {
		t.Error("le dossier du profil a été créé")
	}
	if runtime.GOOS != "windows" {
		t.Skip("chemins de Windows")
	}
	text := "entree = \".\"\nsortie=" + filepath.Join(dir, "PDF") + "\ntraites = Traités\nerreurs = .\\Erreurs\n"
	user = writeIni(t, text)
	path := filepath.Join(user, fileName)
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	changed, err := Save(dir, user, Default(dir))
	info, statErr := os.Stat(path)
	if changed || err != nil || statErr != nil || !info.ModTime().Equal(old) || iniText(t, user) != text {
		t.Errorf("Save = %v, %v ; %v ; %q", changed, err, info.ModTime(), iniText(t, user))
	}
}

// En cas d'échec, le fichier d'origine est intact et rien d'autre ne reste.
func TestSaveImpossible(t *testing.T) {
	for name, c := range map[string]struct {
		text    string
		prepare func(t *testing.T, path string)
		out     string
	}{
		"lecture seule": {"sortie = PDF\n", func(t *testing.T, path string) {
			if err := os.Chmod(path, 0o444); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(path, 0o644) })
		}, "Sortie"},
		"ouvert ailleurs": {"sortie = PDF\n", func(t *testing.T, path string) {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
		}, "Sortie"},
		"devenu invalide":       {"sorti = x\n", func(*testing.T, string) {}, "Sortie"},
		"nom impossible à dire": {"sortie = PDF\n", func(*testing.T, string) {}, "Sortie\u00a0"},
	} {
		t.Run(name, func(t *testing.T) {
			if runtime.GOOS != "windows" && (name == "lecture seule" || name == "ouvert ailleurs") {
				t.Skip("hors de Windows, un tel fichier se remplace")
			}
			dir, user := t.TempDir(), writeIni(t, c.text)
			c.prepare(t, filepath.Join(user, fileName))
			changed, err := Save(dir, user, folders(dir, ".", c.out, "Traités", "Erreurs"))
			if changed || err == nil {
				t.Errorf("Save = %v, %v", changed, err)
			}
			if got := iniText(t, user); got != c.text {
				t.Errorf("fichier %q, attendu %q", got, c.text)
			}
			if entries, _ := os.ReadDir(user); len(entries) != 1 {
				t.Errorf("il reste d'autres fichiers : %v", entries)
			}
		})
	}
}

// Un dossier non donné n'est pas écrit, que le fichier le dise ou non.
func TestSaveSansEntree(t *testing.T) {
	dir := t.TempDir()
	c := folders(dir, ".", "Sortie", "Traités", "Erreurs")
	c.In = ""
	for _, before := range []string{"", "entree = À faire\r\n"} {
		user := writeIni(t, before)
		if changed, err := Save(dir, user, c); !changed || err != nil {
			t.Errorf("Save = %v, %v", changed, err)
		}
		if got := iniText(t, user); got != before+"sortie = Sortie\r\n" {
			t.Errorf("fichier %q", got)
		}
	}
}

// filepath.Rel ne rend jamais la main entre la racine d'un partage avec et sans
// son séparateur final.
func TestRelativeRacineDePartage(t *testing.T) {
	if filepath.VolumeName(`\\srv\part`) == "" {
		t.Skip("partages de Windows")
	}
	for _, c := range []struct{ dir, path, want string }{
		{`\\srv\part`, `\\srv\part\`, "."},
		{`\\srv\part\`, `\\SRV\part`, "."},
		{`\\srv\part`, `\\srv\part`, "."},
		{`\\srv\part`, `\\srv\part\PDF`, "PDF"},
		{`\\srv\part\`, `\\srv\part\PDF`, "PDF"},
		{`\\srv\part\outil`, `\\srv\part\`, `\\srv\part\`},
		{`\\srv\part`, `\\srv\autre\`, `\\srv\autre\`},
		{`D:\`, `D:\`, "."},
	} {
		got := make(chan string, 1)
		go func() { got <- relative(c.dir, c.path) }()
		select {
		case rel := <-got:
			if rel != c.want {
				t.Errorf("%s depuis %s : %s, attendu %s", c.path, c.dir, rel, c.want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s depuis %s : aucune réponse", c.path, c.dir)
		}
	}
}

// Profil inconnu, ou impossible à créer : une erreur, rien d'écrit à côté du programme.
func TestSaveProfilImpossible(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "fichier")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"", filepath.Join(file, "Alchidocs")} {
		if changed, err := Save(dir, user, folders(dir, ".", "Sortie", "Traités", "Erreurs")); changed || err == nil {
			t.Errorf("%q : Save = %v, %v", user, changed, err)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("écrit à côté du programme : %v", entries)
	}
}

func TestRepriseAnciensReglages(t *testing.T) {
	dir, profil := t.TempDir(), t.TempDir()
	user := filepath.Join(profil, "Alchidocs")
	old := filepath.Join(profil, "ToutEnPDF", "toutenpdf.ini")
	voisin := filepath.Join(dir, "toutenpdf.ini")
	const texte = bom + "# commentaire\r\nsortie = Perso\r\n; suite\r\nqualite = originale\r\n"
	if err := os.Mkdir(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(voisin, "entree = Photos\nsortie = Commun\n")
	write(old, texte)
	c, err := Load(dir, user)
	if err != nil || c.In != filepath.Join(dir, "Photos") || c.Out != filepath.Join(dir, "Perso") {
		t.Fatalf("anciens réglages : %+v, %v", c, err)
	}
	c.Out = filepath.Join(dir, "Choix")
	save(t, dir, user, c, strings.Replace(texte, "Perso", "Choix", 1))
	if data, err := os.ReadFile(old); err != nil || string(data) != texte {
		t.Fatalf("ancien fichier modifié : %q, %v", data, err)
	}
	write(old, "invalide")
	if got, err := Load(dir, user); err != nil || got != c {
		t.Fatalf("priorité du nouveau profil : %+v, %v", got, err)
	}
	write(filepath.Join(dir, fileName), "")
	write(voisin, "invalide")
	if got, err := Load(dir, user); err != nil || got.In != dir || got.Out != c.Out {
		t.Fatalf("priorité du nouveau fichier vide : %+v, %v", got, err)
	}
}

func TestReglagesInvalidesSansRepli(t *testing.T) {
	dir := writeIni(t, "invalide")
	if err := os.WriteFile(filepath.Join(dir, "toutenpdf.ini"), []byte("sortie = Ancien"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, ""); err == nil || !strings.HasPrefix(err.Error(), fileName) {
		t.Fatalf("erreur attendue dans le nouveau fichier : %v", err)
	}
}
