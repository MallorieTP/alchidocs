// Package ui exposes a read-only projection of the common conversion catalogue
// to the Windows dialog. Only its already-existing image workflow can execute.
package ui

import (
	"fmt"
	"slices"

	"alchidocs/internal/conversion"
)

type nativeMode struct {
	label, note string
	legacy      bool
}

const legacyModeIndex = 0

// nativeModes does not open files or probe engines. New operational routes in a
// future catalogue still cannot open the old CLI commit path. The native adapter
// has no implementation of new execution, so it remains blocked even if the
// catalogue state changes. A separate qualified executor/confirmation is needed.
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
	l := nativeMode{"Images → PDF (historique)", "Images seulement. Les originaux réussis sont rangés dans Traités ; le dossier Erreurs est utilisé selon les réglages. Les PDF reçus restent en place.", legacy}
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
		{"PDF → Word modifiable", "Reconstruction éditable approximative, mise en page à contrôler.", fromPDF("editable", "docx")},
		{"PDF → Excel / CSV modifiable", "Uniquement table vérifiée : cellules à contrôler, aucune formule inventée.", fromPDF("editable", "xlsx", "csv")},
	}
	modes := []nativeMode{l}
	for _, g := range groups {
		count := 0
		if valid {
			for _, route := range c.Routes {
				if g.match(route) {
					count++
				}
			}
		}
		status := "Aucune capacité recensée dans le catalogue."
		if count > 0 {
			status = fmt.Sprintf("%d capacité(s) recensée(s), nouveau moteur non relié.", count)
		}
		modes = append(modes, nativeMode{g.label + " (indisponible)", status + " " + g.note + " Aucun fichier lu ou déplacé dans ce choix. Réglages historiques désactivés.", false})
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
	return index == legacyModeIndex && nativeModeAt(modes, index).legacy
}
