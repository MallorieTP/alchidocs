// Package config lit alchidocs.ini, le fichier de réglages du double-clic, à deux
// endroits : à côté de l'exécutable (réglages donnés par celui qui a installé), jamais
// écrit, puis dans le profil de la personne, où vont les dossiers qu'elle choisit.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"alchidocs/internal/imgload"
	"alchidocs/internal/plainfile"
)

const (
	fileName   = "alchidocs.ini"
	legacyName = "toutenpdf.ini"
	bom        = "\ufeff"
	maxSize    = 64 << 10
)

// variable reconnaît « %NOM% » ; « 50% - 60% » et « 50%-60% » n'en sont pas.
var variable = regexp.MustCompile(`%[\pL_][^%\s/\\]*%`)

type Config struct {
	OCR                   bool
	In, Out, Done, Errors string
	Report                string // fichier de suivi ; vide par défaut
	Quality               imgload.Quality
}

func defaults(base string) Config {
	return Config{
		In:      resolve(base, "."),
		Out:     resolve(base, "PDF"),
		Done:    resolve(base, "Traités"),
		Errors:  resolve(base, "Erreurs"),
		Quality: imgload.Light,
	}
}

// Load rend les réglages par défaut, complétés par exeDir\alchidocs.ini, puis par
// userDir\alchidocs.ini : la valeur que donne ce dernier l'emporte. L'un et l'autre
// peuvent manquer. Les chemins relatifs partent de l'entrée par défaut.
func Load(exeDir, userDir string) (Config, error) {
	return LoadForPreview(exeDir, userDir, false)
}

// LoadForPreview crée l'entrée par défaut du paquet uniquement si l'aperçu
// doit lire ce dossier. Une entrée personnalisée reste à la charge de l'utilisateur.
func LoadForPreview(exeDir, userDir string, prepare bool) (Config, error) {
	packaged := Packaged()
	base, err := documentDir(exeDir, packaged)
	if err != nil {
		return Config{}, err
	}
	c, err := loadFiles(exeDir, userDir, base)
	if err == nil && prepare && packaged && c.In == base {
		err = os.MkdirAll(base, 0o700)
	}
	return c, err
}

func loadFiles(exeDir, userDir, base string) (Config, error) {
	c := defaults(base)
	for _, f := range []iniFile{exeFile(exeDir), userFile(userDir)} {
		data, err := f.load()
		if err == nil {
			_, err = f.parse(base, data, &c)
		}
		if err != nil {
			return c, err
		}
	}
	return c, nil
}

// iniFile est l'un des deux fichiers ; name le désigne dans les messages.
type iniFile struct{ path, name, legacy string }

func exeFile(exeDir string) iniFile {
	return iniFile{filepath.Join(exeDir, fileName), fileName, filepath.Join(exeDir, legacyName)}
}

// userFile est nommé par son chemin : personne ne le cherche dans un profil. Vide si
// le profil est inconnu.
func userFile(userDir string) iniFile {
	if userDir == "" {
		return iniFile{}
	}
	path := filepath.Join(userDir, fileName)
	legacy := filepath.Join(filepath.Dir(filepath.Clean(userDir)), "ToutEnPDF", legacyName)
	return iniFile{path, path, legacy}
}

// load rend le contenu du fichier, vide s'il manque.
// Seule l'absence du nouveau fichier autorise le repli. Le nom du diagnostic
// suit le fichier lu, mais la destination de Save ne change jamais.
func (f *iniFile) load() ([]byte, error) {
	if f.path == "" {
		return nil, nil
	}
	data, err := plainfile.Read(f.path, maxSize)
	if errors.Is(err, fs.ErrNotExist) {
		data, err = plainfile.Read(f.legacy, maxSize)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if f.name == fileName {
			f.name = legacyName
		} else {
			f.name = f.legacy
		}
	}
	switch {
	case err == nil:
		return data, nil
	case errors.Is(err, plainfile.ErrTooBig), errors.Is(err, plainfile.ErrSpecial):
		return nil, fmt.Errorf("%s est trop gros ou n'est pas un fichier ordinaire.", f.name)
	}
	return nil, fmt.Errorf("Impossible de lire %s.", f.name)
}

// parse applique à c les lignes du fichier. Une valeur vide ne change rien. at
// donne, pour chaque clé, l'indice de la ligne qui compte : la dernière qui a une
// valeur, sinon la dernière.
func (f iniFile) parse(exeDir string, data []byte, c *Config) (at map[string]int, err error) {
	// Sinon « Traités » deviendrait un dossier au nom abîmé. Des caractères nuls :
	// UTF-16 sans marque, ou fichier vidé par une coupure de courant.
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("%s doit être enregistré en UTF-8.", f.name)
	}

	folders := map[string]*string{"entree": &c.In, "sortie": &c.Out, "traites": &c.Done, "erreurs": &c.Errors, "suivi": &c.Report}
	at = map[string]int{}
	filled := map[string]bool{}
	for i, line := range strings.Split(strings.TrimPrefix(string(data), bom), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		bad := func(format string, args ...any) (map[string]int, error) {
			return nil, fmt.Errorf("%s, ligne %d : %s", f.name, i+1, fmt.Sprintf(format, args...))
		}
		// « Copier en tant que chemin » de Windows ajoute des guillemets.
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = strings.TrimSpace(value[1 : len(value)-1])
		}
		if value != "" || !filled[key] {
			at[key], filled[key] = i, value != ""
		}
		folder := folders[key]
		switch {
		case !ok:
			return bad("« %s » n'est pas de la forme clé = valeur.", short(line))
		case folder == nil && key != "qualite" && key != "ocr":
			return bad("clé inconnue « %s ».", short(key))
		case strings.Contains(value, `"`):
			return bad("guillemet en trop dans la valeur.")
		case value == "":
		case folder != nil && variable.MatchString(value):
			return bad("les variables comme %%USERPROFILE%% ne sont pas remplacées : écrivez le chemin complet.")
		// Garder le séparateur final du suivi : il désigne un dossier, à refuser.
		case key == "suivi" && os.IsPathSeparator(value[len(value)-1]):
			*folder = resolve(exeDir, value) + string(filepath.Separator)
		// Un « .bat » exécuterait la commande cachée dans un nom de fichier.
		case key == "suivi" && !strings.EqualFold(filepath.Ext(value), ".csv"):
			return bad("le nom du fichier de suivi doit finir par .csv.")
		case folder != nil:
			*folder = resolve(exeDir, value)
		case key == "ocr":
			if value != "oui" && value != "non" {
				return bad("le réglage ocr attend oui ou non.")
			}
			c.OCR = value == "oui"
		case value == "allegee":
			c.Quality = imgload.Light
		case value == "originale":
			c.Quality = imgload.Original
		default:
			return bad("qualité inconnue « %s » (allegee ou originale).", short(value))
		}
	}
	return at, nil
}

// short coupe un texte trop long pour être cité en entier dans un message.
func short(text string) string {
	const most = 60
	if r := []rune(text); len(r) > most {
		return string(r[:most]) + " …"
	}
	return text
}

// resolve fait partir un chemin relatif de l'entrée par défaut.
func resolve(exeDir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(exeDir, path)
}
