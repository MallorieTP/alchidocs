package run

// Déplacements : aucun fichier existant n'est jamais écrasé, aucun original
// n'est retiré avant d'être à l'abri à l'arrivée.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"alchidocs/internal/plainfile"
)

// tempPattern nomme les fichiers en cours d'écriture. Le point initial les fait
// ignorer s'ils restent dans un dossier à convertir.
const tempPattern = ".alchidocs-*.tmp"

// rename déplace sans jamais remplacer ; les tests la remplacent pour simuler un
// autre disque.
var rename = moveNoReplace

// probe essaie, sans toucher à l'original, s'il pourra être rangé ; les tests la
// remplacent.
var probe = probeMove

// remove retire un original copié ; les tests la remplacent.
var remove = os.Remove

// verify relit une copie ; les tests la remplacent.
var verify = sameHash

// verifySource permet de simuler une erreur de relecture de l'original.
var verifySource = sameHash

// Les essais par nom simulent un partage sans retrait par descripteur.
var openSource = openForCopy

func openByName(path string) (*os.File, bool, error) {
	f, err := plainfile.Open(path)
	return f, false, err
}

// putFree appelle put sur le premier des noms name(0), name(1)… libre dans dir.
// put doit échouer avec fs.ErrExist, sans rien toucher, si le nom est pris.
func putFree(dir string, name func(int) string, put func(dst string) error) (string, error) {
	for i := 0; ; i++ {
		dst := filepath.Join(dir, name(i))
		// Un dossier de ce nom ne donne pas toujours fs.ErrExist : on regarde avant.
		if _, err := os.Lstat(dst); err == nil {
			continue
		}
		if err := put(dst); !errors.Is(err, fs.ErrExist) || errors.Is(err, errLeft) {
			return dst, err
		}
	}
}

// publish donne au PDF temporaire le premier nom libre : « nom.pdf »,
// « nom (2).pdf »…, le nom étant raccourci s'il devient trop long pour le système.
func publish(tmp, dir, name string) (string, error) {
	return putFree(dir, func(i int) string {
		if i == 0 {
			return name + ".pdf"
		}
		return fitName(name, fmt.Sprintf(" (%d).pdf", i+1))
	}, func(dst string) error { return rename(tmp, dst) })
}

// moveInto range un original dans dir. Nom déjà pris : la date et l'heure sont
// ajoutées au nom, raccourci s'il devient trop long pour le système.
func moveInto(src, dir string, before fs.FileInfo) error {
	base := filepath.Base(src)
	ext := filepath.Ext(base)
	if nameSize(ext) > maxName/2 { // un point au milieu d'une phrase, pas une extension
		ext = ""
	}
	stem, date := strings.TrimSuffix(base, ext), time.Now().Format("2006-01-02 15h04m05")
	_, err := putFree(dir, func(i int) string {
		switch i {
		case 0:
			return base
		case 1:
			return fitName(stem, fmt.Sprintf(" (%s)%s", date, ext))
		}
		return fitName(stem, fmt.Sprintf(" (%s) (%d)%s", date, i, ext))
	}, func(dst string) error {
		if before != nil && changed(src, before) {
			return errChanged
		}
		err := rename(src, dst)
		if err == nil || errors.Is(err, fs.ErrExist) || errors.Is(err, errNoSafeMove) || errors.Is(err, errMoveResidual) {
			return err
		}
		if err := probe(src); err != nil {
			return err // il ne pourrait pas être retiré : ne pas le copier pour rien
		}
		// Autre disque (ou renommage refusé) : copier, vérifier, puis retirer.
		return copyThenRemove(src, dst, before)
	})
	return err
}

// maxName est la longueur du plus long nom de fichier, telle que nameSize la compte.
const maxName = 255

// nameSize compte comme le système : en unités UTF-16 sous Windows, en octets ailleurs.
func nameSize(name string) int {
	if runtime.GOOS == "windows" {
		return len(utf16.Encode([]rune(name)))
	}
	return len(name)
}

// fitName rend stem suivi de end, stem perdant ses derniers caractères au besoin.
func fitName(stem, end string) string {
	for short := stem; short != ""; {
		if name := short + end; nameSize(name) <= maxName {
			return name
		}
		_, last := utf8.DecodeLastRuneInString(short)
		short = short[:len(short)-last]
	}
	return stem + end
}

// errChanged signale un remplacement avant la copie.
var errChanged = errors.New(changing)

// Recommencer laisserait un temporaire de plus.
var errLeft = errors.New("fichier temporaire impossible à retirer")

func cleanupTemp(path string, cause error) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) { // déjà parti : rien ne reste
		return errors.Join(cause, errLeft, err)
	}
	return cause
}

// copyThenRemove copie src vers dst, qui ne doit pas exister, relit la copie et
// ne retire src qu'ensuite. La copie porte un nom temporaire jusqu'à ce qu'elle
// soit vérifiée : un arrêt brutal ne laisse pas un fichier tronqué sous le nom
// de l'original. Après publication de la copie, aucun nettoyage par nom
// ni nouvelle tentative n'est effectué si l'état du déplacement est incertain.
func copyThenRemove(src, dst string, before fs.FileInfo) (err error) {
	// Relevé par le chemin, comme celui d'avant le retrait : un partage peut donner une
	// date un peu différente pour un fichier ouvert, et l'original paraîtrait changé à
	// chaque fois. Relevé avant l'ouverture : tout ce qui suit se verra.
	info, err := plainfile.Lstat(src)
	if err != nil {
		return err
	}
	if !os.SameFile(info, info) { // fixe l'identité avant l'ouverture sous Windows
		return errChanged
	}
	in, locked, err := openSource(src)
	if err != nil {
		return err
	}
	defer in.Close()
	original, err := in.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, original) || before != nil && (!sameState(info, before) || !os.SameFile(before, original)) {
		return errChanged
	}

	out, err := os.CreateTemp(filepath.Dir(dst), tempPattern)
	if err != nil {
		return err
	}
	copied := out.Name()
	keep := false
	defer func() {
		out.Close()
		if err != nil && !keep {
			err = cleanupTemp(copied, err)
		}
	}()

	h := sha256.New()
	if _, err = io.Copy(out, io.TeeReader(in, h)); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	digest := h.Sum(nil)
	if err = verify(copied, digest); err != nil {
		return err
	}
	markZone(copied, zoneOf(src))                   // d'abord : cela change la date, et la lecture seule l'empêcherait
	os.Chtimes(copied, time.Time{}, info.ModTime()) // garder la date de la photo, si possible
	zone := zoneOf(copied)
	if err = rename(copied, dst); errors.Is(err, errMoveResidual) {
		keep = true // les deux noms résiduels sont à examiner, aucun nettoyage
		return err
	} else if err != nil {
		return err
	}
	keep = true // Ne plus rien effacer en cas de doute.
	residual := &moveResidual{src: src, dst: dst}
	// Le renommage peut changer l'identité sur certains disques.
	// La marque « venu d'Internet » perdue trahit un autre fichier de même contenu.
	if sameHash(dst, digest) != nil || zoneOf(dst) != zone {
		return residual
	}
	keepAttributes(dst, info)
	published, err := plainfile.Lstat(dst)
	if err != nil || !os.SameFile(published, published) { // fixe l'identité sous Windows
		return residual
	}
	if locked {
		if _, err := in.Seek(0, io.SeekStart); err != nil || checkHash(in, digest) != nil {
			return residual
		}
	} else if in.Close() != nil || verifySource(src, digest) != nil {
		return residual
	}
	// La copie peut changer pendant la lecture de l'original, même à taille et date égales.
	if sameHash(dst, digest) != nil {
		return residual
	}
	// Contrôler les deux noms au plus près du retrait.
	if changed(dst, published) || changed(src, info) {
		return residual
	}
	if locked {
		err := removeOpen(in, original.Mode().Perm()&0o200 == 0)
		if err == nil {
			if in.Close() != nil {
				return residual
			}
			return nil
		}
		// Seul un refus explicite de la primitive permet le repli par nom.
		if !errors.Is(err, errors.ErrUnsupported) || in.Close() != nil ||
			verifySource(src, digest) != nil || sameHash(dst, digest) != nil ||
			changed(dst, published) || changed(src, info) {
			return residual
		}
	}
	if remove(src) != nil {
		return residual
	}
	return nil
}

// sameHash relit le fichier et compare son empreinte.
func sameHash(path string, want []byte) error {
	f, err := plainfile.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(checkHash(f, want), f.Close())
}

func checkHash(f *os.File, want []byte) error {
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if !bytes.Equal(h.Sum(nil), want) {
		return errors.New("copie différente de l'original")
	}
	return nil
}
