//go:build ignore

// Compiler ce fichier seul depuis le module bureau.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func main() {
	api.DisableConfigDir()
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	f, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	dims, err := api.PageDims(context.Background(), f, conf)
	if err != nil || len(dims) == 0 {
		fmt.Fprintln(os.Stderr, "Lecture des pages impossible.")
		os.Exit(1)
	}
	var pages [][2]float64
	for _, d := range dims {
		pages = append(pages, [2]float64{d.Width, d.Height})
	}
	if err := json.NewEncoder(os.Stdout).Encode(pages); err != nil {
		os.Exit(1)
	}
}
