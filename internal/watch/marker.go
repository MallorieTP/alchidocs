package watch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"alchidocs/internal/plainfile"
	"alchidocs/internal/run"
)

// Les fichiers de la surveillance dans le dossier d'entrée. Comme alchidocs.ini, ils sont au
// programme : ce ne sont jamais des documents, et le point initial les fait ignorer par le
// moteur.
const (
	legacyMarker = ".toutenpdf-surveillance"
	legacyStop   = ".toutenpdf-arret"
	markerName   = ".alchidocs-surveillance" // une surveillance est en cours
	stopName     = ".alchidocs-arret"        // on lui demande de s'arrêter ; un fichier ordinaire
)

const (
	dateFormat      = "2006-01-02 15:04:05"
	pendingRecovery = "reprise"

	// Une marque sans signe de vie depuis staleAfter est celle d'un programme
	// arrêté brutalement. beatEvery est l'écart entre deux signes de vie.
	staleAfter = 5 * time.Minute
	beatEvery  = 10 * time.Second
)

// errTaken : la marque est maintenant celle d'une autre surveillance.
var errTaken = errors.New("Une autre surveillance a pris la suite sur ce dossier.")

// marker est la marque d'une surveillance : une ligne « machine;processus;début »,
// et une date de modification rafraîchie tant que le programme vit.
type marker struct {
	path, identity string
}

// getpid est remplacé par les tests.
var getpid = os.Getpid

// claim pose la marque dans dir. S'il y en a déjà une, encore fraîche, c'est un
// refus ; abandonnée, elle est remplacée, et old dit à qui elle était. Une marque au nom
// de cette machine et à notre numéro de processus est celle d'un mort : dans un
// conteneur relancé, l'un et l'autre ne changent pas.
func claim(dir string, now time.Time) (m marker, old string, err error) {
	host, err := os.Hostname()
	if err != nil {
		host = "machine inconnue"
	}
	mine := fmt.Sprintf("%s;%d;", host, getpid())
	m = marker{
		path:     filepath.Join(dir, markerName),
		identity: mine + now.Format(dateFormat),
	}
	// L'ancienne version ne regarde que son propre nom de fichier.
	legacy := filepath.Join(dir, legacyMarker)
	info, legacyErr := plainfile.Lstat(legacy)
	switch {
	case legacyErr == nil:
		text, _ := readMarker(legacy)
		if !stale(info, now) {
			return m, "", fmt.Errorf("Une surveillance est déjà en cours sur ce dossier (%s).", owner(text))
		}
		old = owner(text)
	case !errors.Is(legacyErr, fs.ErrNotExist):
		return m, "", fmt.Errorf("Impossible de vérifier l'ancienne marque %s dans le dossier à surveiller.", legacyMarker)
	}
	for range 3 { // la marque peut disparaître ou apparaître entre deux gestes
		if err = m.create(now); err == nil {
			// L'ancienne marque a pu être renouvelée pendant la prise.
			current, checkErr := plainfile.Lstat(legacy)
			switch {
			case errors.Is(checkErr, fs.ErrNotExist):
			case checkErr == nil && legacyErr == nil && os.SameFile(info, current) && stale(current, now):
				os.Remove(legacy)
			default:
				m.release()
				return m, "", fmt.Errorf("L'ancienne marque %s a changé ou ne peut pas être vérifiée. Vérifiez la surveillance avant de recommencer.", legacyMarker)
			}
			return m, old, nil
		}
		info, statErr := plainfile.Lstat(m.path)
		if errors.Is(statErr, plainfile.ErrSpecial) { // sous Windows, l'erreur de create n'est alors pas fs.ErrExist
			return m, "", fmt.Errorf("Le nom %s est pris par un dossier, un lien ou un fichier spécial dans le dossier à surveiller : retirez-le, puis recommencez.", markerName)
		}
		if !errors.Is(err, fs.ErrExist) {
			break
		}
		if statErr != nil {
			continue
		}
		text, _ := readMarker(m.path)
		if strings.HasSuffix(text, ";"+pendingRecovery+"\n") {
			old = pendingRecovery
		} else if !stale(info, now) && !strings.HasPrefix(text, mine) {
			return m, "", fmt.Errorf("Une surveillance est déjà en cours sur ce dossier (%s).", owner(text))
		} else {
			old = owner(text)
		}
		os.Remove(m.path)
	}
	return m, "", fmt.Errorf("Impossible d'écrire dans le dossier à surveiller : %s", dir)
}

// stale dit si une marque est abandonnée. Datée dans le futur, elle bloquerait jusqu'à
// cette date : elle l'est aussi, à la même tolérance près.
func stale(info fs.FileInfo, now time.Time) bool {
	return now.Sub(info.ModTime()).Abs() >= staleAfter
}

// create écrit la marque ; elle échoue avec fs.ErrExist s'il y en a déjà une.
func (m marker) create(now time.Time) error {
	f, err := os.OpenFile(m.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(m.identity + "\n")
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(m.path)
		return err
	}
	hide(m.path)
	setTime(m.path, now)
	return nil
}

// owner rend « machine, depuis date » à partir du texte d'une marque.
func owner(text string) string {
	fields := strings.Split(strings.TrimSpace(text), ";")
	if len(fields) != 3 {
		return "machine inconnue"
	}
	return run.Visible(fields[0] + ", depuis " + fields[2])
}

// readMarker lit une marque sans jamais dépasser son poids normal : n'importe qui a pu
// poser ce fichier. Énorme, lien ou fichier spécial, elle a un texte vide : c'est celle
// d'un autre.
func readMarker(path string) (string, error) {
	const most = 512
	text, err := plainfile.Read(path, most)
	if errors.Is(err, plainfile.ErrTooBig) || errors.Is(err, plainfile.ErrSpecial) {
		return "", nil
	}
	return string(text), err
}

// mine dit si la marque est la nôtre. L'erreur dit qu'on n'a pas pu la lire.
func (m marker) mine() (bool, error) {
	text, err := readMarker(m.path)
	return strings.TrimSpace(text) == m.identity, err
}

// Les tests les remplacent.
var (
	setTime = setFileTime
	rewrite = rewriteFile
)

// rewriteFile réécrit le même texte par-dessus lui-même, sans vider le fichier : une
// autre machine ne le voit jamais vide.
func rewriteFile(path, text string) error {
	f, err := plainfile.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// refresh donne signe de vie, en changeant la date de la marque ou, si le partage le
// refuse, en la réécrivant. Une marque effacée est reposée. errTaken : elle est à une
// autre surveillance ; toute autre erreur peut passer (partage coupé).
func (m marker) refresh(now time.Time) error {
	switch mine, err := m.mine(); {
	case errors.Is(err, fs.ErrNotExist):
		return m.create(now)
	case err != nil:
		return err
	case !mine:
		return errTaken
	}
	if setTime(m.path, now) == nil {
		return nil
	}
	return rewrite(m.path, m.identity+"\n")
}

// pause laisse la marque d'un arrêt à reprendre sans retenir le dossier cinq minutes ;
// noted dit qu'une note attend dans « Erreurs ».
// La marge permet aux disques qui arrondissent les dates de les arrondir vers le haut.
func (m marker) pause(now time.Time, noted bool) error {
	mine, err := m.mine()
	if noted {
		m.identity += ";" + pendingRecovery
	}
	if errors.Is(err, fs.ErrNotExist) {
		return m.create(now.Add(-staleAfter - beatEvery))
	}
	if err != nil {
		return err
	}
	if !mine {
		return errTaken
	}
	if err := rewrite(m.path, m.identity+"\n"); err != nil {
		return err
	}
	err = setTime(m.path, now.Add(-staleAfter-beatEvery))
	if err != nil && !noted { // une marque récente ferait refuser un redémarrage immédiat
		return m.release()
	}
	return err
}

// release retire la marque, si elle est toujours la nôtre.
func (m marker) release() error {
	mine, err := m.mine()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case !mine:
		return nil
	}
	return os.Remove(m.path)
}

// Stop demande à la surveillance du dossier de s'arrêter, sans l'attendre.
func Stop(dir string) error { return stop(dir, time.Now()) }

func stop(dir string, now time.Time) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("Dossier introuvable : %s", dir)
	}
	path := filepath.Join(dir, markerName)
	requestName := stopName
	info, err := plainfile.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		path = filepath.Join(dir, legacyMarker)
		requestName = legacyStop
		info, err = plainfile.Lstat(path)
	}
	if err != nil {
		return fmt.Errorf("Aucune surveillance n'est en cours sur ce dossier : %s", dir)
	}
	if stale(info, now) {
		text, _ := readMarker(path)
		return fmt.Errorf("La surveillance de ce dossier ne répond plus (%s) : rien à arrêter.", owner(text))
	}
	request := filepath.Join(dir, requestName)
	f, err := os.OpenFile(request, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	switch _, statErr := plainfile.Lstat(request); {
	case err == nil:
	case errors.Is(statErr, plainfile.ErrSpecial):
		return fmt.Errorf("Le nom %s est pris par un dossier, un lien ou un fichier spécial dans le dossier surveillé : retirez-le, puis recommencez.", requestName)
	case errors.Is(err, fs.ErrExist):
		// Déjà demandé. La date change : une vieille demande que la surveillance n'a pas
		// pu retirer à son départ, et qu'elle ignore, redevient une demande.
		if err := setTime(request, now); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("Une demande d'arrêt est déjà dans le dossier surveillé et ne peut pas être renouvelée. Si la surveillance ne s'arrête pas, retirez le fichier %s, puis recommencez.", requestName)
		}
		return nil
	default:
		return fmt.Errorf("Impossible d'écrire dans le dossier surveillé : %s", dir)
	}
	return f.Close()
}
