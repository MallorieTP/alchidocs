// Package linktest crée, pour les essais seulement, des liens vers des fichiers. Le
// programme ne l'emploie jamais.
package linktest

import (
	"os"
	"testing"
)

// Symlink fait de link un lien vers target, un fichier ou rien. L'essai est sauté si le
// système refuse. Pour un dossier, employer une jonction sous Windows.
func Symlink(t testing.TB, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err != nil && os.Getenv("GITHUB_ACTIONS") == "true" {
		t.Fatal(err) // là-bas, les essais ont le droit de créer de vrais liens
	}
	if err != nil && withoutRight(target, link) != nil {
		t.Skip(err)
	}
}
