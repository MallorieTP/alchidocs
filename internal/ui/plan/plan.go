// Package plan builds a read-only conversion intention for the UI. It is not
// an I/O or converter: only an isolated qualified executor may bind it to a
// checked file identity and authorize creation. No legacy behavior is changed.
package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
)

type Direction string

const (
	ToPDF   Direction = "to_pdf"
	FromPDF Direction = "from_pdf"
)

type Mode string

const (
	PDF      Mode = "pdf"
	Visual   Mode = "visual"
	Text     Mode = "text"
	Editable Mode = "editable"
)

type Readiness string

const (
	Unavailable Readiness = "unavailable"
	Validated   Readiness = "validated"
)

// Capability is supplied by the application's reviewed registry, never by the
// browser request, extension alone, or engine self-report. Evidence may only
// attest the exact mode and an exact version in the intended environment.
type Capability struct {
	Input    string    `json:"input"`
	Output   string    `json:"output"`
	Mode     Mode      `json:"mode"`
	State    Readiness `json:"state"`
	Engine   string    `json:"engine"`
	Version  string    `json:"version,omitempty"`
	Evidence string    `json:"evidence,omitempty"`
	Reason   string    `json:"reason"`
}

// Source.ShowName is display-only. Source.ID is an opaque selection handle
// assigned by the trusted caller, not an arbitrary path. Format must have been
// determined via input inspection, not by using this model as a file sniffer.
type Source struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Format string `json:"format"`
}
type Target struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type Choice struct {
	Direction Direction `json:"direction"`
	Mode      Mode      `json:"mode"`
	Output    string    `json:"output"`
	ID        string    `json:"target_id"`
	SourceIDs []string  `json:"source_ids"`
}
type Item struct {
	Source   Source    `json:"source"`
	State    Readiness `json:"state"`
	Engine   string    `json:"engine,omitempty"`
	Version  string    `json:"version,omitempty"`
	Evidence string    `json:"evidence,omitempty"`
	Reason   string    `json:"reason"`
}
type Review struct {
	Choice          Choice   `json:"choice"`
	Target          Target   `json:"target"`
	Items           []Item   `json:"items"`
	Problems        []string `json:"problems"`
	IntentDigest    string   `json:"intent_digest,omitempty"`
	CanReview       bool     `json:"can_review"`
	CapabilityReady bool     `json:"capability_ready"`
	CanExecute      bool     `json:"can_execute"`
	Safety          string   `json:"safety"`
	Fidelity        string   `json:"fidelity"`
}

const keep = "Aucun original déplacé ou modifié par ce plan. Pas d’écrasement ni rangement automatique des erreurs."

func allowedOutput(d Direction, m Mode, f string) bool {
	if d == ToPDF {
		return m == PDF && f == "pdf"
	}
	if d != FromPDF {
		return false
	}
	switch m {
	case Visual:
		return slices.Contains([]string{"png", "jpeg", "pptx"}, f)
	case Text:
		return f == "txt"
	case Editable:
		return slices.Contains([]string{"docx", "xlsx", "odt", "ods", "pptx", "csv"}, f)
	}
	return false
}
func fidelity(m Mode, output string) string {
	switch m {
	case PDF:
		return "Document PDF, rendu à vérifier. Selon la source, le texte peut rester sélectionnable ; aucune perfection de mise en page garantie."
	case Visual:
		return "Une image par page : conserve l’apparence, texte non modifiable, pas de structure de tableau."
	case Text:
		return "Texte extrait ou OCR approximatif : relecture nécessaire, mise en page non conservée."
	case Editable:
		if output == "pptx" {
			return "Une diapositive par page. Texte modifiable, scans en images sans OCR. Vérifier la mise en page."
		}
		if output == "xlsx" || output == "ods" || output == "csv" {
			return "Tableau explicitement vérifié uniquement ; cellules à contrôler, aucune formule reconstituée. Ne convertit pas un PDF arbitraire en table fiable."
		}
		return "Texte reconstruit modifiable, structure et mise en page approximatives ; relecture nécessaire."
	default:
		return "Mode non reconnu."
	}
}
func canonical(v string) bool {
	if len(v) == 0 || len(v) > 40 {
		return false
	}
	for _, ch := range v {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') {
			return false
		}
	}
	return true
}

// Prepare is intentionally pure and never returns CanExecute=true. It matches
// exact capabilities against a trusted inventory of selections. A future adapter
// must re-open the file by safe handle, verify identity, scope, fingerprint and
// no-overwrite target, bind a fresh explicit confirmation and invoke only the
// matching validated engine in a qualified sandbox. Digest is UI intention,
// not cryptographic proof of file identity or a permission grant.
func Prepare(c Choice, sources []Source, targets []Target, capabilities []Capability) Review {
	r := Review{Choice: c, Items: []Item{}, Problems: []string{}, Safety: keep, Fidelity: fidelity(c.Mode, c.Output)}
	r.Choice.SourceIDs = append([]string(nil), c.SourceIDs...)
	if !allowedOutput(c.Direction, c.Mode, c.Output) {
		r.Problems = append(r.Problems, "Direction, mode ou format de sortie incompatible.")
	}
	if len(c.SourceIDs) == 0 || len(c.SourceIDs) > 1000 {
		r.Problems = append(r.Problems, "Sélectionnez de 1 à 1 000 fichiers d’une même intention de conversion.")
		return r
	}
	var found int
	for _, t := range targets {
		if t.ID == c.ID && t.ID != "" {
			r.Target = t
			found++
		}
	}
	if found != 1 {
		r.Problems = append(r.Problems, "Destination autorisée non sélectionnée.")
	}
	seen := map[string]bool{}
	for _, id := range c.SourceIDs {
		if seen[id] || id == "" {
			r.Problems = append(r.Problems, "Sélection vide ou répétée.")
			continue
		}
		seen[id] = true
		if id == c.ID {
			r.Problems = append(r.Problems, "Source et destination ne peuvent pas être identiques.")
		}
		var source Source
		n := 0
		for _, s := range sources {
			if s.ID == id {
				source = s
				n++
			}
		}
		if n != 1 || !canonical(source.Format) || source.Name == "" {
			r.Problems = append(r.Problems, "Une source est absente ou son format inspecté est inconnu.")
			continue
		}
		item := Item{Source: source, State: Unavailable, Reason: "Aucun moteur qualifié pour ce format et ce mode."}
		validDirection := (c.Direction == ToPDF && source.Format != "pdf") || (c.Direction == FromPDF && source.Format == "pdf")
		if !validDirection {
			item.Reason = "Format incompatible avec ce sens de conversion ; le fichier reste en place."
			r.Items = append(r.Items, item)
			continue
		}
		var matched Capability
		count := 0
		for _, cap := range capabilities {
			if cap.Input == source.Format && cap.Output == c.Output && cap.Mode == c.Mode {
				count++
				matched = cap
			}
		}
		if count == 1 {
			item.Engine, item.Version, item.Evidence = matched.Engine, matched.Version, matched.Evidence
			if matched.State == Validated && matched.Engine != "" && matched.Version != "" && matched.Evidence != "" && allowedOutput(c.Direction, c.Mode, c.Output) {
				item.State = Validated
				item.Reason = matched.Reason
				if item.Reason == "" {
					item.Reason = "Capacité qualifiée pour ce contexte seulement."
				}
			} else if matched.State == Unavailable && matched.Reason != "" {
				item.Reason = matched.Reason
			}
		} else if count > 1 {
			item.Reason = "Catalogue de moteurs ambigu ; exécution interdite."
		}
		r.Items = append(r.Items, item)
	}
	r.CanReview = len(r.Problems) == 0 && len(r.Items) > 0
	r.CapabilityReady = r.CanReview
	for _, i := range r.Items {
		if i.State != Validated {
			r.CapabilityReady = false
		}
	}
	if r.CanReview {
		payload, _ := json.Marshal(struct {
			Choice Choice
			Target Target
			Items  []Item
		}{r.Choice, r.Target, r.Items})
		digest := sha256.Sum256(payload)
		r.IntentDigest = hex.EncodeToString(digest[:])
	}
	// This module does not own I/O or confirmation. No ready capability is enough
	// to enable conversion from this standalone preview.
	r.CanExecute = false
	return r
}

// DemoCatalogue lists exact compatibility, never a production access grant. The
// existing legacy image-to-PDF workflow is separate. Integrating a preserving
// workflow and new providers requires review, not a change to this list alone.
func DemoCatalogue() []Capability {
	var caps []Capability
	add := func(inputs []string, out string, mode Mode, engine, version, reason string) {
		for _, in := range inputs {
			caps = append(caps, Capability{Input: in, Output: out, Mode: mode, State: Unavailable, Engine: engine, Version: version, Reason: reason})
		}
	}
	add([]string{"jpg", "jpeg", "jfif", "png", "heic", "heif", "tif", "tiff", "bmp", "gif", "webp"}, "pdf", PDF, "Alchidocs existant (images)", "P0", "Conversion images→PDF historique distincte ; conservation sans déplacement et nouvelle interface non reliées.")
	add([]string{"docx", "xlsx", "pptx", "odt", "ods", "odp", "txt", "rtf", "csv"}, "pdf", PDF, "LibreOffice local", "26.8.3.1", "Prototype Office : isolation d’exécution, inspection de sortie et intégration restent à qualifier.")
	for _, out := range []string{"png", "jpeg"} {
		add([]string{"pdf"}, out, Visual, "Poppler local", "", "Prototype raster ; isolation PDF et intégration restent à qualifier.")
	}
	add([]string{"pdf"}, "txt", Text, "Tesseract local + extraction", "", "Prototype OCR/extraction ; isolation et qualité restent à qualifier.")
	add([]string{"pdf"}, "pptx", Visual, "Reconstruction Office", "", "Une image par page ; prototype séparé non intégré.")
	add([]string{"pdf"}, "docx", Editable, "Reconstruction Office", "", "Texte modifiable, mise en page approximative ; prototype séparé non intégré.")
	for _, out := range []string{"xlsx", "csv"} {
		add([]string{"pdf"}, out, Editable, "Reconstruction Office", "", "Uniquement table vérifiée, type des cellules explicite ; prototype séparé non intégré.")
	}
	return caps
}

func DemoSources() []Source {
	return []Source{{"photo", "photo-temoin.png", "png"}, {"doc", "courrier-temoin.docx", "docx"}, {"table", "tableau-temoin.xlsx", "xlsx"}, {"slides", "presentation-temoin.pptx", "pptx"}, {"scan", "scan-temoin.pdf", "pdf"}, {"old", "ancien-document.doc", "doc"}, {"unknown", "format-inconnu.bin", "bin"}}
}
func DemoTargets() []Target {
	return []Target{{"destination-demo", "Dossier de sortie fictif (nouveau dossier)"}}
}
func (r Review) Summary() string {
	if !r.CanReview {
		return "Plan incomplet."
	}
	if !r.CapabilityReady {
		return fmt.Sprintf("%d fichier(s) examiné(s). Moteur non relié ou incompatible : aucune conversion autorisée.", len(r.Items))
	}
	return "Capacités qualifiées dans le registre ; exécution non reliée à cette interface de préparation."
}
