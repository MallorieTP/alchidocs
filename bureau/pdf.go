package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/text/unicode/norm"
)

var incomplete = errors.New("PDF invalide ou incomplet, exportez le document depuis son application")
var missing = errors.New("texte manquant dans le PDF")
var unordered = errors.New("ordre des mots modifié dans le PDF")
var noFontMap = errors.New("police sans correspondance de caractères")
var noCharacter = errors.New("caractère sans correspondance")
var unexpectedPage = errors.New("structure de page inattendue")
var pair = regexp.MustCompile("(?m)^<([0-9A-Fa-f]{4})> +<([0-9A-Fa-f]{4,32})>\\s*$")

// Le moteur écrit un opérateur de texte par ligne. Les délimiteurs PDF
// peuvent toucher l’opérateur sans espace.
var embeddedText = regexp.MustCompile(`(^|[\s)>\]])(Tj|TJ|Tf|'|")[\s%/<>()[\]{}]`)
var literal = regexp.MustCompile(`\(((?:\\.|[^()\\])*)\)|<([0-9a-fA-F]+)>`)

// Seul le sous-ensemble émis par le moteur épinglé est attendu : codes
// sur deux octets et tables ToUnicode en bfchar, sans plages implicites.
func glyphs(doc *model.Context, font types.Object) (map[uint16]string, error) {
	d, e := doc.DereferenceDict(font)
	if e != nil || d == nil {
		return nil, incomplete
	}
	if d["ToUnicode"] == nil {
		return nil, noFontMap
	}
	stream, _, e := doc.DereferenceStreamDict(d["ToUnicode"])
	if e != nil || stream == nil || stream.Decode() != nil || len(stream.Content) > 2<<20 {
		return nil, incomplete
	}
	// Une plage de correspondances ignorée ferait passer des lettres pour des signes.
	if bytes.Contains(stream.Content, []byte("beginbfrange")) {
		return nil, unexpectedPage
	}
	codes := map[uint16]string{}
	// La plage <0000> <FFFF> décrit les codes possibles. Elle ne donne
	// aucune valeur au caractère de code zéro.
	inBlock := false
	for line := range bytes.Lines(stream.Content) {
		line = bytes.TrimSpace(line)
		if bytes.HasSuffix(line, []byte("beginbfchar")) {
			inBlock = true
			continue
		}
		if bytes.Contains(line, []byte("beginbfchar")) {
			return nil, unexpectedPage
		}
		if bytes.Equal(line, []byte("endbfchar")) {
			inBlock = false
			continue
		}
		if !inBlock || len(line) == 0 {
			continue
		}
		p := pair.FindSubmatch(line)
		if p == nil {
			return nil, unexpectedPage
		}
		src, _ := hex.DecodeString(string(p[1]))
		dst, e := hex.DecodeString(string(p[2]))
		if e != nil || len(dst)%2 != 0 {
			return nil, incomplete
		}
		var text []uint16
		for len(dst) > 0 {
			text = append(text, binary.BigEndian.Uint16(dst))
			dst = dst[2:]
		}
		codes[binary.BigEndian.Uint16(src)] = string(utf16.Decode(text))
	}
	if inBlock {
		return nil, unexpectedPage
	}
	if len(codes) == 0 {
		return nil, noFontMap
	}
	return codes, nil
}

func pageText(ctx context.Context, doc *model.Context, page int, out *strings.Builder, characters *int) error {
	return (&inspection{}).readPage(ctx, doc, page, out, characters)
}

func (i *inspection) readPage(ctx context.Context, doc *model.Context, page int, out *strings.Builder, characters *int) error {
	d, _, attrs, e := doc.PageDict(ctx, page, false)
	if e != nil || attrs == nil {
		return incomplete
	}
	stream, e := doc.PageContent(d, page)
	if errors.Is(e, model.ErrNoContent) {
		return nil
	}
	if e != nil || len(stream) > 8<<20 {
		return incomplete
	}
	fonts, e := doc.DereferenceDict(attrs.Resources["Font"])
	if e != nil {
		return incomplete
	}
	maps := map[string]map[uint16]string{}
	var active map[uint16]string
	for line := range strings.SplitSeq(string(stream), "\n") {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line = strings.TrimSpace(line)
		if embeddedText.MatchString(line) && embeddedText.MatchString(literal.ReplaceAllString(line, "<>")) {
			return unexpectedPage
		}
		if strings.HasSuffix(line, " Tf") {
			fields := strings.Fields(line)
			if len(fields) != 3 {
				return incomplete
			}
			key := strings.TrimPrefix(fields[0], "/")
			if maps[key] == nil {
				if len(maps) >= 64 {
					return incomplete
				}
				maps[key], e = glyphs(doc, fonts[key])
				if e != nil {
					return e
				}
			}
			active = maps[key]
		}
		if !strings.HasSuffix(line, " TJ") && !strings.HasSuffix(line, " Tj") {
			// Un opérande de texte sans son opérateur attendu n’est pas une page vide.
			if strings.HasSuffix(line, " '") || strings.HasSuffix(line, " \"") ||
				strings.HasPrefix(line, "(") || strings.HasPrefix(line, "<") && !strings.HasPrefix(line, "<<") ||
				strings.HasPrefix(line, "[") && strings.ContainsAny(line, "(<") {
				return unexpectedPage
			}
			continue
		}
		parts := literal.FindAllStringSubmatch(line, -1)
		if active == nil || len(parts) == 0 {
			return unexpectedPage
		}
		for _, part := range parts {
			var raw []byte
			if part[2] != "" {
				raw, e = hex.DecodeString(part[2])
			} else {
				raw, e = types.Unescape(part[1])
			}
			if e != nil || len(raw)%2 != 0 {
				return incomplete
			}
			for len(raw) > 0 {
				if len(raw)%4096 == 0 && ctx.Err() != nil {
					return ctx.Err()
				}
				text := active[binary.BigEndian.Uint16(raw)]
				if text == "" || strings.ContainsAny(text, "\uFFFD\uFFFF") {
					i.unmapped++
					text = " "
				} else {
					*characters += utf8.RuneCountInString(text)
				}
				if strings.ContainsRune(text, '\f') || out.Len()+len(text) > 2*maxText {
					return incomplete
				}
				out.WriteString(text)
				raw = raw[2:]
			}
		}
		if out.Len() >= 2*maxText {
			return incomplete
		}
		out.WriteByte(' ')
	}
	return nil
}

// Les suites de chiffres sont contrôlées séparément. NFKD décompose aussi
// les ligatures typographiques. Le signe et la virgule restent à vérifier.
// NFKD par segments pour ne jamais développer le document entier en mémoire.
func scanWords(ctx context.Context, text string, visit func(string) error) (bool, error) {
	var it norm.Iter
	it.InitString(norm.NFKD, text)
	var word strings.Builder
	digits, letters := false, false
	flush := func() error {
		if word.Len() == 0 {
			return nil
		}
		err := visit(word.String())
		word.Reset()
		return err
	}
	for n := 0; !it.Done(); n++ {
		if n%2048 == 0 && ctx.Err() != nil {
			return false, ctx.Err()
		}
		for _, r := range string(it.Next()) {
			if unicode.Is(unicode.Mn, r) {
				continue
			}
			digit := unicode.IsDigit(r)
			if digit != digits || (!digit && !unicode.IsLetter(r)) {
				if err := flush(); err != nil {
					return false, err
				}
				digits = digit
			}
			if digit || unicode.IsLetter(r) {
				letters = letters || !digit
				word.WriteRune(unicode.ToLower(r))
				if word.Len() > 1<<20 {
					return false, limit("mot supérieur à 1 Mio")
				}
			}
		}
	}
	return letters, flush()
}

func compareText(source, got string) error {
	return compareWord(context.Background(), source, "", got)
}

func compareWord(ctx context.Context, body, annexes, got string) error {
	return (&inspection{}).compare(ctx, body, annexes, got, 1, utf8.RuneCountInString(got))
}

// Budget de travail commun à la source, au PDF et aux index. Les coûts
// incluent les tableaux de positions et la croissance des maps et tranches.
const maxWords = 2_000_000
const maxWordMemory = 256 << 20

var wordLimit = limit("contrôle du texte trop volumineux")

// Un identifiant par mot distinct. Zéro désigne une position déjà attribuée.
type vocabulary struct {
	count, memory int
	ids           map[string]uint32
	remaining     []int
}

func (v *vocabulary) id(w string) uint32 {
	id := v.ids[w]
	if id == 0 {
		v.memory += 384 + 2*len(w)
		id = uint32(len(v.remaining))
		v.ids[w] = id
		v.remaining = append(v.remaining, 0)
	}
	return id
}

type gaps struct{ count, run, longest int }

func (g *gaps) observe(gap bool) {
	if !gap {
		g.run = 0
		return
	}
	g.count++
	g.run++
	g.longest = max(g.longest, g.run)
}
func wordCount(n int) string {
	if n == 1 {
		return "1 mot"
	}
	return fmt.Sprintf("%d mots", n)
}

func (i *inspection) emptyPDF(pages int) error {
	return fmt.Errorf("%w. Le PDF ne contient aucun texte. Exportez le document en PDF depuis Word.", i.unreadablePDF(pages, 0))
}

func (i *inspection) unreadablePDF(pages, characters int) error {
	pageUnit := "pages"
	if pages == 1 {
		pageUnit = "page"
	}
	detail := ""
	if characters == 0 {
		switch {
		case i.plainText:
			detail = ", texte hors zone de texte dans le fichier"
		case i.boxText && i.picture:
			detail = ", images et zones de texte uniquement"
		case i.boxText:
			detail = ", texte uniquement dans des zones de texte"
		case i.picture:
			detail = ", images seules"
		}
	}
	unit := "caractères extraits"
	if characters == 1 {
		unit = "caractère extrait"
	}
	return fmt.Errorf("%w (%d %s, %d %s%s)", unreadableText, pages, pageUnit, characters, unit, detail)
}

func (i *inspection) noteLabels(ctx context.Context, v *vocabulary) map[uint32]int {
	// Les appels de notes et leurs renvois impriment chacun un repère.
	labels := map[uint32]int{}
	var foot, end int
	for key := range i.notes {
		if v.memory > maxWordMemory || ctx.Err() != nil {
			break
		}
		if strings.HasPrefix(key, "footnote:") {
			foot++
			labels[v.id(strconv.Itoa(foot))] += 2
		} else {
			end++
			if end > 3999 {
				continue
			}
			labels[v.id(roman(end))] += 2
		}
	}
	return labels
}

// Seuils du pilote. Un petit écart reste visible dans le bilan. Les suites
// longues sont suspectes même si elles pèsent peu dans un grand document.
const (
	missingRunLimit     = 5
	missingPercentLimit = 1
	extraRunLimit       = 8
)

type runningPart struct {
	textSpan
	role string
}

type runningText struct {
	ids      []uint32
	seen     bool
	numbered bool
	role     string
}

// Deux codes réservés à la pagination variable. Le reste est du texte
// ordinaire, y compris les résultats de champs enregistrés.
const currentPage uint32 = 1 << 31
const pageCount = currentPage + 1

func (v *vocabulary) appendText(ctx context.Context, ids *[]uint32, text string) (bool, error) {
	return scanWords(ctx, text, func(w string) error {
		v.count++
		v.memory += 64
		id := v.id(w)
		if v.count > maxWords || v.memory > maxWordMemory {
			return wordLimit
		}
		*ids = append(*ids, id)
		return nil
	})
}

type layout struct {
	pages int
	ids   map[string]uint32
	work  int
}

func (l *layout) prefix(ctx context.Context, ids, pdf []uint32, page int) bool {
	if len(ids) > len(pdf) {
		return false
	}
	for k, id := range ids {
		if k%2048 == 0 && ctx.Err() != nil {
			return false
		}
		switch id {
		case currentPage:
			id = l.ids[strconv.Itoa(page)]
		case pageCount:
			id = l.ids[strconv.Itoa(l.pages)]
		}
		if id != pdf[k] {
			return false
		}
	}
	return true
}

// topdf dessine les en-têtes et pieds au début du flux. Une correspondance
// consomme le bloc entier. Le cache de PAGE/NUMPAGES n'est jamais un repli.
func (l *layout) pageBody(ctx context.Context, parts []runningText, ids []uint32, page int) ([]uint32, error) {
	l.work -= len(parts)
	if l.work < 0 {
		return nil, wordLimit
	}
	used := make([]bool, len(parts))
	required := map[string]bool{}
	for _, p := range parts {
		if p.numbered {
			required[p.role] = true
		}
	}
	for len(ids) > 0 {
		best, n := -1, 0
		for k, p := range parts {
			if used[k] {
				continue
			}
			l.work -= 1 + min(len(p.ids), len(ids))
			if l.work < 0 {
				return nil, wordLimit
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if len(p.ids) > n && l.prefix(ctx, p.ids, ids, page) {
				best, n = k, len(p.ids)
			}
		}
		if best < 0 {
			break
		}
		used[best] = true
		parts[best].seen = true
		if parts[best].numbered {
			delete(required, parts[best].role)
		}
		ids = ids[n:]
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(required) > 0 {
		return nil, fmt.Errorf("numérotation incorrecte ou absente à la page %d sur %d", page, l.pages)
	}
	return ids, nil
}

// Une seule séquence de mots source. Les blocs et les en-têtes sont
// des vues sur cette séquence, sans expansion des références.
func (i *inspection) compare(ctx context.Context, body, annexes, got string, pages, characters int) (err error) {
	defer func() {
		if recover() != nil {
			err = incomplete
		}
	}()
	i.warnings = nil
	v := vocabulary{ids: make(map[string]uint32), remaining: []int{0}, memory: cap(i.tableHeaders) * 48}
	var source, pdf []uint32
	var parts []runningText
	var cuts []textSpan
	var running []runningPart
	add := func(text string) error {
		_, e := v.appendText(ctx, &source, text)
		return e
	}
	var cursor tableCursor
	atBody := 0
	for _, span := range i.tableHeaders {
		if err := add(body[atBody:span.start]); err != nil {
			return err
		}
		table := tableSpan{start: len(source)}
		if err := add(body[span.start:span.headEnd]); err != nil {
			return err
		}
		table.headEnd = len(source)
		if err := add(body[span.headEnd:span.end]); err != nil {
			return err
		}
		table.end = len(source)
		if table.headEnd > table.start {
			cursor.tables = append(cursor.tables, table)
		}
		atBody = span.end
	}
	if err := add(body[atBody:]); err != nil {
		return err
	}
	cuts = append(cuts, textSpan{0, len(source)})
	notes := func(s string) error {
		for line := range strings.SplitSeq(s, "\n") {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			start := len(source)
			if err := add(line); err != nil {
				return err
			}
			if len(source) > start {
				v.memory += 128
				if v.memory > maxWordMemory {
					return wordLimit
				}
				cuts = append(cuts, textSpan{start, len(source)})
			}
		}
		return nil
	}
	// Les parties sont lues dans l'ordre de collecte, une fois chacune.
	at, field := len(body), 0
	for _, span := range i.running {
		if err := notes(annexes[at-len(body) : span.start-len(body)]); err != nil {
			return err
		}
		start := len(source)
		at = span.start
		for field < len(i.fields) && i.fields[field].start < span.end {
			f := i.fields[field]
			field++
			if err := add(annexes[at-len(body) : f.start-len(body)]); err != nil {
				return err
			}
			id := currentPage
			if f.kind == "NUMPAGES" {
				id = pageCount
			}
			source = append(source, id)
			at = f.end
		}
		if err := add(annexes[at-len(body) : span.end-len(body)]); err != nil {
			return err
		}
		if len(source) > start {
			running = append(running, runningPart{textSpan{start, len(source)}, span.role})
		}
		at = span.end
	}
	if err := notes(annexes[at-len(body):]); err != nil {
		return err
	}
	blocks := make([][]uint32, 0, len(cuts)+len(running))
	for _, cut := range cuts {
		blocks = append(blocks, source[cut.start:cut.end])
	}
	for _, part := range running {
		ids := source[part.start:part.end]
		parts = append(parts, runningText{ids: ids, role: part.role, numbered: slices.ContainsFunc(ids, func(id uint32) bool { return id >= currentPage })})
	}
	labels := i.noteLabels(ctx, &v)
	if v.memory > maxWordMemory {
		return wordLimit
	}
	var ends []int
	readable := false
	for page := range strings.SplitSeq(got, "\f") {
		if err := ctx.Err(); err != nil {
			return err
		}
		letters, e := v.appendText(ctx, &pdf, page)
		if e != nil {
			return e
		}
		readable = readable || letters
		ends = append(ends, len(pdf))
	}
	noText := characters == 0 && (strings.TrimSpace(body) != "" || strings.TrimSpace(annexes) != "")
	if noText {
		if i.unmapped > 0 {
			return i.unreadablePDF(pages, characters)
		}
		return i.emptyPDF(pages)
	}
	if !readable && (strings.IndexFunc(body, unicode.IsLetter) >= 0 || strings.IndexFunc(annexes, unicode.IsLetter) >= 0) {
		return i.unreadablePDF(pages, characters)
	}
	l := layout{pages: pages, ids: v.ids, work: 32 * (v.count + pages + len(parts))}
	if len(cursor.tables) > 0 && pages > 1 {
		cursor.body = blocks[0]
		cursor.work = 1 << 24 // moins d'une seconde, même sur un très long tableau
		v.memory += 16 * len(v.remaining)
		if v.memory > maxWordMemory {
			return wordLimit
		}
		cursor.words = make([]string, len(v.remaining))
		for word, id := range v.ids {
			cursor.words[id] = word
		}
		cursor.expect()
	}
	staticWords := 0
	from, to := 0, 0
	for j, end := range ends {
		rest, e := l.pageBody(ctx, parts, pdf[from:end], j+1)
		if e != nil {
			return e
		}
		if cursor.words != nil {
			rest = cursor.page(ctx, rest)
		}
		to += copy(pdf[to:], rest)
		from = end
	}
	pdf = pdf[:to]
	var fixed [][]uint32
	for _, p := range parts {
		if !p.seen {
			if p.numbered {
				return fmt.Errorf("numérotation absente sur %d pages", pages)
			}
			blocks = append(blocks, p.ids)
			continue
		}
		if !p.numbered {
			fixed = append(fixed, p.ids)
		}
		for _, id := range p.ids {
			if id < currentPage {
				staticWords++
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return i.assign(ctx, &v, blocks, fixed, pdf, cursor.repeated, labels, staticWords)
}

func (v *vocabulary) missingHere(pdf []uint32, after, pos int) bool {
	if pos <= after || pos-after > extraRunLimit {
		return true
	}
	// Une insertion isolée avant un doublon ne décale pas l'attribution
	// du manque. La recherche locale est bornée à sept ajouts.
	for _, id := range pdf[after : pos-1] {
		if id != 0 && v.remaining[id] >= 0 {
			return true
		}
	}
	return false
}

// Une file de positions par mot. Chaque attribution retire définitivement
// une position, y compris pour un paragraphe annexe d'un seul mot.
// Un propriétaire négatif indique un mot partagé entre plusieurs blocs.
func (i *inspection) assign(ctx context.Context, v *vocabulary, blocks, fixed [][]uint32, pdf []uint32, repeated int, labels map[uint32]int, total int) error {
	owners := map[uint32]int{}
	for j, block := range blocks {
		total += len(block)
		for k, id := range block {
			if k%2048 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if j > 0 {
				if v.remaining[id] > 0 && owners[id] != j {
					owners[id] = -1
				} else if v.remaining[id] == 0 {
					owners[id] = j
				}
			}
			v.remaining[id]++
		}
	}
	// Indices décalés de un pour garder zéro comme fin de file.
	first := make([]int, len(v.remaining))
	next := make([]int, len(pdf)+1)
	for j := len(pdf) - 1; j >= 0; j-- {
		if j%2048 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		id := pdf[j]
		next[j+1] = first[id]
		first[id] = j + 1
		v.remaining[id]--
	}
	var lost, extra gaps
	var order error
	ambiguous := 0
	firstConflict := ""
	for j, block := range blocks {
		lost.run = 0 // deux paragraphes annexes ne forment pas une même suite
		after, definite := 0, 0
		var last uint32
		conflict := false
		for index, id := range block {
			if index%2048 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			pos := first[id]
			if v.remaining[id] > 0 && v.missingHere(pdf, after, pos) {
				v.remaining[id]--
				lost.observe(true)
				continue
			}
			lost.observe(false)
			// Sauter les occurrences antérieures en trop, sans supprimer celles
			// qui peuvent encore appartenir à une autre partie.
			for pos != 0 && pos <= after && v.remaining[id] < 0 {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				pos = next[pos]
				v.remaining[id]++
			}
			if pos == 0 {
				return incomplete
			}
			first[id] = next[pos]
			pdf[pos-1] = 0
			if pos <= after {
				if owners[id] < 0 || (owners[last] < 0 && pos > definite) {
					conflict = true
				} else if order == nil {
					if j == 0 {
						order = fmt.Errorf("%w (corps du document, mot %d sur %d)", unordered, index+1, len(block))
					} else {
						order = fmt.Errorf("%w : paragraphe annexe %d sur %d", unordered, j, len(blocks)-1)
					}
				}
			}
			if owners[id] >= 0 {
				definite = max(definite, pos)
			}
			if pos > after {
				after = pos
				last = id
			}
		}
		if conflict {
			if ambiguous == 0 {
				firstConflict = "le corps du document"
				if j > 0 {
					firstConflict = fmt.Sprintf("le paragraphe annexe %d sur %d", j, len(blocks)-1)
				}
			}
			ambiguous++
		}
	}
	// Les positions marquées à zéro ont été attribuées une seule fois,
	// dans l'ordre des files. Les suites sont les intervalles restants.
	read := 0
	for j, id := range pdf {
		if j%2048 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if labels[id] > 0 {
			labels[id]--
			continue
		}
		pdf[read] = id
		read++
	}
	var runs [][]uint32
	var index wordPositions
	work := 32 * (total + read)
	for start := 0; start < read; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if pdf[start] == 0 {
			start++
			continue
		}
		end := start + 1
		for end < read && pdf[end] != 0 {
			if end%2048 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			end++
		}
		run := pdf[start:end]
		if index == nil {
			// Les blocs fixes déjà consommés ne participent qu’à cet index.
			index = positions(ctx, append(blocks, fixed...))
		}
		repeat := index.ordered(ctx, run, &work)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if work < 0 {
			return wordLimit
		}
		start = end
		if repeat {
			repeated += len(run)
			continue
		}
		extra.count += len(run)
		extra.longest = max(extra.longest, len(run))
		if len(run) >= extraRunLimit {
			runs = append(runs, run)
		}
	}
	if repeated == 1 {
		i.warnings = append(i.warnings, "1 mot répété par la mise en page")
	} else if repeated > 1 {
		i.warnings = append(i.warnings, wordCount(repeated)+" répétés par la mise en page")
	}
	err := i.checkCounts(lost, extra, total, read)
	if len(runs) > 0 {
		err = fmt.Errorf("%w. %s", err, i.origins(ctx, v, runs))
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if order != nil {
		return order
	}
	if ambiguous > 0 {
		warning := "Attribution ambiguë de mots communs au corps ou aux annexes. Vérifiez l’ordre dans " + firstConflict
		if ambiguous > 1 {
			warning += fmt.Sprintf(" (%d parties concernées au total)", ambiguous)
		}
		i.warnings = append(i.warnings, warning)
	}
	return nil
}

// Un mot ne peut justifier deux positions dans une même reprise.
// Les paragraphes annexes indépendants ne sont pas recollés au corps.
// Index construit seulement si le PDF contient une suite supplémentaire.
type wordPositions map[uint32][]uint64

func positions(ctx context.Context, blocks [][]uint32) wordPositions {
	p := wordPositions{}
	for j, block := range blocks {
		for k, id := range block {
			if k%2048 == 0 && ctx.Err() != nil {
				return nil
			}
			p[id] = append(p[id], uint64(j)<<32|uint64(k))
		}
	}
	return p
}

func (p wordPositions) ordered(ctx context.Context, run []uint32, work *int) bool {
	var from uint64
	for {
		first := from
		for j, id := range run {
			*work--
			if *work < 0 || *work%2048 == 0 && ctx.Err() != nil {
				return false
			}
			list := p[id]
			// Au plus 21 comparaisons par recherche avec le plafond de mots.
			at, _ := slices.BinarySearch(list, from)
			if at == len(list) {
				return false
			}
			pos := list[at]
			if j == 0 {
				first = pos
			}
			if pos>>32 != first>>32 {
				// Recommencer au premier bloc où le mot manquant existe.
				from = pos &^ 0xffffffff
				break
			}
			from = pos + 1
			if j == len(run)-1 {
				return true
			}
		}
	}
}

func (i *inspection) checkCounts(lost, extra gaps, total, read int) error {
	var issue error
	if (i.unmapped > 0 && lost.count > 0) || lost.longest >= missingRunLimit || lost.count*100 > missingPercentLimit*total {
		if lost.count == 1 {
			issue = fmt.Errorf("%w : 1 mot sur %d introuvable dans le PDF", missing, total)
		} else {
			issue = fmt.Errorf("%w : %s sur %d introuvables dans le PDF, dont %d à la suite", missing, wordCount(lost.count), total, lost.longest)
		}
	} else if lost.count > 0 {
		form := "non retrouvés tels quels"
		if lost.count == 1 {
			form = "non retrouvé tel quel"
		}
		i.warnings = append(i.warnings, fmt.Sprintf("%s sur %d %s", wordCount(lost.count), total, form))
	}
	if extra.count > 0 {
		added := fmt.Errorf("texte en trop dans le PDF : %s sur %d sans correspondance, dont %d à la suite", wordCount(extra.count), read, extra.longest)
		if issue != nil {
			return fmt.Errorf("%w. %v", issue, added)
		}
		if extra.longest >= extraRunLimit {
			return added
		}
		i.warnings = append(i.warnings, wordCount(extra.count)+" du PDF sans correspondance dans le texte du fichier")
	}
	return issue
}

// Numérotation par défaut des notes de fin.
func roman(n int) string {
	var b strings.Builder
	for _, p := range []struct {
		value  int
		symbol string
	}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
		for n >= p.value {
			n -= p.value
			b.WriteString(p.symbol)
		}
	}
	return b.String()
}

var unreadableText = errors.New("conversion impossible à contrôler : texte du PDF illisible")

// explained dit si les codes illisibles correspondent à des signes du document
// absents du PDF. Un en-tête ou un titre répété peut perdre le même signe à
// chaque page. Une lettre ou un chiffre rare absent suffit à refuser : la
// comparaison des mots peut le confondre avec un numéro automatique (« １ » et « 1 »).
func (i *inspection) explained(source, got string, pages int) bool {
	lost := map[rune]int{}
	count := func(text string, n int) {
		for _, r := range text {
			switch {
			case r <= 126 || r == '\u2011' || unicode.In(r, unicode.M, unicode.C), r != '\u3000' && unicode.IsSpace(r):
			default:
				lost[unicode.ToLower(r)] += n // Word peut imprimer en capitales
			}
		}
	}
	count(source, 1)
	count(got, -1)
	signs := 0
	for r, n := range lost {
		if n <= 0 {
			continue
		}
		if unicode.In(r, unicode.L, unicode.N) {
			return false
		}
		signs += n
	}
	if len(i.running) > 0 || len(i.tableHeaders) > 0 {
		signs *= pages
	}
	return i.unmapped <= signs
}

func (i *inspection) validate(ctx context.Context, pdf []byte) (err error) {
	defer func() {
		if recover() != nil {
			err = incomplete
		}
	}()
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		return incomplete
	}
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	conf.ValidateLinks = false
	conf.Limits.MaxDecodeBytes = 64 << 20
	conf.Limits.MaxObjectCount = 100000
	conf.Limits.MaxXRefEntries = 100000
	doc, e := api.ReadAndValidate(ctx, bytes.NewReader(pdf), conf)
	if e != nil {
		return incomplete
	}
	if doc.PageCount < 1 {
		return incomplete
	}
	i.unmapped = 0
	var got strings.Builder
	characters := 0
	for page := 1; page <= doc.PageCount; page++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if page > 1 {
			got.WriteByte('\f')
		}
		if cause := i.readPage(ctx, doc, page, &got, &characters); cause != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if cause != noFontMap {
				cause = unexpectedPage
			}
			return fmt.Errorf("%w. Lecture interrompue à la page %d : %s. Exportez le document en PDF depuis Word.", i.unreadablePDF(doc.PageCount, characters), page, cause)
		}
	}
	source := i.text.String()
	err = i.compare(ctx, source[:i.bodyEnd], source[i.bodyEnd:], got.String(), doc.PageCount, characters)
	if err == nil && i.unmapped > 0 && !i.explained(source, got.String(), doc.PageCount) {
		err = missing
	}
	if err != nil && i.unmapped > 0 && ctx.Err() == nil {
		return fmt.Errorf("%w (%s) : %w", noCharacter, signCount(i.unmapped), err)
	}
	return err
}
