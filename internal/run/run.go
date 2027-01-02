// Package run fait l'opération complète : lister les fichiers, les regrouper par
// nom, fabriquer les PDF, puis ranger les originaux. Sans mémoire d'un lancement
// à l'autre.
package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"alchidocs/internal/group"
	"alchidocs/internal/imgload"
	"alchidocs/internal/ocr"
	"alchidocs/internal/pdfout"
	"alchidocs/internal/plainfile"
)

type Options struct {
	OCR      bool
	reader   pageReader
	OCRBatch *ocr.Batch // Partagé entre les découpages d’une même série en surveillance.
	In       []string   // un dossier (non parcouru en profondeur) ou des fichiers
	Out      string     // obligatoire
	Done     string     // « Traités » ; vide = les originaux restent en place
	Errors   string     // « Erreurs » ; vide = les fichiers non convertis restent en place
	Report   string     // fichier de suivi (CSV) ; vide = aucun
	Group    bool
	Quality  imgload.Quality
	// ImagesOnly leaves received PDFs untouched; no decoder or mover sees them.
	ImagesOnly    bool
	BureauWarning *bool // cumul des incidents de conversion en surveillance bureautique
	RefusePDF     bool  // Le mode mixte conserve aussi les PDF reçus sur place.
	// LimitInputs bounds directory enumeration (including ignored entries).
	LimitInputs bool

	// Progress, s'il n'est pas nil, est appelé par Execute avant la première
	// conversion, avec (0, total), puis chaque fois que le sort d'un original est
	// réglé. total est le nombre de fichiers que Preview annonce ; s'il est nul,
	// aucun appel.
	Progress func(done, total int)

	// Les champs suivants servent à la surveillance d'un dossier (watch).

	// Skip, s'il n'est pas nil, est appelé pour chaque fichier de la liste, par
	// Preview comme par Execute ; un fichier pour lequel il rend vrai est passé
	// sous silence. info est nil si le système ne la donne pas.
	Skip func(path string, info fs.FileInfo) bool

	// Ignored, s'il n'est pas nil, est appelé par Preview comme par Execute pour chaque
	// fichier signalé mais jamais traité : lien, fichier spécial, nom réservé.
	Ignored func(Skipped)

	// Ready, s'il n'est pas nil, est appelé pour chaque document, une fois ses pages
	// réunies et avant toute lecture. S'il rend faux, le document attend : il n'est
	// ni lu, ni déplacé, ni cité. Un fichier d'un format non pris en charge est un
	// document à lui seul. incoming donne les fichiers en cours d'envoi, sous un nom
	// provisoire, qui rejoindraient ce document : ils n'en font pas partie.
	Ready func(doc, incoming []Entry) bool

	// Begin et End, s'ils ne sont pas nil, encadrent chaque document que Execute lit, même
	// si son traitement échoue ou demande une vérification manuelle.
	Begin func(doc []Entry)
	End   func()

	// BeforeMove inscrit dans la note le départ de la page i du groupe.
	// Une erreur impose un arrêt avant de toucher à cette page.
	BeforeMove func(i int) error

	// Finish fait finir le document en cours quand le contexte est annulé. Sinon, il
	// est abandonné : ses fichiers restent en place.
	Finish bool

	// Noted, s'il n'est pas nil, dit qu'un fichier laissé de côté a déjà sa ligne
	// dans le fichier de suivi : elle n'est pas répétée.
	Noted func(Skipped) bool

	// Log est le journal de la surveillance. Il est refusé aux mêmes endroits que
	// Report ; ce paquet n'y écrit rien.
	Log string

	// Check, s'il n'est pas nil, est appelé par Execute une fois les dossiers de sortie et
	// de rangement créés et tenus, avant toute conversion : son erreur arrête tout. Pour
	// qui contrôle les chemins avant Execute : un lien a pu être posé depuis.
	Check func() error
	// PreCheck revalidates the permitted paths before any creation.
	PreCheck func() error

	// FilesOnly : In ne désigne que des fichiers. Un dossier, même derrière un lien, est
	// signalé comme un fichier spécial et jamais parcouru.
	FilesOnly bool
	pdfDrop   bool // un PDF déposé devenu inaccessible reste dans le bilan

	// Roots sont les dossiers dont rien ne doit sortir, vide s'il n'y en a pas. Les dossiers
	// de sortie, de rangement et du suivi placés dessous sont tenus comme ceux placés sous
	// les originaux.
	Roots []string

	dirs  []string               // les dossiers des originaux, posés par list
	found map[string]fs.FileInfo // eux, tels que list les a trouvés
}

// Entry est un fichier tel que la liste l'a trouvé ; Info est nil si le système ne
// l'a pas donnée.
type Entry struct {
	Path string
	Info fs.FileInfo
}

type Made struct {
	Office  []string `json:"office,omitempty"` // notes du document Word, absentes pour les autres formats
	OCR     *Reading `json:"ocr,omitempty"`
	PDF     string   `json:"pdf"` // chemin complet
	Pages   int      `json:"pages"`
	Sources []string `json:"sources"` // chemins d'origine, dans l'ordre des pages
}

type Skipped struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

type Result struct {
	Made     []Made    `json:"made"`
	Skipped  []Skipped `json:"skipped"`
	Warnings []string  `json:"warnings"`

	// Chemin du fichier de suivi quand des lignes y ont été ajoutées, pour le
	// bilan. L'appelant le connaît : il n'est pas dans le JSON.
	ReportWritten string `json:"-"`

	// Originaux convertis mais restés en place, avec un avertissement par document.
	Unmoved []Unmoved `json:"-"`

	// Fichiers refusés que les droits empêchent de ranger.
	Stuck []Unmoved `json:"-"`

	Held int `json:"-"` // documents que Ready a fait attendre

	ManualReview bool `json:"-"` // déplacement incomplet : arrêter le lot et la surveillance
}

// Unmoved est un original qui n'a pas pu être rangé ; Info est ce qu'il était quand son sort
// a été réglé.
type Unmoved struct {
	Path string
	Info fs.FileInfo
}

// ExitCode rend 0, ou 1 s'il y a un fichier laissé de côté ou un avertissement.
func (r Result) ExitCode() int {
	if len(r.Skipped) > 0 || len(r.Warnings) > 0 || r.OfficeChecks() > 0 {
		return 1
	}
	return 0
}

const (
	unreadable      = "fichier illisible"
	tooBig          = "image trop grande"
	overBudget      = "image trop grande pour la mémoire permise (4 Go)"                     // imgload.MemoryCap
	heavyPages      = "document trop lourd pour la mémoire permise (plus de 512 Mo en tout)" // imgload.DocumentCap
	manyScans       = "image trop complexe (JPEG de plus de 100 balayages)"
	unsupported     = "format non pris en charge"
	inputPDFRefused = "PDF reçu laissé en place (mode images uniquement)"
	notWritten      = "PDF non écrit"
	tooHeavy        = "fichier trop volumineux (plus de 512 Mo)"
	reserved        = "fichier ignoré (nom réservé)"
	special         = "fichier ignoré (lien ou fichier spécial)"
	unmergeable     = "PDF impossible à réunir (protégé ou version 2.0)"
	twoForms        = "deux formulaires PDF ne peuvent pas être réunis"
	damagedPDF      = "PDF abîmé (une page ne peut pas être reprise)"
	slowPDF         = "PDF trop complexe (plus de 5 minutes de traitement)" // maxBuild
	protected       = "PDF protégé par mot de passe"
	manyPages       = "TIFF de plus de 500 pages"
	bigTotal        = "TIFF trop grand (plus de 2 milliards de pixels au total)"
	manyObjects     = "PDF trop volumineux (trop d'objets)"
	bigTIFF         = "format non pris en charge (BigTIFF)"

	// Le contenu du fichier n'est pas en cause : il reste en place.
	unavailable = "fichier indisponible (ouvert dans un autre programme ?)"
	changing    = "fichier en cours de modification (réessayez quand il est terminé)"
	noMemory    = "mémoire insuffisante pour cette image (fermez d'autres programmes, puis réessayez)"
	unexpected  = "erreur inattendue pendant la conversion (document laissé en place)"
)

// ErrInterrupted est rendue par Execute, avec ce qui est déjà fait, quand ctx est annulé.
var ErrInterrupted = errors.New("Conversion interrompue.")

// maxFileSize est le poids au-delà duquel un fichier n'est pas lu ; les tests la
// changent.
var maxFileSize int64 = 512 << 20

// maxBuild est la durée permise pour lire et réunir les PDF reçus d'un document : un petit
// fichier piégé occuperait pdfcpu des heures. Les tests la changent.
var maxBuild = 5 * time.Minute

// build fabrique le PDF ; les tests la remplacent.
var build = pdfout.Build

// loadFile lit un fichier ; les tests la remplacent.
var loadFile = load

// folder réunit les fichiers à traiter d'un même dossier : deux fichiers de
// dossiers différents ne sont jamais regroupés.
type folder struct {
	dir   string
	names []string
	infos map[string]fs.FileInfo // par nom
}

// temporaryEndings sont les fins de nom que des programmes donnent à un fichier tant
// qu'il n'est pas entier.
var temporaryEndings = []string{".part", ".filepart", ".tmp", ".crdownload"}

// finalName rend le nom qu'un fichier en cours d'envoi prendra ; ok est faux si son nom
// n'est pas provisoire.
func finalName(name string) (final string, ok bool) {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext), slices.Contains(temporaryEndings, strings.ToLower(ext))
}

// incomingFiles donne, pour une page, les fichiers en cours d'envoi qui la
// rejoindront.
type incomingFiles map[string][]string

// of les rend pour tout un document, chacun une fois.
func (m incomingFiles) of(pages []string) []string {
	var list []string
	for _, page := range pages {
		for _, name := range m[page] {
			if !slices.Contains(list, name) {
				list = append(list, name)
			}
		}
	}
	return list
}

// incoming rattache chaque fichier en cours d'envoi aux pages du document qu'il
// rejoindra : celles avec lesquelles documentGroups le réunirait sous son nom final. pages :
// les fichiers à réunir. Rien à faire sans o.Ready.
func (f folder) incoming(o Options, pages []string) incomingFiles {
	found := incomingFiles{}
	if o.Ready == nil {
		return found
	}
	for _, name := range f.names {
		final, ok := finalName(name)
		if !ok {
			continue
		}
		all := pages
		same := func(page string) bool { return pathKey(page, caseSensitive) == pathKey(final, caseSensitive) }
		if i := slices.IndexFunc(pages, same); i >= 0 {
			final = pages[i] // il remplacera cette page
		} else {
			all = append(slices.Clone(pages), final)
		}
		for _, g := range documentGroups(all, o.Group) {
			if !slices.Contains(g.Files, final) {
				continue
			}
			for _, page := range g.Files {
				found[page] = append(found[page], name)
			}
		}
	}
	return found
}

func (f folder) entries(names []string) []Entry {
	list := make([]Entry, len(names))
	for i, name := range names {
		list[i] = Entry{Path: filepath.Join(f.dir, name), Info: f.infos[name]}
	}
	return list
}

// ready demande à o.Ready si le document fait de ces fichiers peut être traité.
func (f folder) ready(o Options, names, incoming []string) bool {
	return o.Ready == nil || o.Ready(f.entries(names), f.entries(incoming))
}

// held dit qu'un document doit attendre : il n'est pas prêt, ou l'un de ses
// fichiers a changé depuis la liste, pendant que d'autres étaient convertis.
func (f folder) held(o Options, names, incoming []string) bool {
	if !f.ready(o, names, incoming) {
		return true
	}
	return o.Ready != nil && slices.ContainsFunc(names, func(name string) bool {
		info := f.infos[name]
		return info != nil && changed(filepath.Join(f.dir, name), info)
	})
}

// Execute convertit les fichiers. L'erreur rendue correspond au code 2 : rien
// n'a pu être fait (ou, si ctx est annulé, la conversion s'est arrêtée en route).
func Execute(ctx context.Context, o Options) (Result, error) {
	// Des listes vides plutôt que nulles : le JSON donne [].
	res := Result{Made: []Made{}, Skipped: []Skipped{}, Warnings: []string{}}
	if ctx.Err() != nil {
		return res, ErrInterrupted
	}
	if o.OCR {
		if o.OCRBatch == nil {
			o.OCRBatch = &ocr.Batch{}
		}
		if err := o.OCRBatch.Start(ctx); ctx.Err() != nil {
			return res, ErrInterrupted
		} else if err != nil {
			res.Warnings = append(res.Warnings, err.Error()+". Conversion sans OCR pour ce lot.")
		}
		o.reader = o.OCRBatch
	}
	start := now()
	if o.PreCheck != nil {
		if err := o.PreCheck(); err != nil {
			return res, err
		}
	}

	folders, ignoredFiles, err := list(&o)
	if err != nil {
		return res, err
	}
	release, err := o.hold(slices.Concat(o.dirs, []string{o.Out, o.Done, o.Errors, o.inside(o.Report)})...)
	defer release()
	if err != nil {
		return res, err
	}
	res.Skipped = append(res.Skipped, ignoredFiles...) // signalés, mais laissés en place

	convertibles, autres := count(folders)
	done, total := 0, convertibles+autres
	settled := func(n int) {
		for range n {
			done++
			if o.Progress != nil {
				o.Progress(done, total)
			}
		}
	}
	if o.Progress != nil && total > 0 {
		o.Progress(0, total)
	}

	for _, f := range folders {
		var names []string
		for _, name := range f.names {
			path := filepath.Join(f.dir, name)
			switch {
			case convertible(name):
				names = append(names, name)
			case f.held(o, []string{name}, nil):
				res.Held++
			case res.leaveAway([]string{path}, nil, o.Errors, map[int]string{}):
				settled(1)
			default:
				res.Skipped = append(res.Skipped, Skipped{File: path, Reason: unsupported})
				res.tidyGroup([]string{path}, []fs.FileInfo{f.infos[name]}, o, false)
				if res.ManualReview {
					res.report(o, start)
					return res, nil
				}
				settled(1)
			}
		}
		incoming := f.incoming(o, names)
		for _, g := range documentGroups(names, o.Group) {
			if ctx.Err() == nil && f.held(o, g.Files, incoming.of(g.Files)) {
				res.Held++
				continue
			}
			if ctx.Err() == nil {
				if o.Begin != nil {
					o.Begin(f.entries(g.Files))
				}
				res.document(ctx, o, f.dir, g)
				if o.End != nil {
					o.End()
				}
			}
			if res.ManualReview {
				res.report(o, start)
				return res, nil
			}
			if ctx.Err() != nil {
				res.report(o, start) // ce qui est déjà fait reste noté
				return res, ErrInterrupted
			}
			settled(len(g.Files))
		}
	}
	res.report(o, start)
	return res, nil
}

// SetAside range des fichiers dans « Erreurs » sans les lire, avec cette raison, et les
// note dans le fichier de suivi. Un dossier, un lien, un nom réservé ou un fichier qui
// n'est plus celui que la liste a vu n'est pas touché, seulement signalé.
// Avec BeforeMove, la liste vient d'une seule note. La page qui donnait son
// nom au groupe peut déjà être rangée, il ne faut pas refaire les groupes.
func SetAside(o Options, paths []string, reason string) (Result, error) {
	res := Result{Made: []Made{}, Skipped: []Skipped{}, Warnings: []string{}}
	start := now()
	o.In, o.FilesOnly = paths, true
	folders, ignoredFiles, err := list(&o)
	if err != nil {
		return res, err
	}
	res.Skipped = append(res.Skipped, ignoredFiles...)
	release, err := o.hold(slices.Concat(o.dirs, []string{o.Errors, o.inside(o.Report)})...)
	defer release()
	if err != nil {
		return res, err
	}
foldersLoop:
	for _, f := range folders {
		if o.BeforeMove != nil && len(f.names) != len(paths) {
			// Une page a disparu de la liste des fichiers ordinaires.
			break
		}
		docs := []group.Group{{Files: f.names}}
		if o.BeforeMove == nil {
			docs = documentGroups(f.names, o.Group)
		}
		for _, doc := range docs {
			away := map[int]string{}
			var pages []string
			var before []fs.FileInfo
			for i, name := range doc.Files {
				path := filepath.Join(f.dir, name)
				pages = append(pages, path)
				before = append(before, f.infos[name])
				switch info, err := plainfile.Lstat(path); {
				case err != nil:
					away[i] = awayReason(err)
				case !sameState(info, before[i]) || !os.SameFile(info, before[i]):
					away[i] = changing
				}
			}
			if len(away) > 0 {
				res.leaveGroup(pages, away)
				continue
			}
			for _, path := range pages {
				res.Skipped = append(res.Skipped, Skipped{File: path, Reason: reason})
			}
			res.tidyGroup(pages, before, o, false)
			if res.ManualReview {
				break foldersLoop
			}
		}
	}
	res.report(o, start)
	return res, nil
}

// resuming distingue une note de reprise d'une simple liste de fichiers.
func (o Options) resuming() bool { return o.FilesOnly && o.BeforeMove != nil }

// hold crée les dossiers dests (vide : aucun) et les tient jusqu'à l'appel de release :
// Windows refuse alors qu'un autre programme mette une jonction à la place de l'un d'eux,
// ou d'un dossier au-dessus (voir pin). Linux ne le refuse pas.
// En reprise, le dossier de la note doit encore être là.
func (o Options) hold(dests ...string) (release func(), err error) {
	held := map[string]*os.File{}
	release = func() {
		for _, f := range held {
			f.Close()
		}
	}
	// Recheck before any directory creation, not merely after pinning.
	if o.PreCheck != nil {
		if err := o.PreCheck(); err != nil {
			return release, err
		}
	}
	for _, dest := range dests {
		if dest == "" || held[dest] != nil {
			continue
		}
		if o.resuming() && dest == o.Errors {
			if info, err := os.Stat(dest); err != nil || !info.IsDir() {
				return release, fmt.Errorf("Le dossier « Erreurs » est introuvable (%s).", dest)
			}
		} else if err := o.makeDirectory(dest); err != nil {
			return release, fmt.Errorf("Impossible de créer le dossier : %s", dest)
		}
		f, err := pin(dest)
		if err != nil && o.above(dest) != "" && !slices.Contains(o.dirs, dest) {
			return release, fmt.Errorf("Impossible d'écrire dans le dossier : %s", dest)
		}
		if err != nil {
			// Le dossier des originaux peut être en lecture seule. Ouvert, il ne peut plus
			// être renommé ; l'ouverture échoue si un autre programme en a déjà le droit.
			if f, err = os.Open(dest); inUse(err) {
				return release, fmt.Errorf("Un autre programme retient ce dossier : fermez-le, puis recommencez (%s).", dest)
			}
		}
		if f != nil {
			held[dest] = f
		}
	}
	// Un lien a pu être posé depuis le contrôle de list ; il ne peut plus l'être.
	for _, dir := range o.dirs {
		if err := o.linked(dir); err != nil {
			return release, err
		}
	}
	if o.Check != nil {
		if err := o.Check(); err != nil {
			return release, err
		}
	}
	for dest, f := range held {
		base := dest // désigné par la personne : il peut être un lien, même sous un autre
		if len(o.Roots) > 0 || !slices.Contains(o.dirs, dest) {
			base = o.above(dest) // long : pas pour chaque dossier désigné
		}
		if base != "" && !inPlaceStrict(f, base, o.found[base], len(o.Roots) > 0) { // un lien, même déjà retiré
			return release, fmt.Errorf("Ce dossier a été remplacé pendant le lancement : %s", dest)
		}
	}
	return release, nil
}

// makeDirectory confines MCP-created directories at the filesystem API, not just a string check.
func (o Options) makeDirectory(dest string) error {
	// Créer les sous-dossiers depuis « Erreurs » ouvert. Si le partage
	// disparaît, ni le journal ni le suivi ne doivent le recréer.
	if len(o.Roots) == 0 && o.Errors != "" && (o.resuming() || dest == parent(o.Log)) {
		if base, _ := below(o.Errors, dest); base != "" {
			o.Roots = []string{base}
		}
	}
	if len(o.Roots) == 0 {
		return os.MkdirAll(dest, 0o755)
	}
	for _, base := range o.Roots {
		rel, err := filepath.Rel(base, dest)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return err
		}
		err = root.MkdirAll(rel, 0o700)
		root.Close()
		return err
	}
	return errors.New("Dossier hors des racines autorisées")
}

// above rend celui des dossiers permis (Roots), sinon des dossiers des originaux, qui est
// folder ou se trouve au-dessus, vide s'il n'y en a pas.
func (o Options) above(folder string) string {
	for _, dir := range slices.Concat(o.Roots, o.dirs) {
		if base, _ := below(dir, folder); base != "" {
			return base
		}
	}
	return ""
}

// inside rend le dossier où est file, le suivi ou le journal, s'il est sous celui des
// originaux ou sous un dossier permis, vide sinon : qui peut y écrire pourrait l'échanger
// contre un lien.
func (o Options) inside(file string) string {
	if folder := parent(file); folder != "" && o.above(folder) != "" {
		return folder
	}
	return ""
}

// LogInErrors indique si l’ouverture du journal doit attendre « Erreurs ».
func (o Options) LogInErrors() bool {
	if o.Log == "" || o.Errors == "" {
		return false
	}
	dir, err := filepath.Abs(o.Errors)
	log, logErr := filepath.Abs(o.Log)
	if err != nil || logErr != nil {
		return false
	}
	base, _ := below(dir, parent(log))
	return base != ""
}

// HoldLog fait les contrôles de Preview, puis crée le dossier du journal et le tient
// jusqu'à l'appel de release, s'il est sous celui des originaux ou dans « Erreurs » (voir hold).
// wait indique que la surveillance doit attendre le retour de « Erreurs ».
func HoldLog(o Options) (release func(), wait bool, err error) {
	if _, _, err := list(&o); err != nil {
		return func() {}, false, err
	}
	dest := o.inside(o.Log)
	if o.LogInErrors() {
		dest = parent(o.Log)
		if _, err := os.Stat(o.Errors); err != nil {
			// Faire les contrôles sans créer le dossier avant de lire la marque.
			dest, wait = "", true
		}
	}
	release, err = o.hold(dest)
	return release, wait, err
}

// Preview annonce ce qu'Execute ferait, avec les mêmes refus, sans rien créer,
// déplacer ni écrire : le nombre de fichiers d'un format pris en charge, et celui
// des autres, qui iraient dans « Erreurs ». Les documents que Ready fait attendre ne
// sont pas comptés.
func Preview(o Options) (convertibles, autres int, err error) {
	convertibles, autres, _, err = PreviewDetails(o)
	return
}

// PreviewDetails distingue aussi les fichiers signalés mais laissés sur place.
// Le tri porte sur les formats, sans ouvrir les documents.
func PreviewDetails(o Options) (convertibles, autres, surPlace int, err error) {
	folders, ignoredFiles, err := list(&o)
	surPlace = len(ignoredFiles)
	if o.Ready == nil {
		convertibles, autres = count(folders)
		return convertibles, autres, surPlace, err
	}
	for _, f := range folders {
		var names []string
		for _, name := range f.names {
			if convertible(name) {
				names = append(names, name)
			} else if f.ready(o, []string{name}, nil) {
				autres++
			}
		}
		incoming := f.incoming(o, names)
		for _, g := range documentGroups(names, o.Group) {
			if f.ready(o, g.Files, incoming.of(g.Files)) {
				if refusedFormat(g.Files[0]) {
					autres += len(g.Files)
				} else {
					convertibles += len(g.Files)
				}
			}
		}
	}
	return convertibles, autres, surPlace, err
}

// count sépare les fichiers d'un format pris en charge des autres.
func count(folders []folder) (convertibles, autres int) {
	for _, f := range folders {
		for _, name := range f.names {
			if convertible(name) && !refusedFormat(name) {
				convertibles++
			} else {
				autres++
			}
		}
	}
	return convertibles, autres
}

// place est un dossier, avec son nom dans les messages.
type place struct{ path, name string }

// kept rend les dossiers de rangement ; un chemin vide n'en est pas un.
func (o Options) kept() []place {
	return []place{{o.Done, "dossier « Traités »"}, {o.Errors, "dossier « Erreurs »"}}
}

// absolute rend absolus les dossiers de sortie et de rangement.
func (o *Options) absolute() error {
	for _, p := range []*string{&o.Out, &o.Done, &o.Errors} {
		if *p == "" {
			continue
		}
		abs, err := filepath.Abs(*p)
		if err != nil {
			return fmt.Errorf("Dossier introuvable : %s", *p)
		}
		*p = abs
	}
	return nil
}

// checkWritten contrôle un fichier où le programme ajoute des lignes, le suivi ou le
// journal, et rend son chemin absolu. Vide : rien à contrôler.
func (o Options) checkWritten(path *string, name string) error {
	if *path == "" {
		return nil
	}
	// Abs retire le séparateur final, qui désigne un dossier.
	if os.IsPathSeparator((*path)[len(*path)-1]) {
		return fmt.Errorf("Le %s ne peut pas être un dossier : %s", name, *path)
	}
	if base := filepath.Base(*path); deviceName(base) {
		return fmt.Errorf("Le %s ne peut pas porter le nom réservé %s.", name, base)
	}
	if stream(*path) {
		return fmt.Errorf("Le %s ne peut pas contenir « : » après la lettre du lecteur : %s", name, *path)
	}
	abs, err := filepath.Abs(*path)
	if err != nil {
		return fmt.Errorf("Chemin du %s introuvable : %s", name, *path)
	}
	*path = abs
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return fmt.Errorf("Le %s ne peut pas être un dossier : %s", name, abs)
	}
	// Un original rangé là pendant le lancement pourrait porter le même nom.
	for _, d := range o.kept() {
		if d.path != "" && sameDir(filepath.Dir(abs), d.path) {
			return fmt.Errorf("Le %s ne peut pas être dans le %s : %s", name, d.name, abs)
		}
	}
	return nil
}

// CanLog dit si le journal peut recevoir la raison d'un démarrage refusé : rien ne le fait
// refuser lui-même, et il n'est pas sous le dossier d'entrée, que personne ne tient alors.
func CanLog(o Options) bool {
	if o.Log == "" || o.absolute() != nil || o.checkWritten(&o.Log, "journal") != nil {
		return false
	}
	if report, err := filepath.Abs(o.Report); err != nil || o.Report != "" && sameDir(report, o.Log) {
		return false
	}
	for _, in := range o.In {
		dir, err := filepath.Abs(in)
		if err != nil {
			return false
		}
		if base, _ := below(dir, parent(o.Log)); base != "" {
			return false
		}
	}
	return true
}

// list contrôle les dossiers et liste les fichiers, sans rien créer. Les chemins
// de o deviennent absolus. ignoredFiles : les liens, les fichiers spéciaux, et ceux
// dont le nom est réservé (dans un dossier, les fichiers du programme sont tus).
const maxInputEntries = 1000

func list(o *Options) (folders []folder, ignoredFiles []Skipped, err error) {
	if o.LimitInputs && len(o.In) > maxInputEntries {
		return nil, nil, errors.New("Lot limité à 1000 entrées.")
	}
	remaining := maxInputEntries
	if o.Out == "" {
		return nil, nil, errors.New("Le dossier de sortie est obligatoire.")
	}
	if err := o.absolute(); err != nil {
		return nil, nil, err
	}
	kept := o.kept()
	for _, d := range kept {
		if d.path != "" && sameDir(o.Out, d.path) {
			return nil, nil, fmt.Errorf("Le dossier de sortie doit être différent du %s.", d.name)
		}
	}
	written := []struct {
		path *string
		name string
	}{{&o.Report, "fichier de suivi"}, {&o.Log, "journal"}}
	for _, f := range written {
		if err := o.checkWritten(f.path, f.name); err != nil {
			return nil, nil, err
		}
	}
	if o.Report != "" && o.Log != "" && sameDir(o.Report, o.Log) {
		return nil, nil, fmt.Errorf("Le journal et le fichier de suivi doivent être deux fichiers différents : %s", o.Log)
	}

	exe, _ := os.Executable()
	exeName := filepath.Base(exe)
	// Par pathKey. Une même clé ne veut pas dire un même fichier : « İ » et « i », le signe
	// kelvin et « k », ou toute majuscule si le dossier les distingue.
	index := map[string][]int{}
	type found struct {
		path string
		info fs.FileInfo
		turn int
	}
	seen := map[string][]found{}
	turn := 0 // rang, dans o.In, de ce qui est listé
	ignore := func(path, reason string) {
		s := Skipped{File: path, Reason: reason}
		ignoredFiles = append(ignoredFiles, s)
		if o.Ignored != nil {
			o.Ignored(s)
		}
	}
	// lstatErr est l'erreur de plainfile.Lstat, dont info vient.
	add := func(dir, name string, info fs.FileInfo, lstatErr error, named bool) {
		path := filepath.Join(dir, name)
		reason := ""
		switch {
		case ignored(name, exeName) || bureauCompanion(dir, name, exe):
			if !named {
				return
			}
			reason = reserved
		case trailing(name):
			reason = "fichier ignoré (nom terminé par un point ou une espace)"
		case errors.Is(lstatErr, plainfile.ErrSpecial):
			reason = special
		case additional(name) && BureauUnavailable != "":
			reason = BureauUnavailable
		case additional(name) && o.ImagesOnly:
			reason = "mode images seulement, document bureautique laissé sur place"
		case (o.ImagesOnly || o.RefusePDF && BureauInstalled()) && isPDF(name):
			reason = inputPDFRefused
		}
		id := pathKey(path, caseSensitive)
		// Deux noms trouvés dans un même dossier ne sont jamais un même nom, même s'ils
		// mènent au même fichier (lien physique).
		again := slices.ContainsFunc(seen[id], func(f found) bool {
			return f.path == path || f.turn != turn && os.SameFile(f.info, info)
		})
		// SetAside doit reconnaître un remplacement à taille et date égales.
		// Sous Windows, fixer l'identité avant de poursuivre la liste.
		if o.FilesOnly && reason == "" && !os.SameFile(info, info) {
			reason = changing
		}
		if again || reason == "" && o.Skip != nil && o.Skip(path, info) {
			return
		}
		seen[id] = append(seen[id], found{path, info, turn})
		if reason != "" {
			ignore(path, reason)
			return
		}
		k := pathKey(dir, caseSensitive)
		i := -1
		for _, known := range index[k] {
			if folders[known].dir == dir || sameFile(folders[known].dir, dir) {
				i = known
			}
		}
		if i < 0 {
			i = len(folders)
			index[k] = append(index[k], i)
			folders = append(folders, folder{dir: dir, infos: map[string]fs.FileInfo{}})
		}
		folders[i].names = append(folders[i].names, name)
		folders[i].infos[name] = info
	}

	linksChecked := map[string]bool{}
	o.dirs, o.found = nil, map[string]fs.FileInfo{}
	for i, in := range o.In {
		turn = i
		path, err := filepath.Abs(in)
		var info fs.FileInfo
		if err == nil {
			info, err = os.Stat(path)
		}
		isDir := err == nil && info.IsDir() && !o.FilesOnly // un dossier désigné peut être un lien
		if !isDir {
			info, err = plainfile.Lstat(path)
		}
		if err != nil && !errors.Is(err, plainfile.ErrSpecial) || in == "" {
			if o.pdfDrop && path != "" && isPDF(path) {
				ignore(path, "PDF introuvable ou inaccessible")
				continue
			}
			return nil, nil, fmt.Errorf("Fichier ou dossier introuvable : %s", in)
		}
		dir := path
		if !isDir {
			dir = filepath.Dir(path)
		}
		for _, d := range append(kept, place{o.Out, "dossier de sortie"}) {
			if d.path == "" || !sameDir(d.path, dir) {
				continue
			}
			if isDir {
				return nil, nil, fmt.Errorf("Le %s doit être différent du dossier d'entrée.", d.name)
			}
			return nil, nil, fmt.Errorf("Le fichier à convertir est dans le %s : sortez-le de ce dossier avant de le convertir.", d.name)
		}
		if !linksChecked[dir] { // une fois par dossier : c'est long
			if err := o.linked(dir); err != nil {
				return nil, nil, err
			}
			linksChecked[dir] = true
			o.dirs = append(o.dirs, dir)
			o.found[dir], _ = os.Stat(dir)
		}
		// Il serait pris pour un fichier à traiter au lancement suivant.
		for _, f := range written {
			if *f.path != "" && sameDir(filepath.Dir(*f.path), dir) {
				return nil, nil, fmt.Errorf("Le %s ne peut pas être dans le dossier des fichiers à convertir : %s", f.name, *f.path)
			}
		}
		if !isDir {
			if o.LimitInputs {
				remaining--
				if remaining < 0 {
					return nil, nil, errors.New("Lot limité à 1000 entrées.")
				}
			}
			add(dir, filepath.Base(path), info, err, true)
			continue
		}
		entries, err := readEntries(dir, o.LimitInputs, &remaining)
		if err != nil {
			return nil, nil, fmt.Errorf("Dossier illisible ou lot trop grand : %s : %w", in, err)
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			if !e.IsDir() && trailing(e.Name()) { // Lstat parlerait d'un autre fichier
				add(dir, e.Name(), nil, nil, false)
				continue
			}
			info, err := plainfile.Lstat(path)
			if e.IsDir() || info != nil && plainfile.IsFolder(path, info) {
				continue
			}
			add(dir, e.Name(), info, err, false)
		}
	}

	for i := range folders {
		for _, name := range folders[i].takeDevices(o.Group) {
			ignore(filepath.Join(folders[i].dir, name), reserved)
		}
	}
	return folders, ignoredFiles, nil
}

// readEntries uses a bounded read for untrusted input. Keep deterministic name order.
func readEntries(dir string, limited bool, remaining *int) ([]fs.DirEntry, error) {
	if !limited {
		return os.ReadDir(dir)
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(*remaining + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > *remaining {
		return nil, errors.New("Lot limité à 1000 entrées.")
	}
	*remaining -= len(entries)
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

// takeDevices retire du dossier, et rend, les fichiers des documents dont le PDF
// porterait un nom que Windows réserve : « CON (2).jpg » donnerait « CON.pdf ».
func (f *folder) takeDevices(grouped bool) (taken []string) {
	var names []string
	for _, name := range f.names {
		if convertible(name) {
			names = append(names, name)
		}
	}
	drop := map[string]bool{}
	for _, g := range documentGroups(names, grouped) {
		if !deviceName(g.Name) {
			continue
		}
		for _, name := range g.Files {
			drop[name] = true
		}
		taken = append(taken, g.Files...)
	}
	f.names = slices.DeleteFunc(f.names, func(name string) bool { return drop[name] })
	return taken
}

// linked refuse un dossier où le programme écrit s'il est sous dir, le dossier des
// originaux, et atteint par un lien. Qui dépose des fichiers dans l'entrée pourrait y
// poser ce lien, et détourner les fichiers des autres, ou leurs noms.
func (o Options) linked(dir string) error {
	for _, d := range append(o.kept(), place{o.Out, "dossier de sortie"},
		place{parent(o.Report), "dossier du fichier de suivi"}, place{parent(o.Log), "dossier du journal"}) {
		if d.path == "" {
			continue
		}
		if _, link := below(dir, d.path); link {
			return fmt.Errorf("Le %s est un raccourci vers un autre dossier : indiquez le vrai dossier.", d.name)
		}
	}
	return nil
}

// parent rend le dossier d'un fichier, vide si path l'est.
func parent(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Dir(path)
}

// below rend dir, tel qu'il est écrit dans path, si path est dir ou se trouve dessous, vide
// sinon. link dit si path, ou un dossier entre les deux, est un lien ou une jonction. Le
// dossier le plus haut l'emporte : un lien vers dir, placé dessous, n'est pas dir.
func below(dir, path string) (base string, link bool) {
	links := false
	for p := path; ; {
		if sameDir(p, dir) {
			base, link = p, links
		}
		links = links || plainfile.IsLink(p)
		parent := filepath.Dir(p)
		if parent == p {
			return base, link
		}
		p = parent
	}
}

// stream dit si un chemin de Windows désigne un flux caché d'un fichier
// (« fichier.txt:flux »).
func stream(path string) bool {
	return runtime.GOOS == "windows" && strings.Contains(path[len(filepath.VolumeName(path)):], ":")
}

// caseSensitive dit si « A.jpg » et « a.jpg » sont deux fichiers ; les tests la
// changent.
var caseSensitive = runtime.GOOS != "windows"

// pathKey rend ce qui distingue un fichier d'un autre dans la liste.
func pathKey(path string, sensitive bool) string {
	if sensitive {
		return path
	}
	return strings.ToLower(path)
}

// PathKey rend ce qui distingue un chemin d'un autre sur ce système : sous
// Windows, la casse ne compte pas. path est absolu et nettoyé.
func PathKey(path string) string { return pathKey(path, caseSensitive) }

// deviceName dit si Windows réserve ce nom à un appareil (nul, con, com1…),
// quelles que soient la casse et l'extension.
func deviceName(name string) bool {
	if i := strings.IndexAny(name, ".:"); i >= 0 {
		name = name[:i]
	}
	name = strings.ToUpper(strings.TrimRight(name, " "))
	switch name {
	case "NUL", "CON", "PRN", "AUX", "CONIN$", "CONOUT$":
		return true
	}
	port, ok := strings.CutPrefix(name, "COM")
	if !ok {
		port, ok = strings.CutPrefix(name, "LPT")
	}
	return ok && slices.Contains([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³"}, port)
}

// trailing dit si Windows prendrait ce nom pour un autre : il retire les points et les
// espaces de la fin, et ouvrirait « NOTE 77.jpg » à la place de « NOTE 77.jpg. ».
func trailing(name string) bool {
	return runtime.GOOS == "windows" && strings.TrimRight(name, ". ") != name
}

// sameDir compare deux dossiers (ou deux fichiers) sans tenir compte de la casse,
// même sous Linux, où un partage peut ne pas la distinguer : elle ne sert qu'à
// refuser, et un refus de trop se voit. SameFile attrape en plus les jonctions et
// les lecteurs réseau.
func sameDir(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) || sameFile(a, b)
}

// stat sert à sameFile ; les tests en comptent les appels.
var stat = os.Stat

// sameFile dit si deux chemins mènent au même dossier, ou au même fichier, du disque.
func sameFile(a, b string) bool {
	ia, errA := stat(a)
	ib, errB := stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// Réserver les pièces supplémentaires uniquement à côté du second exécutable.
func bureauCompanion(dir, name, exe string) bool {
	return BureauInstalled() && exe != "" && strings.EqualFold(name, filepath.Base(exe)+".sha256") && sameFile(dir, filepath.Dir(exe))
}

// ignored dit si un fichier trouvé dans un dossier est passé sous silence : ni
// converti ni déplacé. Les fichiers livrés avec le programme en font partie.
func ignored(name, exeName string) bool {
	for _, n := range []string{
		exeName, "alchidocs.exe", "alchidocs.ini", "desktop.ini", "Thumbs.db",
		"README.md", "LICENSE", "LICENCES-TIERCES.md", "alchidocs.exemple.ini", "alchidocs.exe.sha256",
		"alchidocs-linux-amd64", "alchidocs-linux-amd64.sha256",
		"toutenpdf.exe", "toutenpdf.ini", "toutenpdf.exemple.ini", "toutenpdf.exe.sha256",
		"toutenpdf-linux-amd64", "toutenpdf-linux-amd64.sha256",
	} {
		if strings.EqualFold(name, n) {
			return true
		}
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$")
}

// Les versions et les homonymes bureautiques restent indépendants, y compris
// pendant l’attente de fichiers en cours de copie et le contrôle des noms.
func documentGroups(names []string, enabled bool) []group.Group {
	if !enabled || !BureauInstalled() {
		return group.Make(names, enabled)
	}
	var pages, documents []string
	for _, name := range names {
		if additional(name) || isPDF(name) {
			documents = append(documents, name)
		} else {
			pages = append(pages, name)
		}
	}
	groups := append(group.Make(pages, true), group.Make(documents, false)...)
	slices.SortStableFunc(groups, func(a, b group.Group) int { return strings.Compare(a.Name, b.Name) })
	return groups
}

// PageName reconnaît aussi une page notée par la version bureautique.
func PageName(name string) bool { return convertible(name) || WordFile(name) }

// convertible dit si l'extension est celle d'une image prise en charge ou d'un PDF.
func convertible(name string) bool {
	return imgload.Supported(filepath.Ext(name)) || isPDF(name) || additional(name)
}

func isPDF(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".pdf")
}

// document appelle convert ; une erreur de programmation sur un document ne doit pas
// arrêter les autres. Elle ne peut survenir qu'avant tout déplacement (tidy rattrape
// les siennes) : le document est donc entier, et laissé en place.
func (r *Result) document(ctx context.Context, o Options, dir string, g group.Group) {
	before := len(r.Skipped)
	defer func() {
		if recover() == nil {
			return
		}
		r.Skipped = r.Skipped[:before]
		for _, name := range g.Files {
			r.Skipped = append(r.Skipped, Skipped{File: filepath.Join(dir, name), Reason: unexpected})
		}
	}()
	r.convert(ctx, o, dir, g)
}

// tidy range un original dans dir ; une panique vaut un refus.
func tidy(path, dir string, before fs.FileInfo) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("erreur inattendue : %v", p)
		}
	}()
	return moveInto(path, dir, before)
}

func needsReview(err error) bool {
	return errors.Is(err, errMoveResidual) || errors.Is(err, errLeft)
}

// review signale aussi les originaux laissés en place si le PDF lui-même est en cause.
func (r *Result) review(err error, paths ...string) {
	r.ManualReview = true
	r.Warnings = append(r.Warnings, err.Error())
	for _, path := range paths {
		r.Warnings = append(r.Warnings, fmt.Sprintf("Original à vérifier : %s.", filepath.Base(path)))
	}
}

// convert fabrique le PDF d'un groupe puis range ses fichiers. Un seul fichier
// inutilisable, et tout le groupe est laissé de côté.
func (r *Result) convert(ctx context.Context, o Options, dir string, g group.Group) {
	if g.Name == "" { // « .jpg » après une espace ; « .pdf » serait un nom caché
		g.Name = "sans nom"
	}
	paths := make([]string, len(g.Files))
	for i, name := range g.Files {
		paths[i] = filepath.Join(dir, name)
	}

	// Si le groupe doit être rangé quel que soit son sort, un fichier tenu par un
	// autre programme se voit avant toute lecture.
	if o.Done != "" && o.Errors != "" && r.leaveAway(paths, nil, o.Done, map[int]string{}) {
		return
	}

	// Tous les fichiers sont lus même après un échec : un seul fichier
	// indisponible suffit à laisser tout le groupe en place.
	sources := make([]pdfout.Source, len(paths))
	before := make([]fs.FileInfo, len(paths))
	bad, away := map[int]string{}, map[int]string{}
	var size, held int64 // poids des fichiers, puis de ce que le document tient en mémoire
	for i, path := range paths {
		var err error
		if before[i], err = plainfile.Lstat(path); err != nil {
			away[i] = awayReason(err)
		} else if (o.Done != "" || o.Errors != "") && !os.SameFile(before[i], before[i]) { // fixe l'identité dès la lecture
			away[i] = changing
		} else if n := before[i].Size(); n <= maxFileSize { // au-delà, il a sa propre raison
			size += n
		}
	}
	var office []string
	tooMuch := size > imgload.DocumentCap
	zone := 0
	for i, path := range paths {
		if away[i] != "" {
			continue
		}
		if tooMuch { // plus rien n'est lu, mais un fichier indisponible compte toujours
			if f, err := plainfile.Open(path); err != nil {
				away[i] = awayReason(err)
			} else {
				f.Close()
			}
			continue
		}
		var err error
		if additional(path) {
			var warning, reason string
			active := ctx
			if o.Finish {
				active = context.WithoutCancel(ctx)
			}
			sources[i].PDF, warning, reason, err = AdditionalPDF(active, path)
			if active.Err() != nil {
				return
			}
			if warning != "" {
				office = []string{warning}
			}
			if reason != "" {
				bad[i] = reason
				continue
			}
			if err == nil && len(sources[i].PDF) == 0 {
				bad[i] = unreadable
				continue
			}
		} else {
			sources[i], err = loadFile(path, o.Quality)
		}
		if err == nil {
			zone = max(zone, zoneOf(path))
			if held += weight(sources[i]); held > imgload.DocumentCap {
				tooMuch = true
				clear(sources) // rend la mémoire
			}
			continue
		}
		if reason := awayReason(err); reason != "" {
			away[i] = reason
			continue
		}
		bad[i] = contentReason(err)
	}
	if tooMuch {
		for i := range paths {
			bad[i] = heavyPages
		}
	}
	dest := o.Done
	if len(bad) > 0 {
		dest = o.Errors
	}
	if r.leaveAway(paths, before, dest, away) {
		return
	}
	if len(bad) > 0 {
		r.skipGroup(o, paths, before, bad)
		return
	}

	reading := r.recognize(ctx, o.reader, sources)
	// L'arrêt interrompt aussi l'ajout du texte. Seule la fabrication
	// indispensable du document en cours peut continuer en surveillance.
	optional := ctx
	if o.Finish {
		ctx = context.WithoutCancel(ctx)
	}
	var tmp string
	var pages int
	var err error
	withText := reading != nil && reading.Read > 0
	if withText {
		attempt, cancel := context.WithTimeout(optional, maxBuild)
		tmp, pages, err = writeTemp(attempt, o.Out, sources)
		cancel()
		if err != nil && !needsReview(err) && ctx.Err() == nil {
			for i := range sources {
				sources[i].Text = nil
			}
			reading.InsertFailed = reading.Read
			reading.Failed += reading.InsertFailed
			reading.Read, reading.Partial = 0, 0
			reading.Reason = "ajout du texte impossible"
			var cause pdfout.TextError
			if errors.As(err, &cause) {
				reading.Reason += " (" + cause.Error() + ")"
			}
			r.Warnings = append(r.Warnings, g.Name+".pdf : "+reading.Reason+". Nouvelle tentative sans reconnaissance.")
			withText = false
		}
	}
	limited := ctx
	if !withText {
		// Le délai normal ne commence qu'ici. Lui seul peut désigner une source en erreur.
		if o.LimitInputs || slices.ContainsFunc(sources, func(s pdfout.Source) bool { return s.PDF != nil }) {
			var cancel context.CancelFunc
			limited, cancel = context.WithTimeout(ctx, maxBuild)
			defer cancel()
		}
		tmp, pages, err = writeTemp(limited, o.Out, sources)
	}
	var pdf string
	if err == nil {
		// Le délai arrête une fabrication trop longue. Si le PDF est terminé
		// quand le délai expire, on le publie sauf si un original a changé.
		if r.leaveAway(paths, before, o.Done, away) {
			if err := cleanupTemp(tmp, nil); err != nil {
				r.review(err, paths...)
			}
			return
		}
		markZone(tmp, zone)
		if pdf, err = publish(tmp, o.Out, g.Name); err != nil && !errors.Is(err, errMoveResidual) {
			err = cleanupTemp(tmp, err)
		}
	}
	switch {
	case needsReview(err):
		// Résultat indéterminé : garder les noms et empêcher une nouvelle conversion
		// automatique de ce document inchangé. Le journal donne les noms à examiner.
		for i, path := range paths {
			r.Skipped = append(r.Skipped, Skipped{File: path, Reason: notWritten})
			r.Stuck = append(r.Stuck, Unmoved{Path: path, Info: before[i]})
		}
		r.review(err, paths...)
		return
	case err != nil && ctx.Err() != nil:
		return // interrompu : les fichiers restent en place
	case errors.Is(err, errBuild):
		var bad map[int]string
		if limited.Err() == nil {
			bad = culprits(limited, sources, err)
		}
		if limited.Err() != nil { // ctx ne l'est pas : c'est le délai
			bad = map[int]string{}
			for i, s := range sources {
				if s.PDF != nil {
					bad[i] = slowPDF
				} else if o.LimitInputs {
					bad[i] = "conversion trop complexe (plus de 5 minutes de traitement)"
				}
			}
		}
		if ctx.Err() == nil && !r.leaveAway(paths, before, o.Errors, away) {
			r.skipGroup(o, paths, before, bad)
		}
		return
	case err != nil:
		// Les fichiers ne sont pas en cause : ils restent en place, pas dans « Erreurs ».
		for _, path := range paths {
			r.Skipped = append(r.Skipped, Skipped{File: path, Reason: notWritten})
		}
		r.Warnings = append(r.Warnings, fmt.Sprintf("%s.pdf n'a pas pu être écrit dans le dossier de sortie.", g.Name))
		return
	}

	if reading != nil {
		reading.setNotice()
	}
	r.Made = append(r.Made, Made{Office: office, OCR: reading, PDF: pdf, Pages: pages, Sources: paths})
	r.tidyGroup(paths, before, o, true)
}

// weight rend ce qu'une source tient en mémoire : le PDF reçu, ou ses pages encodées.
func weight(s pdfout.Source) int64 {
	n := len(s.PDF)
	for _, p := range s.Pages {
		n += len(p.Data)
	}
	return int64(n)
}

var errTooHeavy = errors.New(tooHeavy)

// awayReason rend la raison d'un fichier indisponible pour le moment (refus du
// système à la lecture, mémoire insuffisante), vide si c'est son contenu qui est
// en cause.
func awayReason(err error) string {
	var pathErr *fs.PathError
	var errno syscall.Errno
	switch {
	case errors.Is(err, imgload.ErrMemory):
		return noMemory
	case errors.Is(err, plainfile.ErrSpecial):
		return special
	case errors.As(err, &pathErr), errors.As(err, &errno):
		return unavailable
	}
	return ""
}

// contentReason rend la raison d'un fichier lu mais inutilisable.
func contentReason(err error) string {
	switch {
	case errors.Is(err, errTooHeavy):
		return tooHeavy
	case errors.Is(err, imgload.ErrTooBig), errors.Is(err, pdfout.ErrTooBig):
		return tooBig
	case errors.Is(err, imgload.ErrOverBudget):
		return overBudget
	case errors.Is(err, imgload.ErrDocumentCap):
		return heavyPages
	case errors.Is(err, imgload.ErrScans):
		return manyScans
	case errors.Is(err, pdfout.ErrTooManyObjects):
		return manyObjects
	case errors.Is(err, imgload.ErrPages):
		return manyPages
	case errors.Is(err, imgload.ErrTIFFPixels):
		return bigTotal
	case errors.Is(err, imgload.ErrBigTIFF):
		return bigTIFF
	case errors.Is(err, imgload.ErrUnsupported):
		return unsupported
	}
	return unreadable
}

// load lit un fichier, en une seule ouverture : octets bruts pour un PDF reçu, pages
// pour une image. Tenu par un autre programme, il est indisponible, même trop lourd.
func load(path string, q imgload.Quality) (pdfout.Source, error) {
	data, err := plainfile.Read(path, maxFileSize)
	switch {
	case errors.Is(err, plainfile.ErrTooBig):
		return pdfout.Source{}, errTooHeavy
	case err != nil:
		return pdfout.Source{}, err
	case len(data) == 0:
		return pdfout.Source{}, errors.New(unreadable)
	case isPDF(path):
		return pdfout.Source{PDF: data}, nil
	}
	pages, err := imgload.Load(data, q)
	// Une source sans page serait omise du PDF sans rien dire.
	if err == nil && len(pages) == 0 {
		err = errors.New(unreadable)
	}
	return pdfout.Source{Pages: pages}, err
}

// errBuild : les fichiers du groupe ne donnent pas de PDF. Les autres erreurs
// viennent du dossier de sortie.
var errBuild = errors.New("fabrication du PDF impossible")

type trackWriter struct {
	w   io.Writer
	err error
}

func (t *trackWriter) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	if err != nil {
		t.err = err
	}
	return n, err
}

// writeTemp fabrique le PDF sous un nom temporaire dans dir, pour qu'un flux ne
// ramasse jamais un PDF à moitié écrit.
func writeTemp(ctx context.Context, dir string, sources []pdfout.Source) (tmp string, pages int, err error) {
	f, err := os.CreateTemp(dir, tempPattern)
	if err != nil {
		return "", 0, err
	}
	defer func() {
		f.Close()
		if err != nil {
			err = cleanupTemp(f.Name(), err)
		}
	}()

	w := &trackWriter{w: f}
	pages, err = buildPDF(ctx, sources, w)
	switch {
	case w.err != nil:
		return "", 0, w.err
	case err != nil:
		return "", 0, fmt.Errorf("%w : %w", errBuild, err)
	}
	openToOthers(f)
	if err = f.Sync(); err == nil {
		err = f.Close()
	}
	return f.Name(), pages, err
}

// buildPDF appelle pdfout.Build ; un PDF reçu qui fait paniquer la bibliothèque
// ne doit pas arrêter le lot.
func buildPDF(ctx context.Context, sources []pdfout.Source, w io.Writer) (pages int, err error) {
	defer func() {
		if recover() != nil {
			err = errBuild
		}
	}()
	return build(ctx, sources, w)
}

// culprits désigne les sources qui échouent seules, et les PDF abîmés, que seule leur
// réunion à d'autres pages fait refuser. Si aucune n'est en cause, l'échec de la réunion
// (failure) désigne les formulaires, ou la source qu'elle abîme, sinon toutes, ou les PDF.
func culprits(ctx context.Context, sources []pdfout.Source, failure error) map[int]string {
	bad := map[int]string{}
	for i, s := range sources {
		if _, err := buildPDF(ctx, sources[i:i+1], io.Discard); err != nil {
			bad[i] = contentReason(err)
			if s.PDF != nil && bad[i] == unreadable && pdfout.Encrypted(s.PDF) {
				bad[i] = protected
			}
		} else if s.PDF != nil && len(sources) > 1 && pdfout.Damaged(ctx, s.PDF) {
			bad[i] = damagedPDF
		}
	}
	if len(bad) > 0 {
		return bad
	}
	var forms *pdfout.FormsError
	if errors.As(failure, &forms) {
		for _, i := range forms.Sources {
			bad[i] = twoForms
		}
		return bad
	}
	var damaged *pdfout.DamagedError
	if errors.As(failure, &damaged) && damaged.Source >= 0 && sources[damaged.Source].PDF != nil {
		return map[int]string{damaged.Source: damagedPDF}
	}
	for i, s := range sources {
		if errors.Is(failure, pdfout.ErrUnmergeable) {
			bad[i] = unmergeable
		} else if s.PDF != nil {
			bad[i] = damagedPDF
		}
	}
	if len(bad) == 0 { // des images seules
		bad[0] = unreadable
	}
	return bad
}

// skipGroup laisse de côté tout le groupe ; bad donne la raison des fichiers en
// cause.
func (r *Result) skipGroup(o Options, paths []string, before []fs.FileInfo, bad map[int]string) {
	first := 0
	for bad[first] == "" {
		first++
	}
	incomplete := "groupe incomplet : " + filepath.Base(paths[first])
	switch reason := bad[first]; reason {
	case unreadable:
		incomplete += " est illisible"
	case protected:
		incomplete += " est protégé par mot de passe"
	default:
		incomplete += " : " + reason
	}
	for i, path := range paths {
		reason := bad[i]
		if reason == "" {
			reason = incomplete
		}
		r.Skipped = append(r.Skipped, Skipped{File: path, Reason: reason})
	}
	r.tidyGroup(paths, before, o, false)
}

// inUse dit si l'essai de déplacement échoue parce qu'un autre programme tient le
// fichier en ce moment. Un autre refus (pas le droit de déplacer) durerait : le
// document est converti, et un avertissement dit que l'original est resté.
func inUse(err error) bool {
	const sharingViolation, lockViolation = syscall.Errno(32), syscall.Errno(33) // codes de Windows
	return errors.Is(err, sharingViolation) || errors.Is(err, lockViolation)
}

// leaveAway laisse le groupe en place si l'un de ses fichiers n'est pas
// disponible. away donne ceux qu'on connaît déjà ; s'y ajoutent :
//   - un fichier qui a changé depuis before, relevé avant toute lecture (nil :
//     rien n'est encore lu). Le PDF serait incomplet, ou un bon fichier passerait
//     pour abîmé ;
//   - si le groupe doit être rangé dans dest (vide : non), un fichier, même
//     lisible, qu'un autre programme empêche de déplacer. Les autres partiraient
//     sans lui, et il donnerait à lui seul un PDF au lancement suivant.
func (r *Result) leaveAway(paths []string, before []fs.FileInfo, dest string, away map[int]string) bool {
	for i, path := range paths {
		switch {
		case away[i] != "":
		case before != nil && changed(path, before[i]):
			away[i] = changing
		case dest != "" && inUse(probe(path)):
			away[i] = unavailable
		}
	}
	if len(away) == 0 {
		return false
	}
	r.leaveGroup(paths, away)
	return true
}

// changed vérifie l'identité, la taille et la date, sans suivre de lien.
func changed(path string, before fs.FileInfo) bool {
	info, err := plainfile.Lstat(path)
	return err != nil || !sameState(info, before) || !os.SameFile(info, before)
}

func sameState(a, b fs.FileInfo) bool {
	return a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// leaveGroup laisse tout le groupe en place, pour qu'un prochain lancement
// retrouve le document entier ; away donne la raison des fichiers indisponibles.
func (r *Result) leaveGroup(paths []string, away map[int]string) {
	first := 0
	for away[first] == "" {
		first++
	}
	for i, path := range paths {
		reason := away[i]
		if reason == "" {
			reason = fmt.Sprintf("document laissé en place : %s est indisponible", filepath.Base(paths[first]))
		}
		r.Skipped = append(r.Skipped, Skipped{File: path, Reason: reason})
	}
}

// Seul le second programme installe ces deux fonctions au démarrage.
// Une erreur de lecture conserve les règles des fichiers indisponibles.
// Un motif de refus suit le circuit des fichiers en erreur.
var AdditionalFormat func(name string) bool
var AdditionalPDF func(ctx context.Context, path string) (pdf []byte, warning, reason string, readErr error)

func additional(name string) bool {
	return BureauInstalled() && AdditionalFormat(name)
}

// Ces capacités sont fixées avant le démarrage du serveur ou de la fenêtre.
var BureauUnavailable string

func refusedFormat(name string) bool {
	return additional(name) && !WordFile(name)
}

func WordFile(name string) bool {
	return slices.Contains(wordExtensions, strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), "."))
}

const BureauLabel = "Images et documents Word → PDF (expérimental)"
const BureauFormats = "docx, docm"

var wordExtensions = strings.Split(BureauFormats, ", ")

func BureauInstalled() bool { return AdditionalFormat != nil && AdditionalPDF != nil }
func BureauReady() bool     { return BureauInstalled() && BureauUnavailable == "" }

// La réserve systématique ne change pas le code de sortie. Seuls les
// avertissements précis commencent par ReviewPrefix.
const WordNotice = "Converti depuis Word : à relire avant envoi."
const ReviewPrefix = "À vérifier"

func (r Result) OfficeChecks() int {
	n := 0
	for _, m := range r.Made {
		for _, note := range m.Office {
			if strings.HasPrefix(note, ReviewPrefix) {
				n++
			}
		}
	}
	return n
}
