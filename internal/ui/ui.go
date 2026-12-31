// Package ui parle à la personne qui a double-cliqué sur l'exécutable.
package ui

import "fmt"

// progressText est la ligne d'avancement.
func progressText(done, total int) string {
	return fmt.Sprintf("Conversion en cours… %d sur %d", done, total)
}
