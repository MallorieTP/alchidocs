package lecture

import (
	"math"
	"sort"
	"unicode"
)

// Sans Tc, trois lettres régulièrement espacées servent de témoin.
// Appeler séparément de chaque côté d'un filet.
func LetterSpacing(line []Glyph) {
	type style struct {
		font       *face
		em, height float64
	}
	type group struct {
		start, end int
		style      style
		gap        float64
	}
	var numbers []group
	letters := map[style][]float64{}
	apply := func(g group) {
		for k := g.start; k < g.end; k++ {
			line[k].Spacing = g.gap
			line[k].inferred = true
		}
	}
	boundary := func(i int) bool {
		if i == 0 || i == len(line) {
			return true
		}
		a, b := line[i-1], line[i]
		return a.SpaceAfter || b.Spaced || b.X-a.End > .19*min(a.Em, b.Em)
	}
	for i := 0; i < len(line); {
		a := line[i]
		j := i + 1
		var spacing float64
		for j < len(line) {
			prev, c := line[j-1], line[j]
			gap := c.X - prev.End
			if prev.SpaceAfter || c.Spaced || c.font != a.font || c.Height != a.Height || c.Em != a.Em ||
				c.Rise != a.Rise || c.Spacing != 0 || a.Spacing != 0 || math.Abs(gap) > .6*a.Em+1e-6 {
				break
			}
			if j == i+1 {
				spacing = gap
			} else if math.Abs(spacing-gap) > .03 {
				break
			}
			j++
		}
		// Une régularité limitée au début ou à la fin ne suffit pas.
		if j-i >= 3 && math.Abs(spacing) >= .025 && boundary(i) && boundary(j) {
			count, numeric := 0, true
			for _, c := range line[i:j] {
				for _, r := range c.Text {
					if unicode.IsLetter(r) {
						count++
					}
					if !unicode.IsDigit(r) && !unicode.IsPunct(r) {
						numeric = false
					}
				}
			}
			g := group{i, j, style{a.font, a.Em, a.Height}, spacing}
			if count >= 3 {
				apply(g)
				letters[g.style] = append(letters[g.style], spacing)
			} else if numeric {
				numbers = append(numbers, g)
			}
		}
		if j == i+2 && boundary(i+1) {
			i++
		} else {
			i = j
		}
	}
	// Le mot témoin peut suivre les chiffres, dans le même fragment de ligne.
	for _, gaps := range letters {
		sort.Float64s(gaps)
	}
	for _, g := range numbers {
		gaps := letters[g.style]
		i := sort.SearchFloat64s(gaps, g.gap-.03)
		if i < len(gaps) && gaps[i] <= g.gap+.03 {
			apply(g)
		}
	}
}

func (a Glyph) Gap(b Glyph) float64 {
	gap := b.X - a.End
	if a.inferred {
		if b.inferred && (math.Abs(gap-a.Spacing) <= .03 || gap-a.Spacing > .19*min(a.Em, b.Em)) {
			return gap - a.Spacing
		}
		return gap
	}
	// Td, Tm et T* remplacent l'avance, sauf s'ils retombent dessus : sous le même Tc,
	// une position arrondie au dixième de point reste cette avance.
	same := 1e-6
	if a.Spacing == b.Spacing {
		same = .06
	}
	if b.follows && b.Order == a.Order+1 || math.Abs(gap-a.Spacing) < same {
		return gap - a.Spacing
	}
	return gap
}
