//go:build windows || linux

package mcpsrv

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"testing"
)

// nthLook appelle change à la n-ième fois qu'on lui demande s'il est annulé.
type nthLook struct {
	context.Context
	n      *int
	change func()
}

func (c nthLook) Err() error {
	if *c.n--; *c.n == 0 {
		c.change()
	}
	return nil
}

// widths rend les tailles des images écrites en clair dans un PDF.
func widths(t *testing.T, pdf string) []string {
	t.Helper()
	data, err := os.ReadFile(pdf)
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`/(?:Width|Height) ?\d+`).FindAllString(string(data), -1)
}

// mark ajoute son nom à la fin d'une image, sans la changer à l'écran : deux copies du même
// fichier d'essai restent reconnaissables.
func mark(t *testing.T, path string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(filepath.Base(path))
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
}

// contents rend chaque chemin sous root avec l'empreinte de son contenu.
func contents(t *testing.T, root string) map[string]string {
	t.Helper()
	all := map[string]string{}
	for _, path := range tree(t, root) {
		if info, err := os.Lstat(path); err != nil {
			t.Fatal(err)
		} else if !info.Mode().IsRegular() {
			all[path] = "dossier ou lien"
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		all[path] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	return all
}

// La racine, ou un de ses dossiers, remplacée par une jonction à chaque moment de l'appel,
// après le dernier contrôle des chemins compris : aucune image de l'extérieur ne se retrouve
// dans un PDF, rien n'est créé, modifié ni déplacé dehors, et aucun original n'est perdu.
// Windows retient le dossier ; Linux le laisse partir, mais enferme le serveur (confine).
func TestDossierEchangePendantLaConversion(t *testing.T) {
	folders := []string{"entree", "PDF", "Faits", "Erreurs", "Suivi"}
	for _, swapped := range append([]string{"."}, folders...) {
		ran, held := 0, 0
		for n := 1; n <= 8; n++ {
			t.Run(fmt.Sprintf("%s/%d", swapped, n), func(t *testing.T) {
				ran++
				base := t.TempDir()
				root, secret := filepath.Join(base, "Scans"), filepath.Join(base, "Secret")
				for _, d := range folders {
					for _, top := range []string{root, secret} {
						if err := os.MkdirAll(filepath.Join(top, d), 0o755); err != nil {
							t.Fatal(err)
						}
					}
				}
				for _, name := range []string{"a.jpg", "b.jpg"} {
					put(t, "petit.jpg", filepath.Join(root, "entree", name))
					put(t, "tourne.jpg", filepath.Join(secret, "entree", name))
					mark(t, filepath.Join(root, "entree", name))
				}
				put(t, "casse.jpg", filepath.Join(root, "entree", "c.jpg"))
				put(t, "casse.jpg", filepath.Join(secret, "entree", "c.jpg"))
				// L'image est réencodée : sa taille en points la trahit, pas ses octets.
				if _, _, err := (allowed{secret}).convertFolder(context.Background(), nil, folderInput{In: filepath.Join(secret, "entree"), options: options{Out: filepath.Join(secret, "temoin")}}); err != nil {
					t.Fatal(err)
				}
				hidden := widths(t, filepath.Join(secret, "temoin", "a.pdf"))
				if len(hidden) == 0 {
					t.Fatal("témoin sans image")
				}

				dir, away := filepath.Join(root, swapped), filepath.Join(base, "ailleurs")
				// Témoin : avant l'appel, rien n'empêche ce renommage.
				if err := errors.Join(os.Rename(dir, away), os.Rename(away, dir)); err != nil {
					t.Fatal(err)
				}
				before, originals, reached, done := contents(t, secret), contents(t, filepath.Join(root, "entree")), false, false
				res, err := convertWhile(t, root, n, options{
					Out: filepath.Join(root, "PDF"), Done: filepath.Join(root, "Faits"), Errors: filepath.Join(root, "Erreurs"), Report: filepath.Join(root, "Suivi", "s.csv"),
				}, func() {
					reached = true
					err := os.Rename(dir, away)
					if err == nil {
						done = true
						redirect(t, filepath.Join(secret, swapped), dir)
					} else if !heldBySystem(err) {
						t.Errorf("renommage refusé pour une autre raison : %v", err)
					}
				})
				switch {
				case !reached:
					t.Fatal("moment jamais atteint : l'essai ne prouve rien")
				case !done && runtime.GOOS == "linux":
					t.Fatal("dossier pas remplacé : l'essai ne prouve rien")
				case done && err == nil && runtime.GOOS == "windows":
					t.Error("dossier remplacé sans que l'appel soit refusé")
				case !done && (err != nil || len(res.Made) != 2):
					t.Errorf("dossier retenu, mais résultat %+v, %v", res, err)
				case !done:
					held++
				}
				if after := contents(t, secret); !maps.Equal(after, before) {
					t.Errorf("dehors modifié : avant %v, après %v", before, after)
				}
				left := map[string]int{}
				for _, top := range []string{root, away} {
					if _, err := os.Lstat(top); err != nil {
						continue
					}
					for p, sum := range contents(t, top) {
						left[sum]++
						if filepath.Ext(p) == ".pdf" && slices.Equal(widths(t, p), hidden) {
							t.Errorf("image du dehors dans %s", p)
						}
					}
				}
				for p, sum := range originals {
					if filepath.Ext(p) == ".jpg" && left[sum] != 1 { // pas le dossier lui-même
						t.Errorf("original présent %d fois : %s", left[sum], p)
					}
				}
			})
		}
		if ran == 8 && held == 0 && runtime.GOOS == "windows" { // avec -run, certains moments seulement
			t.Errorf("%s : jamais retenu par Windows", swapped)
		}
		t.Logf("%s : retenu %d fois sur %d", swapped, held, ran)
	}
}
