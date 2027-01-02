// Package conversion exposes one read-only route catalogue for Alchidocs.
// A capability description is not an authorization or a proof of input identity.
package conversion

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"

	"alchidocs/internal/imgload"
	"alchidocs/internal/office"
	"alchidocs/internal/run"
)

const Schema = "alchidocs.capabilities/1"

// L’aide et le catalogue décrivent les mêmes essais.
const (
	WordObjective = "Objectif : même page, même ligne, même texte."
	WordFormat    = "Le document utilise Times New Roman. Les signes absents de cette police (☐, →, emoji) prennent une police de symboles de Windows. Les liens internes et les signets ne sont pas repris."
	WordEvidence  = "Le 02/01/2027, 19 PDF fictifs produits avec Edge, LibreOffice et Microsoft Word ont été convertis en DOCX (57 pages). Microsoft Word pour Windows (version 16.0.14334) a ouvert ces documents sans réparation et les a réenregistrés en PDF. 1 908 lignes sur 1 909 ont gardé la même page, le même rang et le même texte. La dernière est un titre écrit avec une police Type3, remplacé par des □ et signalé dans le bilan. Ces résultats ne valent que pour ces exemples. Les PDF produits sur Mac n’ont pas été essayés."
	ExcelEvidence = "Le 02/01/2027, les essais ont porté sur 18 PDF quadrillés fictifs produits avec LibreOffice, Microsoft Edge et ReportLab, plus six PDF quadrillés produits avec Microsoft Excel. Toutes les cases ont été comparées à la source, sans écart sur ces exemples. Les PDF produits sur Mac n’ont pas été essayés."
	ExcelSheets   = "Chaque tableau reconnu donne une feuille. Les parties d’un même tableau sur plusieurs pages sont réunies quand leur première rangée est répétée et que les colonnes concordent. Ce titre répété n’est retiré que si sa police le distingue des données, sinon il reste dans la feuille."
)

type State string

const (
	Legacy    State = "legacy_available"
	Available State = "available"
	Preflight State = "preflight_only"
	Lab       State = "laboratory_only"
	Blocked   State = "unavailable"
)

type Capability struct {
	Input       string `json:"input"`
	Output      string `json:"output"`
	Mode        string `json:"mode"`
	State       State  `json:"state"`
	Operational bool   `json:"operational"`
	Engine      string `json:"engine"`
	Version     string `json:"version"`
	Evidence    string `json:"evidence"`
	Limits      string `json:"limits"`
	EntryPoint  string `json:"entry_point,omitempty"`
}

type Catalogue struct {
	Schema             string       `json:"schema"`
	Routes             []Capability `json:"routes"`
	MaxBatchEntries    int          `json:"max_batch_entries_legacy"`
	NewRoutesEnabled   bool         `json:"new_routes_enabled"`
	LaboratoryWorker   string       `json:"laboratory_worker_image_id"`
	LaboratoryEvidence string       `json:"laboratory_worker_evidence"`
	Note               string       `json:"note"`
}

// Snapshot derives availability from code qualified in this candidate, never
// from environment, a file-extension alone, or a request-provided assertion.
func Snapshot() Catalogue {
	routes := []Capability{}
	for _, in := range []string{"jpeg", "png", "heic", "tiff", "bmp", "gif", "webp"} {
		if !imgload.Supported("." + in) {
			continue
		}
		routes = append(routes, Capability{Input: in, Output: "pdf", Mode: "pdf", State: Legacy, Operational: true,
			Engine: "moteur Go historique (imgload + pdfout)", Version: "public-source-preview", Evidence: "Tests de source; validation locale requise",
			Limits: "Image uniquement; contenu reconnu par le decodeur. PDF existant non nettoye. Le decodeur synchrone ne fournit pas de hard-timeout. Pilote professionnel exige ACL, watchdog et revue IT.", EntryPoint: "alchidocs --in <image> --out <dossier>"})
	}
	other := []string{"docx", "xlsx", "pptx", "odt", "ods", "odp", "txt", "rtf", "csv"}
	if run.BureauInstalled() {
		other = other[1:]
		for _, in := range strings.Split(run.BureauFormats, ", ") {
			route := Capability{Input: in, Output: "pdf", Mode: "pdf", State: Blocked, Engine: "topdf", Version: "0.2.2", Evidence: "Essais fictifs, diffusion suspendue", Limits: run.BureauUnavailable}
			if run.BureauReady() {
				route.Operational = true
				route.State = "experimental"
				route.Limits = "Windows, 20 Mio, macros non exécutées, rendu à vérifier."
				route.EntryPoint = "alchidocs-bureau --bureau --in <document> --out <dossier>"
			}
			routes = append(routes, route)
		}
	}
	for _, in := range other {
		if _, err := office.PlanFor("fixture." + in); err != nil {
			continue
		}
		gate := office.ConversionDisponible()
		state := Blocked
		if gate == nil {
			state = Blocked
		}
		routes = append(routes, Capability{Input: in, Output: "pdf", Mode: "pdf", State: state,
			Engine: "LibreOffice via worker Docker epingle (laboratoire)", Version: "non distribue", Evidence: "Moteur externe non fourni; gate de production fail-closed", EntryPoint: "",
			Limits: "PDF aplati, image par page. Qualification locale synthetique uniquement; host Docker non isole, volume sans quota dur. Aucun flux normal ou professionnel autorise."})
	}
	for _, out := range []string{"png", "jpeg"} {
		if !run.BureauInstalled() {
			r := Capability{Input: "pdf", Output: out, Mode: "visual", State: Blocked, Engine: "Windows.Data.Pdf", Version: "Windows", Evidence: "Rendu dans l’auxiliaire Windows", Limits: "Windows uniquement. Une image par page, 72 à 600 ppp, 150 par défaut. PDF non chiffré, 128 Mio, 200 pages, 40 millions de pixels par page au maximum."}
			if runtime.GOOS == "windows" {
				r.State, r.Operational = Available, true
				r.EntryPoint = "alchidocs --" + out + " --in <PDF ou dossier> --out <dossier> [--dpi 150]"
			}
			routes = append(routes, r)
			continue
		}
		routes = append(routes, Capability{Input: "pdf", Output: out, Mode: "visual", State: Blocked,
			Engine: "Poppler via worker Docker epingle", Version: "non distribue", Evidence: "Moteur externe non fourni", Limits: "Rendu raster seulement. PDF 16 Mio, 20 pages, 1800 px, 120 s. Hote Docker non isole, volume sans quota dur. Documents fictifs de confiance uniquement.", EntryPoint: ""})
	}
	routes = append(routes, Capability{Input: "pdf", Output: "txt", Mode: "text", State: Blocked,
		Engine: "Poppler + Tesseract via worker Docker epingle", Version: "non distribue", Evidence: "Moteur externe non fourni", Limits: "OCR approximatif; texte par page/agrege, pas de structure ni chiffres certifies. Hote Docker non isole, volume sans quota dur.", EntryPoint: ""})
	const scans = "Scans conservés en images, texte non lu. Secours à 200 ppp sous Windows uniquement. Plafonds de 40 millions de pixels par rendu et 500 millions de pixels cumulés par document."
	if !run.BureauInstalled() {
		routes = append(routes, Capability{Input: "pdf", Output: "pptx", Mode: "editable", State: Available, Operational: true, Engine: "word", Version: "public-source-preview", EntryPoint: "alchidocs --pptx --in <PDF ou dossier> --out <dossier>", Evidence: "Reconstruction des diapositives à partir du PDF", Limits: "Une diapositive par page. " + scans + " Vérifier la mise en page. PDF non chiffré, 128 Mio et 200 pages au maximum."})
	} else {
		routes = append(routes, Capability{Input: "pdf", Output: "pptx", Mode: "visual", State: Blocked, Engine: "Reconstruction de pages raster", Version: "public-source-preview", EntryPoint: "alchidocs-reconstruction (laboratoire distinct)", Evidence: "Reconstruction sur manifestes raster de PDF fictifs", Limits: "Une image par page, visuel non editable; provenance et integrite a verifier. Pas de conversion directe de PDF non fiable."})
	}
	if !run.BureauInstalled() {
		routes = append(routes, Capability{Input: "pdf", Output: "docx", Mode: "editable", State: Available, Operational: true,
			Engine: "word", Version: "public-source-preview", EntryPoint: "alchidocs --word --in <PDF ou dossier> --out <dossier>",
			Evidence: WordEvidence,
			Limits:   WordObjective + " " + WordFormat + " Pas de copie graphique exacte ni d’OCR. " + scans + " Consulter les omissions du bilan. PDF non chiffré, 128 Mio et 200 pages au plus, refus possible selon la complexité."})
	} else {
		routes = append(routes, Capability{Input: "pdf", Output: "docx", Mode: "editable", State: Blocked, Engine: "Reconstruction de texte OCR", Version: "public-source-preview", EntryPoint: "alchidocs-reconstruction (laboratoire distinct)", Evidence: "DOCX sur manifeste OCR de PDF fictif", Limits: "Texte editable reconstruit, pas de restitution exacte de mise en page, styles, signatures ou tableaux. Relecture humaine indispensable. Pas de conversion directe de PDF non fiable."})
	}
	for _, out := range []string{"xlsx", "csv"} {
		if out == "xlsx" && !run.BureauInstalled() {
			routes = append(routes, Capability{Input: "pdf", Output: out, Mode: "editable", State: Available, Operational: true,
				Engine: "tableau", Version: "public-source-preview", EntryPoint: "alchidocs --excel --in <PDF ou dossier> --out <dossier>",
				Evidence: ExcelEvidence,
				Limits:   "Vrai texte et quadrillage nécessaires. Pas de scans ni d’OCR. " + ExcelSheets + " Les tableaux peuvent être partiels ou refusés. Vérifier les chiffres et les colonnes avant usage."})
			continue
		}
		routes = append(routes, Capability{Input: "pdf", Output: out, Mode: "editable", State: Blocked, Engine: "Reconstruction de tableaux attestes", Version: "public-source-preview", EntryPoint: "alchidocs-reconstruction (laboratoire distinct)", Evidence: "Tableaux fictifs attestes, fichiers ouverts et controles", Limits: "Uniquement tables et cellules provenant d'une verification humaine de la version exacte, aucune inference OCR de chiffre, formule ou table. Une attestation fournie par le client ne suffit pas."})
	}
	routes = append(routes, Capability{Input: "pdf", Output: "tables-candidates", Mode: "text", State: Blocked, Engine: "Extraction native de candidats, worker Docker", Version: "non distribue", Evidence: "Moteur non fourni; candidats non verifies seulement", Limits: "Couche texte native, aucune OCR de tableau, aucune validation de cellule, aucun export XLSX/CSV. Revue humaine obligatoire.", EntryPoint: ""})
	if !run.BureauInstalled() {
		for _, r := range routes {
			if r.Input != "pdf" || !r.Operational {
				continue
			}
			switch r.Output {
			case "docx":
				r.Output = "odt"
				r.Evidence = "Le 02/01/2027, 19 PDF fictifs (57 pages) ont été convertis en ODT. Dans les rendus de LibreOffice et de Microsoft Word pour Windows, 1 908 lignes sur 1 909 ont gardé la même page, le même rang et le même texte. Le bilan a signalé la ligne en police Type3. Ces résultats ne valent que pour ces exemples."
			case "xlsx":
				r.Output = "ods"
				r.Evidence = "Le 02/01/2027, 24 PDF quadrillés ont été convertis en ODS. Après ouverture dans LibreOffice et Microsoft Excel, toutes les cases correspondaient au PDF. Ces résultats ne valent que pour ces exemples."
			default:
				continue
			}
			r.EntryPoint = "alchidocs --" + r.Output + " --in <PDF ou dossier> --out <dossier>"
			r.Limits = "OpenDocument 1.3. " + r.Limits
			routes = append(routes, r)
		}
	}
	c := Catalogue{Schema: Schema, Routes: routes, MaxBatchEntries: 1000, NewRoutesEnabled: true, LaboratoryWorker: "non distribue", LaboratoryEvidence: "Aucun moteur externe fourni dans ce snapshot.", Note: "Catalogue de consultation. PDF vers Word, Excel, ODT, ODS, PowerPoint ou images (Windows) en conversion ponctuelle uniquement, hors MCP et surveillance. Les routes de laboratoire restent indisponibles."}
	if run.BureauInstalled() {
		c.NewRoutesEnabled = run.BureauReady()
		c.LaboratoryEvidence = "Moteurs externes indisponibles."
		c.Note = run.BureauLabel + ". " + run.BureauUnavailable
	}
	return c
}

func normalizeFormat(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "jpg", "jfif":
		return "jpeg"
	case "tif":
		return "tiff"
	case "heif":
		return "heic"
	case "ocr-txt":
		return "txt"
	}
	return v
}

type RoutePlan struct {
	Schema          string     `json:"schema"`
	Route           Capability `json:"route"`
	InputInspection string     `json:"input_inspection"`
	CanExecute      bool       `json:"can_execute"`
	Converted       bool       `json:"converted"`
	Outputs         []string   `json:"outputs"`
	Note            string     `json:"note"`
}

// PlanForDeclaredFormats performs no filesystem operation, does not trust a
// claimed format as actual inspection, and never returns execution authority.
func PlanForDeclaredFormats(input, output, mode string) (RoutePlan, bool) {
	input, output, mode = normalizeFormat(input), normalizeFormat(output), strings.ToLower(strings.TrimSpace(mode))
	for _, c := range Snapshot().Routes {
		if c.Input == input && c.Output == output && c.Mode == mode {
			return RoutePlan{Schema: Schema, Route: c, InputInspection: "none_declared_formats_only", CanExecute: false, Converted: false, Outputs: []string{}, Note: "Plan consultatif : formats declares, aucun fichier lu, aucun resultat produit. La qualification des fichiers, la confirmation et la politique d'execution restent distinctes."}, true
		}
	}
	return RoutePlan{}, false
}

// HandleCLI reserves exact first-token commands. A malformed consultation is
// refused instead of falling through to the historical conversion path.
func HandleCLI(args []string, stdout, stderr io.Writer) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	bad := func(msg string) (bool, int) { fmt.Fprintln(stderr, msg); return true, 2 }
	switch args[0] {
	case "--capabilities":
		if len(args) != 1 {
			return bad("--capabilities ne prend aucun autre argument.")
		}
		if err := enc.Encode(Snapshot()); err != nil {
			return bad("Catalogue non ecrit.")
		}
		return true, 0
	case "--plan":
		if len(args) != 4 {
			return bad("Utilisation : --plan <format-entree> <format-sortie> <pdf|visual|text|editable>. Aucun fichier lu.")
		}
		p, ok := PlanForDeclaredFormats(args[1], args[2], args[3])
		if !ok {
			return bad("Route inconnue ou non prise en charge ; aucun fichier lu.")
		}
		if err := enc.Encode(p); err != nil {
			return bad("Plan non ecrit.")
		}
		if !p.Route.Operational {
			return true, 1
		}
		return true, 0
	default:
		return false, 0
	}
}
