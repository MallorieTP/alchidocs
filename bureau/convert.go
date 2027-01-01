package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"alchidocs/internal/plainfile"
	"alchidocs/internal/run"
)

var slot = make(chan struct{}, 1)

func convert(ctx context.Context, path string) ([]byte, string, string, error) {
	if err := formatError(path); err != nil {
		return nil, "", err.Error(), nil
	}
	if why := unavailable(); why != "" {
		return nil, "", why, nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-ctx.Done():
		return nil, "", "conversion interrompue", nil
	}
	data, err := plainfile.Read(path, MaxInput)
	if errors.Is(err, plainfile.ErrTooBig) {
		return nil, "", "fichier supérieur à 20 Mio, scindez-le avant de réessayer", nil
	}
	if err != nil {
		return nil, "", "", err
	}
	if ctx.Err() != nil {
		return nil, "", "conversion interrompue", nil
	}
	return prepare(ctx, path, data, render)
}

func prepare(ctx context.Context, path string, data []byte, renderer func(context.Context, []byte) ([]byte, error)) (out []byte, note, reason string, readErr error) {
	defer func() {
		if recover() != nil {
			out, note, reason, readErr = nil, "", "contrôle du document impossible", nil
		}
	}()
	if ctx.Err() != nil {
		return nil, "", "délai dépassé ou conversion interrompue", nil
	}
	i, err := inspect(ctx, path, data)
	if ctx.Err() != nil {
		return nil, "", "délai dépassé ou conversion interrompue", nil
	}
	if err != nil {
		if err == chartRefusal || err == unusualStructure {
			return nil, "", err.Error(), nil
		}
		return nil, "", err.Error() + ". Vérifiez le fichier ou exportez-le en PDF depuis son application.", nil
	}
	pdf, err := renderer(ctx, data)
	if err == nil {
		if len(pdf) > 0 && pdf[0] == fontWarning {
			i.missingFont = true
			pdf = pdf[1:]
		}
		err = i.validate(ctx, pdf)
	}
	if err != nil {
		return nil, "", err.Error() + i.features.notice(), nil
	}
	if ctx.Err() != nil {
		return nil, "", "délai dépassé ou conversion interrompue", nil
	}
	return pdf, i.note(), "", nil
}

func signCount(n int) string {
	if n == 1 {
		return "1 signe"
	}
	return fmt.Sprintf("%d signes", n)
}

func (i *inspection) note() string {
	note := run.WordNotice
	initial := note
	if i.unmapped > 0 {
		if i.unmapped == 1 {
			note += " 1 signe n'a pas pu être dessiné, faute de police adaptée. Il manque dans le PDF ou y apparaît comme une case vide."
		} else {
			note += " " + signCount(i.unmapped) + " n'ont pas pu être dessinés, faute de police adaptée. Ils manquent dans le PDF ou y apparaissent comme des cases vides."
		}
	}
	note += i.features.notice()
	for _, warning := range i.warnings {
		note += " " + warning + "."
	}
	var checks []string
	if i.layout {
		checks = append(checks, "mise en page")
	}
	if i.images {
		checks = append(checks, "images")
	}
	if len(i.descriptions) > 0 {
		note += " Les descriptions d’images ne sont pas reprises dans le PDF."
	}
	if i.vector {
		checks = append(checks, "images vectorielles")
	}
	if i.embedded {
		note += " Objets incorporés ou contrôles ActiveX non reproduits."
	}
	if i.missingFont {
		note += " Police manquante remplacée, la mise en page peut changer."
	}
	if i.table {
		note += " Tableau Word. Vérifiez les lignes, les colonnes et la correspondance entre les cellules."
	}
	if i.variant {
		note += " Des en-têtes ou pieds de page non affichés dans Word peuvent figurer dans le PDF. Vérifiez la première page et les pages paires."
	}
	if i.boxText {
		note += " Le PDF peut contenir du texte invisible dans Word. Vérifiez les zones de texte, même hors page."
	}
	if i.colorWarning {
		note += " Du texte peut être invisible à l’écran et figurer dans le PDF. Vérifiez les couleurs du texte et du fond."
	}
	if i.numbers {
		note += " Vérifiez les valeurs numériques."
	}
	if len(checks) > 0 {
		note = run.ReviewPrefix + " à l’œil (" + strings.Join(checks, ", ") + "). " + note
	}
	if i.macros {
		note += " Les macros ne sont pas exécutées."
	}
	if i.comments {
		note += " Commentaires non reproduits."
	}
	if i.links {
		note += " Liens externes non suivis."
	}
	if note != initial && len(checks) == 0 {
		return run.ReviewPrefix + " · " + note
	}
	return note
}
