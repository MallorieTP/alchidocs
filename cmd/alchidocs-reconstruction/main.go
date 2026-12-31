package main

import (
	"alchidocs/internal/reconstruction"
	"flag"
	"fmt"
	"os"
)

func main() {
	input := flag.String("input", "", "dossier normalisé d'entrée")
	source := flag.String("source", "source.pdf", "nom simple du PDF source")
	manifest := flag.String("manifest", "manifest.json", "nom simple du manifest d'entrée")
	mode := flag.String("mode", "", "docx, pptx, xlsx, csv")
	out := flag.String("output", "", "nouveau dossier de sortie")
	flag.Parse()
	if e := reconstruction.Run(*input, *source, *manifest, *mode, *out); e != nil {
		fmt.Fprintln(os.Stderr, "Conversion refusée ou incomplète :", e)
		os.Exit(1)
	}
}
