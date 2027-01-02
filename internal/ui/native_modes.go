// Package ui présente les conversions disponibles dans cet exécutable.
package ui

import (
	"fmt"
	"slices"

	"alchidocs/internal/cli"
	"alchidocs/internal/conversion"
	"alchidocs/internal/run"
)

type nativeMode struct {
	label, note string
	legacy      bool
	excel, word bool
}

const legacyModeIndex = 0
const excelModeIndex = 5
const wordModeIndex = excelModeIndex + 1

// Les métadonnées du catalogue seules ne peuvent pas activer un moteur.
func nativeModes(c conversion.Catalogue) []nativeMode {
	valid := c.Schema == conversion.Schema
	imageFormats := []string{"jpeg", "png", "heic", "tiff", "bmp", "gif", "webp"}
	legacy := false
	if valid {
		seen := map[string]bool{}
		for _, route := range c.Routes {
			if route.Output != "pdf" || route.Mode != "pdf" || !slices.Contains(imageFormats, route.Input) {
				continue
			}
			if seen[route.Input] {
				legacy = false
				break
			}
			seen[route.Input] = true
			if route.State == conversion.Legacy && route.Operational {
				legacy = true
			}
		}
	}
	l := nativeMode{label: "Images → PDF (historique)", note: "Images seulement. Les originaux réussis sont rangés dans Traités ; le dossier Erreurs est utilisé selon les réglages. Les PDF reçus restent en place.", legacy: legacy}
	if !legacy {
		l.label = "Images → PDF (catalogue indisponible)"
		l.note = "Le catalogue ne confirme pas le mode historique. Aucune conversion possible."
	}
	type group struct {
		label, note string
		match       func(conversion.Capability) bool
	}
	fromPDF := func(mode string, formats ...string) func(conversion.Capability) bool {
		return func(r conversion.Capability) bool {
			return r.Input == "pdf" && r.Mode == mode && slices.Contains(formats, r.Output)
		}
	}
	groups := []group{
		{"Bureautique → PDF", "Word, Excel, PowerPoint et formats ouverts ; isolation moteur non qualifiée.", func(r conversion.Capability) bool {
			return r.Output == "pdf" && r.Mode == "pdf" && r.Input != "pdf" && !slices.Contains(imageFormats, r.Input)
		}},
		{"PDF → images (PNG/JPEG)", "Rendu visuel par page, texte non modifiable.", fromPDF("visual", "png", "jpeg")},
		{"PDF → PowerPoint visuel", "Une image par diapositive, non modifiable.", fromPDF("visual", "pptx")},
		{"PDF → texte / OCR", "Texte extrait ou OCR approximatif, relecture nécessaire.", fromPDF("text", "txt")},
	}
	if run.BureauInstalled() {
		groups = append(groups,
			group{"PDF → Word modifiable", "Reconstruction éditable approximative, mise en page à contrôler.", fromPDF("editable", "docx")},
			group{"PDF → Excel / CSV modifiable", "Uniquement table vérifiée : cellules à contrôler, aucune formule inventée.", fromPDF("editable", "xlsx", "csv")})
	} else {
		groups = append(groups, group{"PDF → Excel (tableaux)", cli.ExcelNote, fromPDF("editable", "xlsx")},
			group{"PDF → Word (modifiable)", cli.WordNote, fromPDF("editable", "docx")},
			group{"PDF → CSV", "Export CSV non disponible.", fromPDF("editable", "csv")})
	}
	modes := []nativeMode{l}
	for _, g := range groups {
		count := 0
		available := false
		if valid {
			for _, route := range c.Routes {
				if g.match(route) {
					count++
					available = route.State == conversion.Available && route.Operational
				}
			}
		}
		i := len(modes)
		if (i == excelModeIndex || i == wordModeIndex) && !run.BureauInstalled() && c.NewRoutesEnabled && count == 1 && available {
			modes = append(modes, nativeMode{label: g.label, note: g.note, excel: i == excelModeIndex, word: i == wordModeIndex})
			continue
		}
		status := "Aucune capacité recensée dans le catalogue."
		if count > 0 {
			status = fmt.Sprintf("%d capacité(s) recensée(s), nouveau moteur non relié.", count)
		}
		modes = append(modes, nativeMode{label: g.label + " (indisponible)", note: status + " " + g.note + " Aucun fichier lu ou déplacé dans ce choix. Réglages historiques désactivés."})
	}
	if legacy && run.BureauInstalled() {
		modes[1] = nativeMode{label: run.BureauLabel, note: run.BureauFormats + ". Un PDF par Word. Seules les images sont regroupées. Excel, PowerPoint et anciens formats refusés.", legacy: run.BureauReady()}
		if !run.BureauReady() {
			modes[1].note = run.BureauUnavailable
			modes[1].label += " (indisponible)"
		}
	}
	return modes
}

func nativeModeAt(modes []nativeMode, index int) nativeMode {
	if index < 0 || index >= len(modes) {
		return nativeMode{label: "Mode invalide", note: "Mode invalide : conversion désactivée. Aucun fichier ne sera lu."}
	}
	return modes[index]
}
func nativeLegacyAllowed(modes []nativeMode, index int) bool {
	return (index == legacyModeIndex || index == 1 && run.BureauReady()) && nativeModeAt(modes, index).legacy
}
