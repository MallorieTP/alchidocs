package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"alchidocs/internal/imgload"
)

func writeIni(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "alchidocs.ini"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDefault(t *testing.T) {
	dir := t.TempDir()
	want := Config{
		In:      dir,
		Out:     filepath.Join(dir, "PDF"),
		Done:    filepath.Join(dir, "Traités"),
		Errors:  filepath.Join(dir, "Erreurs"),
		Quality: imgload.Light,
	}
	if got := Default(dir); got != want {
		t.Errorf("Default = %+v, attendu %+v", got, want)
	}
}

func TestLoadIni(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("chemins de Windows")
	}
	dir := writeIni(t, "\ufeff# réglages\r\nentree = .\r\nsortie = D:\\PDF\r\ntraites = Traités\r\nerreurs = Erreurs\r\nqualite = originale\r\n")
	got, err := Load(dir, "")
	want := Config{
		In:      dir,
		Out:     `D:\PDF`,
		Done:    filepath.Join(dir, "Traités"),
		Errors:  filepath.Join(dir, "Erreurs"),
		Quality: imgload.Original,
	}
	if err != nil || got != want {
		t.Errorf("Load = %+v, %v ; attendu %+v", got, err, want)
	}
}

func TestLoadIniPartiel(t *testing.T) {
	dir := writeIni(t, "; commentaire\n\nsortie = Sortie\n")

	got, err := Load(dir, "")
	want := Default(dir)
	want.Out = filepath.Join(dir, "Sortie")
	if err != nil || got != want {
		t.Errorf("Load = %+v, %v ; attendu %+v", got, err, want)
	}
}

func TestLoadIniAbsent(t *testing.T) {
	dir := t.TempDir()
	got, err := Load(dir, filepath.Join(dir, "absent"))
	if err != nil || got != Default(dir) {
		t.Errorf("Load = %+v, %v", got, err)
	}
}

func TestLoadIniInvalide(t *testing.T) {
	for content, wants := range map[string][]string{
		"entree = .\nsorti = x\n": {"ligne 2", "sorti"},
		"qualite = haute\n":       {"ligne 1", "haute"},
		"\nsortie\n":              {"ligne 2", "sortie"},
		"traites = Trait\xe9s\n":  {"UTF-8"},
		// Rempli de zéros après une coupure de courant ; UTF-16 sans marque.
		strings.Repeat("\x00", 200): {"alchidocs.ini doit être enregistré en UTF-8."},
		"e\x00n\x00t\x00r\x00=\x00": {"alchidocs.ini doit être enregistré en UTF-8."},
		// 60 caractères au plus de la ligne en cause.
		strings.Repeat("é", 60):                {"« " + strings.Repeat("é", 60) + " » n'est pas"},
		strings.Repeat("é", 30_000):            {"« " + strings.Repeat("é", 60) + " … » n'est pas"},
		strings.Repeat("x", 61) + " = 1":       {"clé inconnue « " + strings.Repeat("x", 60) + " … »."},
		"qualite = " + strings.Repeat("x", 61): {"qualité inconnue « " + strings.Repeat("x", 60) + " … » ("},
	} {
		_, err := Load(writeIni(t, content), "")
		if err == nil {
			t.Errorf("%q : aucune erreur", content)
			continue
		}
		for _, w := range append(wants, "alchidocs.ini") {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%q : %q ne cite pas %q", content, err, w)
			}
		}
	}
}

// Une variable n'est pas remplacée : un dossier nommé « %USERPROFILE% » serait créé, et les
// documents de tous s'y mêleraient. Un nom qui contient « % » reste permis.
func TestLoadIniVariable(t *testing.T) {
	for _, line := range []string{
		`sortie = %USERPROFILE%\Documents\PDF`, `traites = "%TEMP%"`, `erreurs = D:\%nom%\Erreurs`, `entree = %ProgramFiles(x86)%\x`, `suivi = Suivi\%USERNAME%.csv`,
	} {
		_, err := Load(writeIni(t, "\n"+line+"\n"), "")
		if want := "alchidocs.ini, ligne 2 : les variables comme %USERPROFILE% ne sont pas remplacées : écrivez le chemin complet."; err == nil || err.Error() != want {
			t.Errorf("%s : %v", line, err)
		}
	}
	dir := writeIni(t, "sortie = Stats 50% - 60%\ntraites = Stats 50%-60%\nerreurs = 20%/30%\n")
	c, err := Load(dir, "")
	if err != nil || c.Out != filepath.Join(dir, "Stats 50% - 60%") {
		t.Errorf("%+v, %v", c, err)
	}
}

// « Copier en tant que chemin » de Windows entoure le chemin de guillemets.
func TestLoadIniGuillemets(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("chemins de Windows")
	}
	dir := writeIni(t, "sortie = \"D:\\Mes PDF\\Reçus\"\ntraites = \" Faits ici \"\nerreurs = \"\"\nqualite = \"originale\"\n")
	got, err := Load(dir, "")
	want := Default(dir)
	want.Out = `D:\Mes PDF\Reçus`
	want.Done = filepath.Join(dir, "Faits ici")
	want.Quality = imgload.Original
	if err != nil || got != want {
		t.Errorf("Load = %+v, %v ; attendu %+v", got, err, want)
	}
}

func TestLoadIniGuillemetEnTrop(t *testing.T) {
	for _, value := range []string{`"D:\PDF`, `D:\PDF"`, `"`, `""D:\PDF""`, `D:\"PDF`} {
		_, err := Load(writeIni(t, "\n# chemin\nsortie = "+value+"\n"), "")
		want := "alchidocs.ini, ligne 3 : guillemet en trop dans la valeur."
		if err == nil || err.Error() != want {
			t.Errorf("%s : err = %v", value, err)
		}
	}
}

func TestLoadIniSuivi(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("chemins de Windows")
	}
	dir := writeIni(t, "suivi = \"Suivi\\suivi.csv\"\n")
	got, err := Load(dir, "")
	if want := filepath.Join(dir, "Suivi", "suivi.csv"); err != nil || got.Report != want {
		t.Errorf("Load : Report = %q, %v ; attendu %q", got.Report, err, want)
	}
	// Sans la clé, pas de fichier de suivi.
	if r := Default(dir).Report; r != "" {
		t.Errorf("Default : Report = %q", r)
	}
}

// Un « .bat » exécuterait la commande cachée dans un nom de fichier.
func TestLoadIniSuiviPasCSV(t *testing.T) {
	for _, name := range []string{"x.bat", "suivi.csv.cmd", "suivi", "suivi.txt", "suivi.csv.", `"Démarrage/x.bat"`} {
		_, err := Load(writeIni(t, "\nsuivi = "+name+"\n"), "")
		if want := "alchidocs.ini, ligne 2 : le nom du fichier de suivi doit finir par .csv."; err == nil || err.Error() != want {
			t.Errorf("%s : %v", name, err)
		}
	}
	if c, err := Load(writeIni(t, "suivi = Suivi.CSV\n"), ""); err != nil || filepath.Base(c.Report) != "Suivi.CSV" {
		t.Errorf("%+v, %v", c, err)
	}
}

// Le fichier personnel l'emporte clé par clé ; ce qu'il ne dit pas, ou laisse vide,
// vient du fichier du programme, puis des valeurs par défaut. Ses chemins relatifs
// partent eux aussi du dossier du programme.
func TestLoadFichierPersonnel(t *testing.T) {
	dir := writeIni(t, "sortie = Commun\ntraites = Faits\nqualite = originale\nsuivi = s.csv\n")
	user := writeIni(t, "sortie = Perso\ntraites =\n")
	got, err := Load(dir, user)
	want := Default(dir)
	want.Out, want.Done, want.Report = filepath.Join(dir, "Perso"), filepath.Join(dir, "Faits"), filepath.Join(dir, "s.csv")
	want.Quality = imgload.Original
	if err != nil || got != want {
		t.Errorf("Load = %+v, %v ; attendu %+v", got, err, want)
	}
	// Une erreur dans le fichier personnel dit où il est.
	user = writeIni(t, "sorti = x\n")
	if _, err := Load(dir, user); err == nil || !strings.HasPrefix(err.Error(), filepath.Join(user, "alchidocs.ini")+", ligne 1 : ") {
		t.Errorf("erreur %v", err)
	}
}

// Un fichier énorme, ou qui n'en est pas un : un message, sans le lire.
func TestLoadIniEnorme(t *testing.T) {
	const message = "alchidocs.ini est trop gros ou n'est pas un fichier ordinaire."
	limit := writeIni(t, strings.Repeat("#", maxSize))
	if _, err := Load(limit, ""); err != nil {
		t.Errorf("64 Ko : %v", err)
	}
	if _, err := Load(writeIni(t, strings.Repeat("#", maxSize+1)), ""); err == nil || err.Error() != message {
		t.Errorf("64 Ko et un octet : %v", err)
	}
	folder := t.TempDir()
	if err := os.Mkdir(filepath.Join(folder, "alchidocs.ini"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(folder, ""); err == nil || err.Error() != message {
		t.Errorf("dossier : %v", err)
	}
	huge := writeIni(t, "")
	if err := os.Truncate(filepath.Join(huge, "alchidocs.ini"), 64<<20); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := Load(huge, ""); err == nil || err.Error() != message {
		t.Errorf("64 Mo : %v", err)
	}
	if _, err := Load(t.TempDir(), huge); err == nil || err.Error() != filepath.Join(huge, message) {
		t.Errorf("64 Mo, personnel : %v", err)
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Errorf("%d Mo pris : le fichier a été lu", n>>20)
	}
}

// Copié tel quel dans un profil, l'exemple n'annule pas les réglages posés pour tous ; et
// chacune de ses lignes de réglage, sans son « # », est bonne.
func TestExemple(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "alchidocs.exemple.ini"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip(err) // il n'est pas dans l'image Docker
	}
	if err != nil {
		t.Fatal(err)
	}
	dir := writeIni(t, "entree = E\nsortie = S\ntraites = T\nerreurs = R\nqualite = originale\nsuivi = J\\j.csv\n")
	want, err := Load(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Load(dir, writeIni(t, string(data))); err != nil || got != want {
		t.Errorf("Load = %+v, %v ; attendu %+v", got, err, want)
	}
	lines := regexp.MustCompile(`(?m)^# ([a-z]+ = )`)
	if n := len(lines.FindAll(data, -1)); n != 6 {
		t.Errorf("%d réglages dans l'exemple, attendu 6", n)
	}
	got, err := Load(dir, writeIni(t, string(lines.ReplaceAll(data, []byte("$1")))))
	want = Default(dir)
	want.Report = got.Report
	if err != nil || got != want || !filepath.IsAbs(got.Report) {
		t.Errorf("Load = %+v, %v ; attendu %+v", got, err, want)
	}
}
