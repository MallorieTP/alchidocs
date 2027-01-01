package main

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Bornes en octets à la lecture du XML, puis en mots à la comparaison.
// seen évite de relire les lignes déjà dépassées par une reprise précédente.
// due compte les parutions encore attendues du texte du titre, jusqu'à celle du
// tableau comprise : un paragraphe antérieur peut contenir les mêmes mots.
type tableSpan struct{ start, headEnd, end, seen, due int }

// Reprises d'en-tête en haut de page. previous est la fin de la page lue avant.
type tableCursor struct {
	body, previous []uint32
	tables         []tableSpan
	words          []string
	work, repeated int
}

// Nombre de mots comparés de chaque côté du changement de page.
const junction = 4

// fragments compte les mots de la page qui reprennent ces mots du document, zéro
// s'ils diffèrent. Une coupure peut diviser un mot en morceaux, jamais un nombre.
// backward compare en partant de la fin des deux suites.
func (c *tableCursor) fragments(source, page []uint32, backward bool) int {
	n := 0
	for s := range source {
		id := source[s]
		if backward {
			id = source[len(source)-1-s]
		}
		word := c.words[id]
		first, _ := utf8.DecodeRuneInString(word)
		for whole := word; len(word) > 0; n++ {
			if n == len(page) {
				return 0
			}
			at, cut := page[n], strings.CutPrefix
			if backward {
				at, cut = page[len(page)-1-n], strings.CutSuffix
			}
			part := c.words[at]
			c.work -= 1 + len(part)/32
			rest, ok := cut(word, part)
			if c.work < 0 || !ok || part != whole && unicode.IsDigit(first) {
				return 0
			}
			word = rest
		}
	}
	return n
}

// continues rend la ligne où les lignes ordinaires du tableau se poursuivent
// d'une page à l'autre, zéro si elles ne le font pas.
func (c *tableCursor) continues(table tableSpan, next []uint32) int {
	rows := c.body[table.headEnd:table.end]
	if len(c.previous) == 0 || len(next) == 0 {
		return 0
	}
	// Ces deux comparaisons écartent presque toutes les lignes d'un long tableau.
	last, first := c.words[c.previous[len(c.previous)-1]], c.words[next[0]]
	c.work -= len(rows) / 16
	for k := table.seen + 1; k < len(rows); k++ {
		if !strings.HasSuffix(c.words[rows[k-1]], last) || !strings.HasPrefix(c.words[rows[k]], first) {
			continue
		}
		c.work--
		if c.work < 0 {
			return 0
		}
		// Un mot peut aussi être coupé de part et d'autre du changement de page.
		if c.fragments(rows[k-min(k, junction):k], c.previous, true) == 0 {
			continue
		}
		most := min(len(rows)-k, junction)
		for after := most; after > 0; after-- {
			n := c.fragments(rows[k:k+after], next, false)
			// Moins de mots que prévu : la page doit s'arrêter là.
			if n > 0 && (after == most || n == len(next)) {
				return k
			}
		}
	}
	return 0
}

// repetition rend le nombre de mots de la page qui reprennent un titre. Le moindre
// doute donne zéro : titre pas encore paru, vraies lignes qui commencent comme
// lui, ou lignes communes à deux tableaux dont les titres diffèrent.
func (c *tableCursor) repetition(ctx context.Context, page []uint32) int {
	found, size := -1, 0
	for j, table := range c.tables {
		if c.work--; c.work < 0 || ctx.Err() != nil {
			return 0
		}
		if table.due > 0 {
			continue
		}
		title := c.body[table.start:table.headEnd]
		n := c.fragments(title, page, false)
		if n == 0 || n == len(page) {
			continue
		}
		k := c.continues(table, page[n:])
		if k == 0 {
			continue
		}
		for _, other := range c.tables {
			if c.continues(other, page) > 0 || other.due <= 0 && !slices.Equal(title, c.body[other.start:other.headEnd]) &&
				c.continues(other, page[n:]) > 0 {
				return 0
			}
		}
		if found < 0 {
			found, size = j, n
			c.read(&c.tables[j], k, page[n:])
		}
	}
	if c.work < 0 {
		return 0
	}
	return size
}

// read avance jusqu'aux dernières lignes lues à la suite sur cette page : la
// prochaine reprise vient après elles.
func (c *tableCursor) read(table *tableSpan, k int, text []uint32) {
	rows := c.body[table.headEnd:table.end]
	for _, id := range text {
		if k == len(rows) || rows[k] != id {
			break
		}
		k++
	}
	table.seen = max(0, k-1)
}

// expect compte les parutions attendues de chaque titre, dans l'ordre du document.
func (c *tableCursor) expect() {
	for j := range c.tables {
		table := &c.tables[j]
		title := c.body[table.start:table.headEnd]
		c.work -= table.headEnd / 16
		for at := 0; at <= table.start && c.work >= 0; at++ {
			if c.body[at] != title[0] {
				continue
			}
			c.work -= 1 + len(title)/16
			if slices.Equal(c.body[at:at+len(title)], title) {
				table.due++
			}
		}
	}
}

// print décompte les titres qui finissent sur cette page, même commencés sur la
// précédente. Une reprise déjà retirée n'en fait pas partie.
func (c *tableCursor) print(page []uint32) {
	text := slices.Concat(c.previous, page)
	for j := range c.tables {
		table := &c.tables[j]
		if table.due <= 0 {
			continue
		}
		title := c.body[table.start:table.headEnd]
		first := c.words[title[0]]
		c.work -= len(text) / 16
		for at := 0; at < len(text) && c.work >= 0; at++ {
			if !strings.HasPrefix(first, c.words[text[at]]) {
				continue
			}
			if n := c.fragments(title, text[at:], false); n > 0 && at+n > len(c.previous) {
				if table.due--; table.due == 0 {
					c.read(table, 0, text[at+n:])
				}
			}
		}
	}
}

// page retire du début de la page la reprise complète d'un titre de tableau.
// Dans le doute, elle ne retire rien et la comparaison ordinaire s'applique.
func (c *tableCursor) page(ctx context.Context, page []uint32) []uint32 {
	if len(page) == 0 {
		return page
	}
	n := 0
	if len(c.previous) > 0 {
		n = c.repetition(ctx, page)
	}
	c.repeated += n
	page = page[n:]
	c.print(page)
	c.previous = append(c.previous[:0], page[max(0, len(page)-8*junction):]...)
	return page
}
