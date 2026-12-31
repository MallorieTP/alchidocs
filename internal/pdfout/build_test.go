package pdfout

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"alchidocs/internal/imgload"
)

func source(t *testing.T, name string) Source {
	t.Helper()
	data, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := imgload.Load(data, imgload.Light)
	if err != nil {
		t.Fatal(err)
	}
	return Source{Pages: pages}
}

func build(t testing.TB, sources ...Source) ([]byte, int) {
	t.Helper()
	var buf bytes.Buffer
	n, err := Build(context.Background(), sources, &buf)
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), n
}

func checkPages(t *testing.T, pdf []byte, want [][2]float64) {
	t.Helper()
	dims, err := api.PageDims(context.Background(), bytes.NewReader(pdf), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(dims) != len(want) {
		t.Fatalf("%d pages, attendu %d", len(dims), len(want))
	}
	for i, d := range dims {
		if math.Abs(d.Width-want[i][0]) > 1 || math.Abs(d.Height-want[i][1]) > 1 {
			t.Errorf("page %d : %.0f×%.0f, attendu %.0f×%.0f", i+1, d.Width, d.Height, want[i][0], want[i][1])
		}
	}
}

var (
	paysage  = [2]float64{842, 595}
	portrait = [2]float64{595, 842}
)

func TestBuildImages(t *testing.T) {
	pdf, n := build(t, source(t, "photo.jpg"), source(t, "tourne.jpg"))
	if n != 2 {
		t.Errorf("Build annonce %d pages, attendu 2", n)
	}
	checkPages(t, pdf, [][2]float64{paysage, portrait})
}

// Chaque image est entière, non déformée et centrée : on lit la matrice « cm »
// qui la place sur la page.
func TestBuildImageEntiereCentreeSansDeformation(t *testing.T) {
	sources := []Source{source(t, "photo.jpg"), source(t, "tourne.jpg"), source(t, "scan.png")}
	pdf, _ := build(t, sources...)
	pages := [][2]float64{paysage, portrait, portrait}
	checkPages(t, pdf, pages)

	cm := regexp.MustCompile(`q ([\d.-]+) ([\d.-]+) ([\d.-]+) ([\d.-]+) ([\d.-]+) ([\d.-]+) cm /\S+ Do Q`)
	seen := 0
	err := api.ExtractContent(context.Background(), bytes.NewReader(pdf), nil, func(r io.Reader, page int) error {
		content, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		m := cm.FindSubmatch(content)
		if m == nil {
			t.Errorf("page %d : pas de placement d'image dans %q", page, content)
			return nil
		}
		var v [6]float64
		for i := range v {
			if v[i], err = strconv.ParseFloat(string(m[i+1]), 64); err != nil {
				return err
			}
		}
		seen++
		w, h, x, y := v[0], v[3], v[4], v[5]
		src := sources[page-1].Pages[0]
		pw, ph := pages[page-1][0], pages[page-1][1]
		ratio := float64(src.Width) / float64(src.Height)
		if v[1] != 0 || v[2] != 0 || w <= 0 || h <= 0 {
			t.Errorf("page %d : image pivotée ou retournée : %v", page, v)
		}
		if math.Abs(w/h-ratio)/ratio > 0.01 {
			t.Errorf("page %d : rapport %.3f, source %.3f", page, w/h, ratio)
		}
		if x < -1 || y < -1 || x+w > pw+1 || y+h > ph+1 {
			t.Errorf("page %d : image hors de la page : %v", page, v)
		}
		if math.Abs(x+w/2-pw/2) > 1 || math.Abs(y+h/2-ph/2) > 1 {
			t.Errorf("page %d : image non centrée : %v", page, v)
		}
		if math.Abs(w-pw) > 1 && math.Abs(h-ph) > 1 {
			t.Errorf("page %d : image non ajustée à la page : %v", page, v)
		}
		return nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if seen != 3 {
		t.Errorf("%d images placées, attendu 3", seen)
	}
}

func TestBuildMelangeImageEtPDF(t *testing.T) {
	recu, _ := build(t, source(t, "photo.jpg"), source(t, "photo.jpg"))
	pdf, n := build(t, source(t, "tourne.jpg"), Source{PDF: recu}, source(t, "scan.png"))
	if n != 4 {
		t.Errorf("Build annonce %d pages, attendu 4", n)
	}
	checkPages(t, pdf, [][2]float64{portrait, paysage, paysage, portrait})
	if err := api.Validate(context.Background(), bytes.NewReader(pdf), nil, nil); err != nil {
		t.Error(err)
	}
}

func TestBuildPDFSeulCopieTelQuel(t *testing.T) {
	recu, _ := build(t, source(t, "photo.jpg"), source(t, "tourne.jpg"))
	pdf, n := build(t, Source{PDF: recu})
	if n != 2 {
		t.Errorf("Build annonce %d pages, attendu 2", n)
	}
	if !bytes.Equal(pdf, recu) {
		t.Error("le PDF reçu a été modifié")
	}
}

// Aucune connexion, et toute image acceptée par imgload tient dans les limites.
func TestConfiguration(t *testing.T) {
	conf := configuration()
	if !conf.Offline || conf.ValidateLinks {
		t.Error("pdfcpu n'est pas hors ligne")
	}
	if l := conf.Limits; l.MaxImagePixels < imgload.MaxPixels || l.MaxImageBytes < 4*imgload.MaxPixels {
		t.Errorf("limites trop basses : %d pixels, %d octets", l.MaxImagePixels, l.MaxImageBytes)
	}
}

// Des en-têtes PNG au-delà de chacune des deux vraies limites de pdfcpu, qui
// refuse sans rien décoder. Build reconnaît ce refus à son texte : cet essai
// échoue si une nouvelle version de pdfcpu en change les mots.
func TestBuildImageTropGrande(t *testing.T) {
	for limit, c := range map[string]struct {
		w, h        int
		depth, kind byte
	}{
		"octets : 196 mégapixels en 16 bits par couleur": {14_000, 14_000, 16, 6},
		"pixels : un peu plus de 200 mégapixels en gris": {20_001, 10_000, 8, 0},
	} {
		ihdr := binary.BigEndian.AppendUint32([]byte("IHDR"), uint32(c.w))
		ihdr = binary.BigEndian.AppendUint32(ihdr, uint32(c.h))
		ihdr = append(ihdr, c.depth, c.kind, 0, 0, 0)
		png := append(binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13), ihdr...)
		png = binary.BigEndian.AppendUint32(png, crc32.ChecksumIEEE(ihdr))
		page := imgload.Page{Data: png, Format: "png", Width: c.w, Height: c.h}

		_, err := Build(context.Background(), []Source{{Pages: []imgload.Page{page}}}, io.Discard)

		if !errors.Is(err, ErrTooBig) {
			t.Errorf("%s : erreur %v, attendu ErrTooBig", limit, err)
		} else {
			t.Logf("%s : %v", limit, err)
		}
	}
}

func TestBuildPDFCasse(t *testing.T) {
	casse := Source{PDF: []byte("pas un pdf")}
	for nom, sources := range map[string][]Source{
		"seul":    {casse},
		"mélangé": {source(t, "photo.jpg"), casse},
	} {
		var buf bytes.Buffer
		if _, err := Build(context.Background(), sources, &buf); err == nil {
			t.Errorf("%s : erreur attendue", nom)
		}
		if buf.Len() != 0 {
			t.Errorf("%s : %d octets écrits malgré l'erreur", nom, buf.Len())
		}
	}
}

// Les essais de internal/run passent par de vrais PDF chiffrés.
func TestEncrypted(t *testing.T) {
	pad := strings.Repeat("x", 100<<10)
	for text, want := range map[string]bool{
		"trailer\n<< /Size 9 /Encrypt 8 0 R /Root 1 0 R >>": true,
		pad + "/Encrypt<</Filter/Standard>>":                true,
		"%PDF-1.7 /Encrypt\n8 0 R" + pad:                    true,  // linéarisé
		pad + "/Encrypt 8 0 R" + pad:                        false, // hors de portée
		"trailer\n<< /Size 9 /Root 1 0 R >>":                false,
		"/EncryptMetadata true":                             false,
		"":                                                  false,
	} {
		if got := Encrypted([]byte(text)); got != want {
			t.Errorf("%.60q : %v", text, got)
		}
	}
}

// stopContext est un contexte qui expire à la énième fois qu'on l'interroge.
type stopContext struct {
	context.Context
	calls, at int
	expired   chan struct{}
}

func (c *stopContext) Err() error {
	c.calls++
	if c.calls == c.at {
		close(c.expired)
	}
	if c.at > 0 && c.calls >= c.at {
		return context.DeadlineExceeded
	}
	return nil
}

func (c *stopContext) Done() <-chan struct{} {
	c.Err()
	return c.expired
}

// Où que l'arrêt tombe, pdfcpu le signale : jamais un PDF incomplet rendu pour entier.
func TestBuildInterrompu(t *testing.T) {
	photo := source(t, "petit.jpg")
	received, _ := build(t, photo, photo)
	sources := []Source{{PDF: received}, photo}
	stopped := func(at int) (int, error) {
		ctx := &stopContext{Context: context.Background(), at: at, expired: make(chan struct{})}
		_, err := Build(ctx, sources, io.Discard)
		return ctx.calls, err
	}
	calls, err := stopped(0)
	if err != nil || calls < 100 {
		t.Fatalf("%d appels, %v", calls, err)
	}
	for at := 1; at <= calls; at += 3 {
		if _, err := stopped(at); err == nil {
			t.Fatalf("arrêt n° %d sur %d passé sous silence", at, calls)
		}
	}
}

// Le délai expire pendant la réunion des pages : pdfcpu peut finir sans erreur, mais avoir
// pris une lecture refusée pour la fin d'un fichier. Ce n'est jamais un succès.
func TestBuildDelaiPendantLaReunion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	old := merge
	t.Cleanup(func() { merge = old })
	merge = func(ctx context.Context, parts []io.ReadSeeker, w io.Writer, divider bool, conf *model.Configuration) error {
		err := old(ctx, parts, w, divider, conf)
		cancel()
		return err
	}
	photo := source(t, "petit.jpg")
	if _, err := Build(ctx, []Source{photo, photo}, io.Discard); !errors.Is(err, context.Canceled) {
		t.Errorf("erreur %v", err)
	}
}

// Reçu seul, un PDF que les lecteurs affichent est recopié, même si pdfcpu y trouve à
// redire. Réuni, il reste refusé. Sans une page lisible, il l'est toujours.
func TestBuildPDFSeulMalEcrit(t *testing.T) {
	photo := source(t, "petit.jpg")
	const page = "<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]"
	loop := strings.Repeat("2 0 R ", 1000)
	for name, c := range map[string]struct {
		catalog, pages string // ce qui s'ajoute au catalogue ; l'arbre des pages
		page           string
		more           []string
		want           int // pages attendues, 0 : refusé
	}{
		"langue mal écrite":       {"/Lang/fr", "/Kids[3 0 R]/Count 1", page + ">>", nil, 1},
		"signet sans titre":       {"/Outlines 4 0 R", "/Kids[3 0 R]/Count 1", page + ">>", []string{"<</First 5 0 R/Last 5 0 R/Count 1>>", "<</Parent 4 0 R/Dest[3 0 R/Fit]>>"}, 1},
		"page tournée de travers": {"", "/Kids[3 0 R]/Count 1", page + "/Rotate 45>>", nil, 1},
		"compte faux":             {"/Lang/fr", "/Kids[3 0 R 3 0 R]/Count 7", page + ">>", nil, 2},
		"arbre à étages":          {"/Lang/fr", "/Kids[4 0 R 3 0 R]/Count 3", page + ">>", []string{"<</Type/Pages/Parent 2 0 R/Kids[3 0 R 3 0 R]/Count 2>>"}, 3},
		"une page illisible":      {"/Lang/fr", "/Kids[3 0 R 99 0 R]/Count 2", page + ">>", nil, 1},
		"aucune page":             {"/Lang/fr", "/Kids[]/Count 0", page + ">>", nil, 0},
		"aucune page lisible":     {"/Lang/fr", "/Kids[3 0 R]/Count 1", "null", nil, 0},
		"arbre qui se mord":       {"/Lang/fr", "/Kids[" + loop + "]/Count 1", page + ">>", nil, 0},
		"arbre sans enfants":      {"/Lang/fr", "/K!ds[3 0 R]/Count 1", page + ">>", nil, 0},
		"arbre sans nom":          {"/Lang/fr", ">><<", page + ">>", nil, 0},
		"étage sans enfants":      {"/Lang/fr", "/Kids[4 0 R]/Count 1", page + ">>", []string{"<</Type/Pages/K!ds[3 0 R]>>"}, 0},
		"pas d'arbre des pages":   {"/Lang/fr/Pages 3 0 R", "", "null", nil, 0},
	} {
		pdf := pdfOf(append([]string{"<</Type/Catalog/Pages 2 0 R" + c.catalog + ">>", "<</Type/Pages" + c.pages + ">>", c.page}, c.more...)...)
		if _, err := api.PageCount(context.Background(), bytes.NewReader(pdf), configuration()); err == nil {
			t.Errorf("%s : l'essai ne dit rien, pdfcpu valide ce PDF", name)
		}
		var alone bytes.Buffer
		n, err := Build(context.Background(), []Source{{PDF: pdf}}, &alone)
		if n != c.want || (err == nil) != (c.want > 0) || err == nil && !bytes.Equal(alone.Bytes(), pdf) {
			t.Errorf("%s : %d pages, %v", name, n, err)
		}
		if _, err := Build(context.Background(), []Source{{PDF: pdf}, photo}, io.Discard); err == nil {
			t.Errorf("%s, réuni : accepté", name)
		}
		if _, err := Build(context.Background(), []Source{{PDF: pdf[:len(pdf)-7]}}, io.Discard); err == nil {
			t.Errorf("%s, coupé : accepté", name)
		}
		expired, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := Build(expired, []Source{{PDF: pdf}}, io.Discard); err == nil {
			t.Errorf("%s, délai passé : accepté", name)
		}
	}
}
