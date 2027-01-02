// Package cli lit les options et lance la conversion.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"alchidocs/internal/conversion"
	"alchidocs/internal/imgload"
	"alchidocs/internal/mcpsrv"
	"alchidocs/internal/ocr"
	"alchidocs/internal/rendu"
	"alchidocs/internal/run"
	"alchidocs/internal/watch"
)

// Version est remplie à la compilation.
var Version = "dev"

// MemoryCapped : le plafond dur de mémoire est posé. Rempli par main au démarrage.
var MemoryCapped bool

// serveMCP et runWatch sont remplacés par les tests.
var (
	serveMCP = mcpsrv.Run
	runWatch = watch.Run
)

const usage = `Alchidocs transforme des images en PDF ou des PDF en Word, Excel, ODT, ODS, PowerPoint ou images, hors connexion.

Utilisation :
  alchidocs --in <dossier ou fichiers> --out <dossier> [options]
  alchidocs --watch --in <dossier> --out <dossier> --done <dossier> --errors <dossier>
                            surveiller un dossier et convertir ce qui y arrive
  alchidocs --stop --in <dossier>
                            arrêter cette surveillance
  alchidocs mcp --root <dossier>
                            serveur MCP, pour un assistant ; --root : un dossier où il
                            peut lire et ranger (répétable) ; racine obligatoire

Options :
  --in <chemin>             dossier ou fichier à convertir (répétable)
  --out <dossier>           dossier de sortie
  --done <dossier>          y ranger les originaux convertis
  --errors <dossier>        y ranger les fichiers non convertis
  --report <fichier.csv>    ajouter une ligne par fichier d'origine à ce suivi
  --group yes|no            regrouper les fichiers du même nom (yes par défaut)
  --quality light|original  images allégées (light par défaut) ou d'origine
  --allow-pdf               accepter explicitement les PDF reçus (non nettoyés) ; sinon laissés en place
  --ocr                     texte cherchable, à vérifier sur l’image (Windows français)
  --json                    résultat en JSON
  --version                 version
  --help                    cette aide

Consultation sans ouvrir ni convertir de fichier :
  --diagnostic [--json]     vérifier la mémoire et essayer l’OCR sur une image fictive
  --capabilities            catalogue JSON, capacités et limites
  --plan <entree> <sortie> <pdf|visual|text|editable>
                            plan sur formats déclarés ; 0 route disponible, 1 bloquée, 2 inconnue

Avec --watch seulement :
  --every <secondes>        temps entre deux regards sur le dossier (30 par défaut)
  --settle <secondes>       attente sans changement avant de convertir (120 par défaut)
  --log <fichier.txt>       ajouter le journal à ce fichier
`

type options struct {
	pptx                                      bool
	image, dpi                                string
	excel, word, odf                          bool
	pages                                     string
	images, bureau                            bool
	in                                        []string
	out, done, errors, report, group, quality string
	json, version, help, ocr, allowPDF        bool

	watch, stop        bool
	every, settle, log string
}

// parse lit les arguments ; ceux sans tiret s'ajoutent aux entrées.
func parse(args []string) (options, error) {
	var o options
	mode := ""
	if !run.BureauInstalled() {
		for _, flag := range []string{"--excel", "--word", "--ods", "--odt", "--pptx", "--png", "--jpeg"} {
			if slices.Contains(args, flag) {
				if mode != "" {
					return o, errors.New("Choisissez un seul format parmi --word, --excel, --odt, --ods, --pptx, --png et --jpeg.")
				}
				mode = flag
			}
		}
		o.pptx = mode == "--pptx"
		if mode == "--png" || mode == "--jpeg" {
			o.image = mode[2:]
		}
		o.word = mode == "--word" || mode == "--odt"
		o.excel = mode == "--excel" || mode == "--ods"
		o.odf = mode == "--odt" || mode == "--ods"
	}
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") && !isOption(args[i]) {
			o.in = append(o.in, args[i])
			continue
		}
		name, value, joined := strings.Cut(args[i], "=")
		if mode != "" {
			switch name {
			case mode:
				if joined {
					return o, fmt.Errorf("%s ne prend pas de valeur.", mode)
				}
				continue
			case "--dpi":
				if o.image == "" || o.dpi != "" {
					return o, errors.New("Indiquez --dpi une seule fois avec --png ou --jpeg.")
				}
			case "--in", "--out", "--pages", "--json":
			default:
				return o, fmt.Errorf("L’option %s ne s’applique pas à %s.", name, mode)
			}
		} else if name == "--pages" {
			if run.BureauInstalled() {
				return o, errors.New("--pages exige --excel.")
			}
			return o, errors.New("--pages exige --excel, --word, --ods, --odt, --pptx, --png ou --jpeg.")
		}
		if name == "--pages" && o.pages != "" {
			return o, errors.New("Indiquez --pages une seule fois.")
		}

		if run.BureauInstalled() && (name == "--images-only" || name == "--bureau") {
			if joined {
				return o, fmt.Errorf("Option sans valeur : %s", name)
			}
			if name == "--images-only" {
				o.images = true
			} else {
				o.bureau = true
			}
			if o.images && o.bureau {
				return o, errors.New("Choisissez un seul mode de conversion.")
			}
			continue
		}
		if flag := map[string]*bool{"--ocr": &o.ocr, "--json": &o.json, "--version": &o.version, "--help": &o.help, "--watch": &o.watch, "--stop": &o.stop, "--allow-pdf": &o.allowPDF}[name]; flag != nil {
			if joined {
				return o, fmt.Errorf("L'option %s ne prend pas de valeur.", name)
			}
			*flag = true
			continue
		}

		dest := map[string]*string{"--out": &o.out, "--done": &o.done, "--errors": &o.errors, "--report": &o.report, "--group": &o.group, "--quality": &o.quality,
			"--every": &o.every, "--settle": &o.settle, "--log": &o.log, "--dpi": &o.dpi, "--pages": &o.pages}[name]
		if name == "--dpi" && o.image == "" || dest == nil && name != "--in" {
			return o, fmt.Errorf("Option inconnue : %s", name)
		}
		if !joined && i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			i++
			value = args[i]
		}
		if value == "" {
			return o, fmt.Errorf("Il manque la valeur de l'option %s.", name)
		}
		if name == "--in" {
			o.in = append(o.in, value)
		} else {
			*dest = value
		}
	}
	if !slices.Contains([]string{"", "yes", "no"}, o.group) {
		return o, fmt.Errorf("Valeur invalide pour --group : %s (yes ou no).", o.group)
	}
	if !slices.Contains([]string{"", "light", "original"}, o.quality) {
		return o, fmt.Errorf("Valeur invalide pour --quality : %s (light ou original).", o.quality)
	}
	return o, nil
}

// parseRoots lit les arguments de la commande mcp : des --root, et rien d'autre.
func parseRoots(args []string) ([]string, error) {
	var roots []string
	if len(args) == 0 {
		return nil, errors.New("Le serveur MCP exige --root <dossier dédié>.")
	}
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		if name != "--root" {
			return nil, fmt.Errorf("La commande mcp n'accepte que l'option --root : %s", args[i])
		}
		if !joined && i+1 < len(args) {
			i++
			value = args[i]
		}
		if value == "" {
			return nil, errors.New("Il manque la valeur de l'option --root.")
		}
		if err := mcpsrv.CheckRoot(value); err != nil {
			return nil, err
		}
		roots = append(roots, value)
	}
	return roots, nil
}

// Mode est la façon dont le programme est lancé.
type Mode int

const (
	DoubleClick Mode = iota // ou glisser-déposer : aucune option
	CommandLine
	MCP
)

// ModeOf reconnaît la façon dont le programme est lancé à ses arguments.
func ModeOf(args []string) Mode {
	switch {
	// Avant le double-clic, qui prendrait « mcp » pour un fichier déposé.
	case len(args) > 0 && args[0] == "mcp":
		return MCP
	case slices.ContainsFunc(args, isOption):
		return CommandLine
	}
	return DoubleClick
}

// isOption : un tiret oublié (« -watch »), ou remplacé par un tiret long dans un courriel,
// ne doit pas ouvrir une fenêtre, qui attendrait sans fin sur un serveur ; parse le refuse.
// Un fichier déposé peut commencer par un tiret.
func isOption(arg string) bool {
	if strings.TrimLeft(arg, "-–—") == arg {
		return false
	}
	_, err := os.Lstat(arg)
	return err != nil || strings.HasPrefix(arg, "--")
}

// Main rend le code de sortie. Le reste ne sert qu'au double-clic : exeDir, le dossier du
// programme ; userDir, celui des réglages de la personne, vide s'il est inconnu ; d, les
// fenêtres (nil : aucune, tout s'écrit sur stdout).
func Main(args []string, exeDir, userDir string, stdout, stderr io.Writer, d Display) int {
	if len(args) == 1 && (args[0] == ocr.Command || args[0] == rendu.Command) {
		serve := ocr.Serve
		if args[0] == rendu.Command {
			serve = rendu.Serve
		}
		if err := serve(os.Stdin, stdout, MemoryCapped); err != nil {
			fmt.Fprintln(stderr, err)
			if errors.Is(err, ocr.ErrNoCap) {
				return 4
			}
			if errors.Is(err, ocr.Unavailable) {
				return 3
			}
			return 2
		}
		return 0
	}
	if slices.Contains(args, "--diagnostic") {
		if len(args) != 1 && !(len(args) == 2 && slices.Contains(args, "--json")) {
			return fail(stderr, errors.New("Seule l’option --json peut accompagner --diagnostic."))
		}
		return diagnostic(stdout, len(args) == 2)
	}
	if handled, code := conversion.HandleCLI(args, stdout, stderr); handled {
		return code
	}
	switch ModeOf(args) {
	case MCP: // la sortie standard appartient alors au protocole
		roots, err := parseRoots(args[1:])
		if err != nil {
			return fail(stderr, err)
		}
		if err := serveMCP(context.Background(), Version, roots); err != nil {
			return fail(stderr, fmt.Errorf("Le serveur MCP s'est arrêté : %w", err))
		}
		return 0
	case DoubleClick:
		return doubleClick(args, exeDir, userDir, stdout, d, runtime.GOOS)
	}

	o, err := parse(args)
	switch {
	case err != nil:
		return fail(stderr, err)
	case o.help:
		help := usage
		if run.BureauInstalled() {
			help = run.BureauLabel + "\n" + run.BureauFormats + ". Chaque document Word produit son propre PDF. Seules les images sont regroupées. Excel, PowerPoint et les anciens formats sont refusés.\n--bureau (par défaut, aussi en surveillance) ou --images-only pour laisser docx, docm, xlsx, xlsm, pptx, pptm, doc, xls et ppt sur place.\n" + usage[strings.Index(usage, "Utilisation"):]
			help = strings.ReplaceAll(help, "  alchidocs ", "  alchidocs-bureau ")
			help = strings.Replace(help, "regrouper les fichiers", "regrouper uniquement les images", 1)
			if run.BureauUnavailable != "" {
				help += run.BureauUnavailable + "\n"
			}
		} else {
			help += excelHelp + wordHelp + slideImageHelp
		}
		fmt.Fprint(stdout, help)
		return 0
	case o.version:
		fmt.Fprintf(stdout, "alchidocs %s\n", Version)
		return 0
	}
	if o.excel || o.word || o.pptx || o.image != "" {
		return pdfCommand(o, stdout, stderr)
	}
	opts, optsErr := settings(o)
	opts.Log = o.log
	refuse := func(err error) int {
		if o.watch {
			watch.Refused(opts, err)
		}
		return fail(stderr, err)
	}
	if err := checkWatch(o); err != nil {
		return refuse(err)
	}
	if o.stop {
		if err := watch.Stop(o.in[0]); err != nil {
			return fail(stderr, err)
		}
		// Jusque-là, la marque d'une surveillance tuée ressemble à celle d'une vivante.
		fmt.Fprintln(stdout, "Arrêt demandé : la surveillance s'arrêtera après le document en cours. Si elle a été coupée de force il y a moins de 5 minutes, elle est déjà arrêtée.")
		return 0
	}

	if optsErr != nil {
		return refuse(optsErr)
	}
	if o.watch {
		c, err := watchConfig(o, opts, stdout)
		if err != nil {
			return refuse(err)
		}
		// L'arrêt : le fichier posé par --stop, Ctrl+C, ou le signal que Docker envoie (SIGTERM).
		ctx, stop := watch.NotifyStop(context.Background())
		defer stop()
		var warning bool
		if run.BureauInstalled() {
			c.Options.BureauWarning = &warning
		}
		if err := runWatch(ctx, c); err != nil {
			return fail(stderr, err)
		}
		if warning {
			return 1
		}
		return 0
	}
	res, err := run.Execute(context.Background(), opts)
	if err != nil {
		return fail(stderr, err)
	}

	if o.json {
		return printJSON(stdout, stderr, res, res.ExitCode())
	}
	out, err := filepath.Abs(opts.Out)
	if err != nil {
		out = opts.Out
	}
	fmt.Fprint(stdout, run.Bilan(res, out))
	return res.ExitCode()
}

func printJSON(stdout, stderr io.Writer, res any, code int) int {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(res)
	if err == nil {
		_, err = stdout.Write(escapeNonASCII(b.String()))
	}
	if err != nil {
		return fail(stderr, fmt.Errorf("Le résultat n'a pas pu être écrit : %w", err))
	}
	return code
}

// checkWatch refuse les options qui ne vont pas avec --watch ou --stop, ou pas sans.
func checkWatch(o options) error {
	switch {
	case o.images && o.allowPDF || o.stop && (o.images || o.bureau):
		return errors.New("Options incompatibles avec le mode demandé.")
	case o.watch && o.stop:
		return errors.New("Les options --watch et --stop ne vont pas ensemble.")
	case o.allowPDF && (o.watch || o.stop):
		return errors.New("--allow-pdf est réservé à une conversion CLI ponctuelle.")
	case o.stop:
		if len(o.in) != 1 || o.ocr || o.json || o.out+o.done+o.errors+o.report+o.group+o.quality+o.every+o.settle+o.log != "" {
			return errors.New("L'option --stop ne va qu'avec --in, une seule fois.")
		}
	case o.watch:
		if len(o.in) != 1 {
			return errors.New("Donnez avec --in le dossier à surveiller, et un seul.")
		}
		if o.json {
			return errors.New("L'option --json ne va pas avec --watch.")
		}
	default:
		for _, f := range []struct{ name, value string }{{"--every", o.every}, {"--settle", o.settle}, {"--log", o.log}} {
			if f.value != "" {
				return fmt.Errorf("L'option %s ne va qu'avec --watch.", f.name)
			}
		}
	}
	return nil
}

// watchConfig rend les réglages de la surveillance, ou ce qui y manque.
func watchConfig(o options, opts run.Options, stdout io.Writer) (watch.Config, error) {
	c := watch.Config{Options: opts, Version: Version, Stdout: stdout, MemoryCapped: MemoryCapped}
	// Sans eux, chaque regard convertirait à nouveau les mêmes fichiers.
	if opts.Done == "" {
		return c, errors.New("Indiquez le dossier des originaux convertis avec --done.")
	}
	if opts.Errors == "" {
		return c, errors.New("Indiquez le dossier des fichiers non convertis avec --errors.")
	}
	var err error
	if c.Every, err = seconds("--every", o.every, 30, 5); err != nil {
		return c, err
	}
	c.Settle, err = seconds("--settle", o.settle, 120, 0)
	return c, err
}

// seconds lit une durée en secondes, au moins least, au plus un jour.
func seconds(name, value string, byDefault, least int) (time.Duration, error) {
	const most = 86400
	n := byDefault
	if value != "" {
		var err error
		if n, err = strconv.Atoi(value); err != nil || n < least || n > most {
			return 0, fmt.Errorf("Valeur invalide pour %s : %s (un nombre de secondes, de %d à %d).", name, value, least, most)
		}
	}
	return time.Duration(n) * time.Second, nil
}

// escapeNonASCII écrit \uXXXX à la place de tout caractère non ASCII d'un JSON :
// un script le lit alors juste sous n'importe quelle page de codes.
func escapeNonASCII(text string) []byte {
	b := make([]byte, 0, len(text))
	for _, r := range text {
		if r < 0x80 {
			b = append(b, byte(r))
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			b = fmt.Appendf(b, `\u%04x`, u)
		}
	}
	return b
}

// settings rend ce que disent les options, et elles seules : alchidocs.ini ne sert
// qu'au double-clic. Sinon, qui peut le poser à côté du programme détournerait les
// fichiers d'un flux.
func settings(o options) (run.Options, error) {
	opts := run.Options{
		In:          o.in,
		Out:         o.out,
		Done:        o.done,
		Errors:      o.errors,
		Report:      o.report,
		OCR:         o.ocr,
		Group:       o.group != "no",
		Quality:     imgload.Light,
		ImagesOnly:  !o.allowPDF && (!run.BureauInstalled() || o.images),
		RefusePDF:   !o.allowPDF && run.BureauInstalled() && !o.images,
		LimitInputs: true,
	}
	if o.quality == "original" {
		opts.Quality = imgload.Original
	}

	if len(opts.In) == 0 {
		return opts, errors.New("Indiquez les fichiers ou le dossier à convertir avec --in.")
	}
	if opts.Out == "" {
		return opts, errors.New("Indiquez le dossier de sortie avec --out.")
	}
	return opts, nil
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, run.Visible(err.Error()))
	return 2
}
