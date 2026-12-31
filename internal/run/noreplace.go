package run

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// Déplacement sans remplacement quand le système n'offre pas de renommage exclusif
// (hors de Windows, certains partages réseau). Ce fichier est compilé partout pour
// être essayé partout.

// Les tests les remplacent.
var (
	link   = os.Link
	unlink = os.Remove
)

// errNoSafeMove indique que le système ne fournit aucune primitive sûre de
// déplacement sans écrasement. Aucun repli par écrasement n’est permis.
var errNoSafeMove = errors.New("déplacement sans écrasement indisponible")

// moveResidual signifie que Link a réussi mais que le retrait de src n’a pas
// été confirmé. Les deux noms doivent être inspectés manuellement; aucun
// effacement ni nouvelle tentative automatique de déplacement n'est permis.
// Ne pas exposer l'erreur système par Unwrap (elle pourrait déclencher un repli).
var errMoveResidual = errors.New("déplacement incomplet : vérification manuelle nécessaire")

type moveResidual struct{ src, dst string }

func (e *moveResidual) Error() string {
	return fmt.Sprintf("%s ; noms à vérifier, non nettoyés : %q et %q", errMoveResidual, e.src, e.dst)
}
func (e *moveResidual) Unwrap() error { return errMoveResidual }

// moveByLink donne à src un second nom, dst, puis retire le premier. Link échoue
// avec fs.ErrExist si dst existe.
func moveByLink(src, dst string) error {
	err := link(src, dst)
	switch {
	case errors.Is(err, fs.ErrExist), errors.Is(err, syscall.EXDEV):
		return err
	case err != nil: // aucune primitive sûre disponible
		return fmt.Errorf("%w : %w", errNoSafeMove, err)
	}
	a, errA := os.Lstat(src)
	b, errB := os.Lstat(dst)
	if errA == nil && errB == nil && os.SameFile(a, b) && unlink(src) == nil {
		return nil
	}
	// Après une erreur, le retrait peut avoir eu lieu ou non. Ne pas supprimer
	// un nom (même après une vérification d’identité) ni annoncer une réussite.
	return &moveResidual{src: src, dst: dst}
}
