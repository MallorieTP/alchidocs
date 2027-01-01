package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Save écrit les quatre dossiers et le choix OCR de c dans le fichier personnel, celui de userDir, créé
// au besoin ; les autres réglages de c ne sont pas regardés. Si c.In est vide, l'entrée
// n'est pas écrite. Un dossier placé dans l'entrée par défaut est écrit en chemin
// relatif : l'ensemble peut être déplacé. Seules les lignes des dossiers et du choix OCR qui ne sont
// plus ceux que rend Load sont réécrites, les clés absentes sont ajoutées à la fin ;
// sans changement, rien n'est écrit ni créé (changed est faux).
func Save(exeDir, userDir string, c Config) (changed bool, err error) {
	base, err := documentDir(exeDir, Packaged())
	if err != nil {
		return false, err
	}
	given, err := loadFiles(exeDir, "", base) // sans le fichier personnel
	if err != nil {
		return false, err
	}
	user := userFile(userDir)
	data, err := user.load()
	if err != nil {
		return false, err
	}
	old := given
	at, err := user.parse(base, data, &old)
	if err != nil {
		return false, err
	}

	if c.In == "" {
		c.In = old.In
	}

	text, hasBOM := strings.CutPrefix(string(data), bom)
	eol := "\r\n"
	if strings.Contains(text, "\n") && !strings.Contains(text, "\r\n") {
		eol = "\n"
	}
	lines := strings.Split(text, "\n")
	var missing strings.Builder
	choice := map[bool]string{true: "oui", false: "non"}
	for _, f := range []struct{ key, before, after string }{
		{"entree", old.In, c.In},
		{"sortie", old.Out, c.Out},
		{"traites", old.Done, c.Done},
		{"erreurs", old.Errors, c.Errors},
		{"ocr", choice[old.OCR], choice[c.OCR]},
	} {
		if strings.EqualFold(f.before, f.after) {
			continue
		}
		changed = true
		value := f.after
		if f.key != "ocr" {
			value = relative(base, value)
		}
		line := f.key + " = " + value
		i, found := at[f.key]
		switch {
		case !found:
			missing.WriteString(line + eol)
		case strings.HasSuffix(lines[i], "\r"):
			lines[i] = line + "\r"
		default:
			lines[i] = line
		}
	}
	if !changed {
		return false, nil
	}
	text = strings.Join(lines, "\n")
	if missing.Len() > 0 && text != "" && !strings.HasSuffix(text, "\n") {
		text += eol
	}
	text += missing.String()
	if hasBOM {
		text = bom + text
	}

	// Un nom que le fichier ne sait pas dire (espace insécable à la fin…) ferait
	// travailler le prochain lancement ailleurs : mieux vaut ne rien écrire.
	user.name = user.path // Le texte à écrire concerne toujours le nouveau fichier.
	again := given
	if _, err := user.parse(base, []byte(text), &again); err != nil {
		return false, err
	}
	if again.OCR != c.OCR || !slices.EqualFunc([]string{again.In, again.Out, again.Done, again.Errors},
		[]string{c.In, c.Out, c.Done, c.Errors}, strings.EqualFold) {
		return false, fmt.Errorf("Un nom de dossier ne peut pas être écrit dans %s.", fileName)
	}
	if userDir == "" {
		return false, errors.New("Le dossier du profil est inconnu.")
	}
	if err := os.MkdirAll(userDir, 0o700); err != nil {
		return false, err
	}
	if err := replace(user.path, text); err != nil {
		return false, err
	}
	return true, nil
}

// replace écrit le fichier de réglages sous un nom temporaire, puis le met à la
// place de l'ancien. C'est le seul endroit où le programme remplace un fichier :
// celui-là est à lui, ce n'est jamais un document de l'utilisateur.
func replace(path, text string) (err error) {
	// Le point initial le fait ignorer s'il restait dans un dossier à convertir.
	f, err := os.CreateTemp(filepath.Dir(path), ".alchidocs-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// relative rend path tel qu'il s'écrit dans le fichier : l'inverse de resolve.
func relative(exeDir, path string) string {
	// filepath.Rel boucle sans fin entre \\serveur\partage et \\serveur\partage\.
	bare := func(p string) string { return strings.TrimRight(filepath.Clean(p), string(filepath.Separator)) }
	if strings.EqualFold(bare(exeDir), bare(path)) {
		return "."
	}
	if rel, err := filepath.Rel(exeDir, path); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return path
}
