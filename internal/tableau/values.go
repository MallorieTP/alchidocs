package tableau

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	frenchDate = regexp.MustCompile("^[0-9]{2}/[0-9]{2}/[0-9]{4}$")
	isoDate    = regexp.MustCompile("^[0-9]{4}-[0-9]{2}-[0-9]{2}$")
	telephone  = regexp.MustCompile("^(?:\\+[0-9]{1,3}[ .-]?)?(?:[0-9]{2}[ .-]){3,}[0-9]{2}$")
	monthFirst = regexp.MustCompile("(?i)(?:^|[^\\pL/.-])mm?\\s*[/.-]\\s*(?:dd?|jj?)\\b")
	anglo      = regexp.MustCompile("(?i)\\$|(?:^|[^0-9.,])[0-9]{1,3}(?:,[0-9]{3})+\\.[0-9]+(?:$|[^0-9.,])|\\b(?:usd|amount|balance|price|quantity|qty|due|paid|payment|deposit|withdrawal)\\b")
	decimal    = regexp.MustCompile("^-?[0-9]+(?:\\.[0-9]+)?$")
)
var earliest = time.Date(1900, 3, 1, 0, 0, 0, 0, time.UTC)

// La légende peut se trouver hors des grilles, voire sur une autre page.
func mentionsMonthFirst(chars []letter) bool {
	var b strings.Builder
	for _, c := range chars {
		b.WriteString(c.Text)
	}
	return strings.Contains(strings.ToUpper(b.String()), "MM/DD")
}

func hasUSDate(rows [][]Cell) bool {
	for _, row := range rows {
		for _, c := range row {
			if strings.Count(c.Text, "/") == 2 {
				if d, err := time.Parse("1/2/2006", c.Text); err == nil && d.Day() > 12 {
					return true
				}
			}
		}
	}
	return false
}

func date(s string) (time.Time, bool) {
	layout := "02/01/2006"
	if isoDate.MatchString(s) {
		layout = "2006-01-02"
	} else if !frenchDate.MatchString(s) {
		return time.Time{}, false
	}
	t, e := time.Parse(layout, s)
	if e != nil || t.Before(earliest) {
		return time.Time{}, true
	}
	return t, true
}

func digits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func opposite(b byte) byte {
	if b == '.' {
		return ','
	}
	return '.'
}

// Une ponctuation isolée suivie de trois chiffres peut servir aux milliers.
func parseNumber(s string, hint byte) (Cell, byte) {
	var no Cell
	if len(s) > 64 {
		return no, 0
	}
	s = strings.Map(func(r rune) rune {
		if r == '\u00a0' || r == '\u202f' || r == '\u2009' {
			return ' '
		}
		return r
	}, s)
	c := Cell{Kind: Number, Percent: strings.HasSuffix(s, "%")}
	if c.Percent {
		s = strings.TrimSuffix(strings.TrimSuffix(s, "%"), " ")
	}
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign = "-"
		s = s[1:]
	}
	sep := byte(0)
	if i := strings.LastIndexAny(s, ",."); i >= 0 {
		sep = s[i]
		if strings.Count(s, string(sep)) > 1 {
			sep = opposite(sep)
		} else if i >= 1 && i <= 3 && s[:i] != "0" && len(s)-i == 4 && digits(s[:i]) {
			if hint == 0 {
				return no, 0
			}
			sep = hint
		}
	}
	whole, frac := s, ""
	if sep != 0 {
		if i := strings.IndexByte(s, sep); i >= 0 {
			whole, frac = s[:i], s[i+1:]
			if !digits(frac) {
				return no, 0
			}
		}
	}
	if i := strings.IndexAny(whole, " ,."); i >= 0 {
		if i > 3 {
			return no, 0
		}
		parts := strings.Split(whole, string(whole[i]))
		for j, p := range parts {
			if !digits(p) || j > 0 && len(p) != 3 {
				return no, 0
			}
		}
		whole = strings.Join(parts, "")
		c.Grouped = true
	}
	if !digits(whole) || len(whole) > 1 && whole[0] == '0' || len(whole)+len(frac) > 15 {
		return no, 0
	}
	c.Number = sign + whole
	if frac != "" {
		c.Number += "." + frac
		c.Decimals = len(frac)
	}
	return c, sep
}

func identifier(s string) bool {
	if telephone.MatchString(s) || strings.HasPrefix(s, "+") {
		return true
	}
	s = strings.TrimPrefix(s, "-")
	if len(s) > 1 && s[0] == '0' && s[1] >= '0' && s[1] <= '9' {
		return true
	}
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n > 15 || n > 0 && strings.IndexFunc(s, unicode.IsLetter) >= 0
}

func codeTitle(s string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '°'
	}) {
		switch word {
		case "code", "réf", "ref", "référence", "reference", "n°", "nº", "numéro", "numero",
			"téléphone", "telephone", "tél", "tel", "compte", "siret", "siren", "iban",
			"identifiant", "matricule", "lot", "série", "serie":
			return true
		}
	}
	return false
}

type columnInfo struct {
	keepText, evidence         bool
	english, slashes, dayFirst bool // indices de l'ordre jour/mois, jugés sur tout le document
	decimal                    byte
}

// Décider du séparateur avant toute réunion de pages.
func classify(ctx context.Context, t *Table) []columnInfo {
	columns := make([]columnInfo, len(t.Rows[0]))
	// « 1,169.28 », « $ » ou « Amount » annoncent un relevé où 09/04 peut être le 4 septembre.
	english := false
	for i, row := range t.Rows {
		if i%1024 == 0 && ctx.Err() != nil {
			panic(ctx.Err())
		}
		for _, c := range row {
			english = english || anglo.MatchString(c.Text) || monthFirst.MatchString(c.Text)
		}
	}
	for col := range t.Rows[0] {
		info := &columns[col]
		info.english = english
		var hint byte
		var conflict, keep, badDate bool
		if codeTitle(t.Rows[max(0, t.Header-1)][col].Text) {
			info.keepText = true
			continue
		}
		american := monthFirst.MatchString(t.Rows[max(0, t.Header-1)][col].Text)
		for i, row := range t.Rows[t.Header:] {
			if i%1024 == 0 && ctx.Err() != nil {
				panic(ctx.Err())
			}
			if row[col].raised {
				continue
			}
			s := row[col].Text
			if v, ok := date(s); ok {
				badDate = badDate || v.IsZero()
				if frenchDate.MatchString(s) {
					info.slashes = true
					info.dayFirst = info.dayFirst || v.Day() > 12
				}
				continue
			}
			if identifier(s) {
				keep = true
				break
			}
			if _, sep := parseNumber(s, 0); sep != 0 {
				conflict = conflict || hint != 0 && hint != sep
				hint = sep
			}
		}
		if keep || badDate || info.slashes && american {
			info.keepText = true
			continue
		}
		if conflict {
			info.decimal = '?'
			hint = 0
		} else {
			info.decimal = hint
		}
		allTyped, nonEmpty := true, false
		for i, row := range t.Rows[t.Header:] {
			if i%1024 == 0 && ctx.Err() != nil {
				panic(ctx.Err())
			}
			c := &row[col]
			if c.Kind == Empty {
				continue
			}
			nonEmpty = true
			if c.raised {
				allTyped = false
				continue
			}
			if v, ok := date(c.Text); ok {
				c.Kind = Date
				c.Date = v
				continue
			}
			if n, _ := parseNumber(c.Text, hint); n.Kind == Number {
				n.Text = c.Text
				n.Right = c.Right
				*c = n
			} else {
				allTyped = false
			}
		}
		info.evidence = nonEmpty && allTyped && t.Header > 0 && strings.IndexFunc(t.Rows[t.Header-1][col].Text, unicode.IsLetter) >= 0
	}
	return columns
}

// Un seul passage en fin de relevé, même si le premier code ou la première date impossible arrive très tard.
func (g *grid) protectText(ctx context.Context, american bool) {
	if g.FirstPage == g.LastPage && !american {
		return
	}
	for col, info := range g.columns {
		if !info.keepText && !(american && info.slashes) {
			continue
		}
		for i, row := range g.Rows[g.Header:] {
			if i%1024 == 0 && ctx.Err() != nil {
				panic(ctx.Err())
			}
			c := row[col]
			ambiguous := c.Kind == Date && c.Date.Day() <= 12 && frenchDate.MatchString(c.Text)
			if info.keepText && (c.Kind == Number || c.Kind == Date) || american && ambiguous {
				row[col] = Cell{Kind: Text, Text: c.Text, Right: c.Right}
			}
		}
	}
}
