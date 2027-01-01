//go:build !windows && !linux

package mcpsrv

import "errors"

// confine : rien ici n'empêche un dossier remplacé par un lien de faire sortir des racines.
func confine([]string) error {
	return errors.New("Le serveur MCP fonctionne seulement sous Windows et Linux.")
}
