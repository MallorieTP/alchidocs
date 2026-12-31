package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"time"

	"alchidocs/internal/ocr"
)

type diagnosis struct {
	Version      string `json:"version"`
	System       string `json:"system"`
	MemoryCapped bool   `json:"memory_capped"`
	OCR          bool   `json:"ocr_available"`
	Recognized   string `json:"recognized"`
	Reason       string `json:"reason"`
}

func diagnostic(out io.Writer, asJSON bool) int {
	d := diagnosis{Version: Version, System: runtime.GOOS + "/" + runtime.GOARCH, MemoryCapped: MemoryCapped}
	if !MemoryCapped {
		d.Reason = "essai impossible car le plafond de mémoire du programme n’a pas été posé"
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		text, err := ocr.Diagnose(ctx)
		d.Recognized = text
		d.OCR = err == nil
		if err != nil {
			d.Reason = err.Error()
		}
	}
	var err error
	if asJSON {
		data, e := json.Marshal(d)
		if e != nil {
			return 2
		}
		_, err = out.Write(escapeNonASCII(string(data) + "\n"))
	} else {
		cap := "non posé"
		if d.MemoryCapped {
			cap = "posé"
		}
		status := "indisponible, " + d.Reason
		if d.OCR {
			status = "disponible, texte lu « " + d.Recognized + " »"
		}
		_, err = fmt.Fprintf(out, "Alchidocs %s (%s)\nPlafond de mémoire %s.\nOCR %s.\n", d.Version, d.System, cap, status)
	}
	if err != nil {
		return 2
	}
	if !d.OCR {
		return 1
	}
	return 0
}
