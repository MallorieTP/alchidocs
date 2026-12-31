// Package pdfout assemble des pages d'images et des PDF reçus en un seul PDF A4.
package pdfout

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"alchidocs/internal/imgload"
	"alchidocs/internal/ocr"
)

// Image entière, centrée, ajustée au plus grand sur la page A4 (L ou P).
const (
	descPaysage  = "f:A4L, pos:c, sc:1.0 rel"
	descPortrait = "f:A4P, pos:c, sc:1.0 rel"
)

func init() {
	// pdfcpu n'écrit pas de dossier de configuration dans le profil.
	api.DisableConfigDir()
}

// Source est une image (Pages) ou un PDF reçu (PDF) ; un seul champ est rempli.
type Source struct {
	Text  []ocr.Result
	Pages []imgload.Page // pour une image
	PDF   []byte         // pour un PDF reçu
}

var (
	// ErrTooBig : pdfcpu refuse une image pour sa taille.
	ErrTooBig = errors.New("image trop grande")
	// ErrTooManyObjects : un PDF reçu dépasse les plafonds de configuration.
	ErrTooManyObjects = errors.New("PDF trop volumineux (trop d'objets)")
	// ErrDamaged : une page d'un PDF reçu serait vide, incomplète ou changée dans le PDF réuni.
	ErrDamaged = errors.New("PDF abîmé (une page ne peut pas être reprise)")
	// ErrForms : plusieurs PDF reçus ont des champs de formulaire à remplir.
	ErrForms = errors.New("deux formulaires PDF ne peuvent pas être réunis")
	// ErrUnmergeable : un PDF reçu ne peut être réuni à d'autres pages.
	ErrUnmergeable = errors.New("PDF protégé ou en version 2.0")
)

// maxObjects est le nombre d'objets, et de pages, qu'un PDF reçu peut avoir.
const maxObjects = 200_000

// configuration règle pdfcpu : hors ligne, et des limites. Elles acceptent toute
// image acceptée par imgload (4 octets par pixel ; en 16 bits par couleur,
// l'image doit être deux fois plus petite).
func configuration() *model.Configuration {
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	conf.ValidateLinks = false // sinon, chaque adresse web d'un PDF reçu serait cherchée
	conf.Limits.MaxImagePixels = imgload.MaxPixels
	conf.Limits.MaxImageBytes = 4 * imgload.MaxPixels
	// Pour les PDF reçus : très au-dessus d'un document numérisé (3 objets par page). Un
	// petit fichier piégé pourrait sinon demander des Go de mémoire. Les images d'une
	// page ne sont pas décodées : le dernier plafond ne les concerne pas.
	conf.Limits.MaxObjectCount = maxObjects
	conf.Limits.MaxXRefEntries = maxObjects
	conf.Limits.MaxDecodeBytes = 64 << 20
	return conf
}

// merge est remplacée par les tests.
var merge = api.MergeRaw

// Build écrit un PDF dans w et rend son nombre de pages. Un PDF reçu seul est
// recopié tel quel, s'il a une page lisible ; réuni à d'autres pages, il ne doit rien perdre (ErrDamaged).
func Build(ctx context.Context, sources []Source, w io.Writer) (int, error) {
	conf := configuration()
	var parts []part
	total, received := 0, false
	var fillable, forms []int // les PDF reçus qui ont des champs à remplir, et ceux qui portent un formulaire
	for i, s := range sources {
		if s.PDF != nil {
			received = true
			if declaresTooMany(s.PDF) {
				return 0, ErrTooManyObjects
			}
			if !complete(s.PDF) {
				return 0, errors.New("PDF reçu coupé : la marque de fin manque")
			}
			n, err := api.PageCount(ctx, newReader(ctx, s.PDF), conf)
			if err != nil && len(sources) == 1 && !overLimit(err) { // recopié tel quel : il suffit qu'il se lise
				n, err = readablePages(ctx, s.PDF)
			}
			if err != nil && overLimit(err) {
				return 0, fmt.Errorf("%w : %w", ErrTooManyObjects, err)
			}
			if err != nil {
				return 0, fmt.Errorf("PDF reçu illisible : %w", err)
			}
			if n > maxObjects { // une même page, répétée
				return 0, ErrTooManyObjects
			}
			if len(sources) > 1 { // réuni à d'autres pages, il ne doit rien perdre
				if Encrypted(s.PDF) {
					return 0, ErrUnmergeable
				}
				damaged, fields, form := inspect(ctx, s.PDF)
				if err := ctx.Err(); err != nil { // interrompu, il paraît abîmé
					return 0, err
				}
				if damaged {
					return 0, &DamagedError{Source: i}
				}
				if fields {
					fillable = append(fillable, i)
				}
				if form {
					forms = append(forms, i)
				}
			}
			total += n
			parts = append(parts, part{s.PDF, i})
			continue
		}
		for j, p := range s.Pages {
			page, err := imagePDF(ctx, p, conf)
			if err != nil && overLimit(err) {
				return 0, fmt.Errorf("%w : %w", ErrTooBig, err)
			}
			if err != nil {
				return 0, fmt.Errorf("mise en page d'une image : %w", err)
			}
			if j < len(s.Text) && len(s.Text[j].Words) > 0 {
				page, err = withText(ctx, page, p, s.Text[j])
				if err != nil {
					return 0, err
				}
			}
			total++
			parts = append(parts, part{page, i})
		}
	}

	// pdfcpu donne à tous les champs les réglages d'un seul formulaire : les lecteurs
	// afficheraient d'autres valeurs, ou d'autres polices.
	if len(fillable) > 1 {
		return 0, &FormsError{fillable}
	}

	// pdfcpu peut prendre une lecture refusée pour la fin du fichier, et rendre ce qu'il a lu.
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(sources) == 1 && sources[0].PDF != nil {
		if _, err := w.Write(sources[0].PDF); err != nil {
			return 0, fmt.Errorf("écriture du PDF : %w", err)
		}
		return total, nil
	}

	var readers []io.ReadSeeker
	size := 0
	for _, p := range parts {
		readers = append(readers, newReader(ctx, p.pdf))
		size += len(p.pdf)
	}
	var merged bytes.Buffer
	to := w
	if received { // le PDF réuni est d'abord relu
		merged.Grow(size + size/16)
		to = &merged
	}
	err := merge(ctx, readers, to, false, conf)
	if errors.Is(err, pdfcpu.ErrUnsupportedVersion) {
		return 0, ErrUnmergeable
	}
	if err != nil {
		return 0, fmt.Errorf("assemblage du PDF : %w", err)
	}
	if received {
		err := faithful(ctx, parts, merged.Bytes(), total)
		var damaged *DamagedError
		if errors.As(err, &damaged) && damaged.form && len(forms) > 1 {
			return 0, &FormsError{forms} // aucun n'est abîmé
		}
		if err != nil {
			return 0, err
		}
		if _, err := w.Write(merged.Bytes()); err != nil {
			return 0, fmt.Errorf("écriture du PDF : %w", err)
		}
	}
	return total, ctx.Err()
}

// readablePages compte les pages d'un PDF sans le valider : pdfcpu refuse pour une date mal
// écrite un document que tous les lecteurs affichent. Au-delà de maxObjects pages ou
// étages, l'arbre est piégé.
func readablePages(ctx context.Context, pdf []byte) (int, error) {
	doc, err := api.ReadContext(ctx, newReader(ctx, pdf), configuration())
	if err != nil {
		return 0, err
	}
	root, err := doc.Pages()
	if err != nil {
		return 0, err
	}
	pages, seen := 0, 1
	for todo := (types.Array{*root}); len(todo) > 0; {
		node, _ := doc.DereferenceDict(todo[len(todo)-1])
		todo = todo[:len(todo)-1]
		kids, tree := node["Kids"]
		if !tree {
			if seen > 1 && len(node) > 0 && node["Type"] != types.Name("Pages") {
				pages++
			}
			continue
		}
		list, _ := doc.DereferenceArray(kids)
		if seen += len(list); seen > maxObjects {
			return 0, ErrTooManyObjects
		}
		todo = append(todo, list...)
	}
	if pages == 0 {
		return 0, errors.New("aucune page lisible")
	}
	return pages, nil
}

// reader refuse de lire une fois ctx expiré : quand il répare un PDF abîmé, pdfcpu ne
// consulte pas ctx, et un petit fichier piégé l'y retiendrait des heures.
type reader struct {
	*bytes.Reader
	ctx context.Context
}

func newReader(ctx context.Context, pdf []byte) reader { return reader{bytes.NewReader(pdf), ctx} }

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// complete dit si un PDF a sa marque de fin à sa place, dans ses 1 024 derniers octets.
// Sans elle, il est arrivé coupé : pdfcpu le réparerait sans rien dire, des pages en moins.
func complete(pdf []byte) bool {
	return bytes.Contains(pdf[max(0, len(pdf)-1024):], []byte("%%EOF"))
}

// overLimit dit si pdfcpu refuse à cause d'une limite : il n'a pas d'erreur pour cela,
// seulement ces mots.
func overLimit(err error) bool {
	text := err.Error()
	return strings.Contains(text, "exceeds limit") || strings.Contains(text, "limit exceeded")
}

var (
	xrefStream = regexp.MustCompile(`/Type\s*/XRef\b`)
	sizeEntry  = regexp.MustCompile(`/Size\s+(\d+)`)
)

// declaresTooMany dit si une table d'objets compressée annonce plus de maxObjects
// objets. Dans ce cas, pdfcpu ne rend pas son erreur : il croit la table abîmée, la
// reconstruit sans les objets compressés, et le PDF réuni aurait des pages vides.
// Un fichier qui a plus de maxTables tables est refusé aussi : chacune coûte une lecture.
func declaresTooMany(pdf []byte) bool {
	const (
		around    = 4 << 10 // la place d'un dictionnaire
		maxTables = 1000
	)
	tables := xrefStream.FindAllIndex(pdf, maxTables+1)
	if len(tables) > maxTables {
		return true
	}
	for _, at := range tables {
		before, after := pdf[max(0, at[0]-around):at[0]], pdf[at[1]:min(len(pdf), at[1]+around)]
		before = before[bytes.LastIndex(before, []byte("obj"))+1:]
		after, _, _ = bytes.Cut(after, []byte("stream"))
		for _, part := range [][]byte{before, after} {
			if m := sizeEntry.FindSubmatch(part); m != nil {
				if n, err := strconv.Atoi(string(m[1])); err != nil || n > maxObjects {
					return true
				}
			}
		}
	}
	return false
}

// encryptEntry est l'entrée « /Encrypt » du dictionnaire de fin d'un PDF : une
// référence (« /Encrypt 12 0 R ») ou un dictionnaire.
var encryptEntry = regexp.MustCompile(`/Encrypt[\s<]`)

// Encrypted dit si un PDF paraît chiffré. Il s'ouvre souvent quand même, sans mot de
// passe : seul un PDF que pdfcpu n'a pas su lire en demande un. pdfcpu, lui, ne voit pas
// un chiffrement décrit par un dictionnaire dans la fin du fichier. Seuls le début
// (PDF linéarisé) et la fin sont regardés. Lui échappent un dictionnaire placé
// ailleurs (table des objets de plus de 64 Ko, longue suite d'ajouts) et un nom
// écrit avec des codes « # ». À l'inverse, sont dits protégés un PDF chiffré et
// abîmé, et un PDF non chiffré dont un flux contient ce texte au début ou à la fin
// du fichier.
func Encrypted(pdf []byte) bool {
	const part = 64 << 10
	n := min(len(pdf), part)
	return encryptEntry.Match(pdf[:n]) || encryptEntry.Match(pdf[len(pdf)-n:])
}

// imagePDF rend un PDF d'une page A4 portant l'image.
func imagePDF(ctx context.Context, p imgload.Page, conf *model.Configuration) ([]byte, error) {
	desc := descPortrait
	if p.Width > p.Height {
		desc = descPaysage
	}
	imp, err := api.Import(desc, types.POINTS)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := api.ImportImages(ctx, nil, &buf, []io.Reader{bytes.NewReader(p.Data)}, imp, conf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
