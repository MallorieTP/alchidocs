package conversion

import "alchidocs/internal/ui/plan"

// PreviewCapabilities supplies the pure UI with the same trusted route metadata
// as the CLI. Even legacy conversions are not wired into the new preserving UI:
// the historical workflow may move originals, so no UI capability is ready.
func PreviewCapabilities() []plan.Capability {
	out := []plan.Capability{}
	for _, c := range Snapshot().Routes {
		reason := c.Limits
		if c.Operational && c.Output == "docx" {
			reason = "Disponible avec --word, hors de ce plan. " + reason
		} else if c.Operational && c.Output == "xlsx" {
			reason = "Disponible avec --excel, hors de ce plan. " + reason
		} else if c.Operational && c.Input == "pdf" {
			reason = "Disponible avec --" + c.Output + ", hors de ce plan. " + reason
		} else if c.Operational {
			reason = "Disponible par le flux images→PDF historique distinct, pas par ce plan conservant les originaux. " + reason
		}
		p := plan.Capability{Input: c.Input, Output: c.Output, Mode: plan.Mode(c.Mode), State: plan.Unavailable, Engine: c.Engine, Version: c.Version, Evidence: c.Evidence, Reason: reason}
		out = append(out, p)
		// The real inspection boundary should emit canonical names. Accept
		// only explicit historical aliases in trusted inventory metadata.
		if c.Output == "pdf" && c.Operational {
			for _, alias := range map[string][]string{"jpeg": {"jpg", "jfif"}, "heic": {"heif"}, "tiff": {"tif"}}[c.Input] {
				p.Input = alias
				out = append(out, p)
			}
		}
	}
	return out
}
