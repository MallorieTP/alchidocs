package pdfout

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// linkPDF est un PDF d'une page qui porte un lien vers une adresse du web.
var linkPDF = pdfOf(
	"<</Type/Catalog/Pages 2 0 R>>",
	"<</Type/Pages/Count 1/Kids[3 0 R]>>",
	"<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<<>>/Annots[4 0 R]>>",
	"<</Type/Annot/Subtype/Link/Rect[50 700 400 730]/Border[0 0 0]/A<</S/URI/URI(https://suivi.exemple.invalid/colis?id=42)>>>>")

// lookups compte les recherches d'adresse sur le réseau, et les refuse avant qu'elles ne
// quittent la machine.
func lookups(t *testing.T) *atomic.Int32 {
	var n atomic.Int32
	old := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		n.Add(1)
		return nil, errors.New("aucune sortie pendant l'essai")
	}}
	t.Cleanup(func() { net.DefaultResolver = old })
	return &n
}

// Un PDF reçu qui contient des liens ne fait chercher aucune adresse, ni seul, ni réuni :
// son expéditeur saurait sinon qu'il a été traité, et d'où.
func TestBuildSansReseau(t *testing.T) {
	asked := lookups(t)
	for _, sources := range [][]Source{{{PDF: linkPDF}}, {{PDF: linkPDF}, {PDF: linkPDF}}} {
		if n, err := Build(context.Background(), sources, io.Discard); err != nil || n != len(sources) {
			t.Errorf("%d pages, %v", n, err)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("%d recherches d'adresse", n)
	}
}

// Témoin : pdfcpu cherche bien l'adresse du lien quand ses deux réglages le permettent.
// Chacun suffit, seul, à l'en empêcher.
func TestVerrousDuReseau(t *testing.T) {
	asked := lookups(t)
	for _, c := range []struct{ links, offline bool }{{true, false}, {true, true}, {false, false}, {false, true}} {
		asked.Store(0)
		conf := configuration()
		conf.ValidateLinks, conf.Offline = c.links, c.offline
		if _, err := api.PageCount(context.Background(), bytes.NewReader(linkPDF), conf); err != nil {
			t.Error(err)
		}
		if got, want := asked.Load() > 0, c.links && !c.offline; got != want {
			t.Errorf("vérifier les liens %v, hors ligne %v : adresse cherchée %v, attendu %v", c.links, c.offline, got, want)
		}
	}
}
