// Package group réunit les fichiers d'un même document d'après leur nom.
//
// Une marque explicite en fin de nom rattache toujours le fichier au nom sans la
// marque : « (N) » ; « vN » après un espace, « _ » ou « - » ; « page N » après un
// espace ; « pN » après « _ » ou « - » (N de 1 à 99). Un simple numéro (« _N »,
// « -N ») ne le rattache que si un fichier porte exactement le nom sans le numéro.
package group

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

type Group struct {
	Name  string   // nom du PDF sans extension, casse du premier fichier du groupe
	Files []string // noms de fichiers, dans l'ordre des pages
}

var (
	// « (N) », « vN », « page N », « _pN » ou « -pN » en fin de nom, rien d'autre.
	explicitMark = regexp.MustCompile(`(?i)^(.*?)(?:\s*\((\d{1,2})\)|[ _-]v(\d{1,2})| page +(\d{1,2})|[_-]p(\d{1,2}))$`)
	// « _N », « -N » en fin de nom.
	simpleMark = regexp.MustCompile(`^(.*?)[_-](\d{1,2})$`)
)

type file struct {
	name, stem string
	base       string // stem sans la marque ; égal à stem si aucune marque n'est retenue
	page       int    // numéro de la marque, 0 sans marque
}

// splitMark sépare la marque du nom. ok est faux s'il n'y a pas de marque,
// si le numéro vaut 0 ou s'il ne resterait rien du nom.
func splitMark(re *regexp.Regexp, stem string) (base string, page int, ok bool) {
	m := re.FindStringSubmatch(stem)
	if m == nil {
		return "", 0, false
	}
	base = strings.TrimSpace(m[1])
	page, _ = strconv.Atoi(strings.Join(m[2:], "")) // une seule alternative capture
	return base, page, base != "" && page > 0
}

// key compare les noms sans tenir compte de la casse, des espaces répétés, ni de la
// façon d'écrire les accents. Un nom qui n'est pas de l'UTF-8 garde sa casse.
func key(s string) string {
	s = spaces(s)
	if !utf8.ValidString(s) {
		return s // ToLower confondrait tous les octets hors UTF-8
	}
	return strings.ToLower(s)
}

// spaces ne sert qu'à comparer : le nom qui ouvre le fichier n'est jamais changé. NFC :
// « é » en une lettre (Windows) ou en deux (Mac, certains téléphones) est le même.
func spaces(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), " ") }

// keyFor rend key, sauf pour les documents où deux fichiers portent le même nom à
// la casse près (« A.jpg » et « a.jpg »). Seul un système qui distingue les
// majuscules, comme Linux, le permet : ce sont deux documents, et pour eux la casse
// compte. Pour tous les autres, elle ne compte pas plus que sous Windows.
func keyFor(names []string) func(string) string {
	first, exact := map[string]string{}, map[string]bool{}
	for _, name := range names {
		folded := strings.ToLower(norm.NFC.String(name))
		if other, found := first[folded]; !found {
			first[folded] = name
			continue
		} else if norm.NFC.String(other) == norm.NFC.String(name) {
			continue
		}
		s := stem(name)
		exact[key(s)] = true
		for _, mark := range []*regexp.Regexp{explicitMark, simpleMark} {
			if base, _, ok := splitMark(mark, s); ok {
				exact[key(base)] = true
			}
		}
	}
	return func(s string) string {
		if k := key(s); !exact[k] {
			return k
		}
		return spaces(s)
	}
}

// stem rend le nom sans son extension.
func stem(name string) string {
	return strings.TrimRightFunc(strings.TrimSuffix(name, filepath.Ext(name)), unicode.IsSpace)
}

// Make regroupe les fichiers d'un même lot. names : noms avec extension.
// Le résultat est trié par Name.
func Make(names []string, enabled bool) []Group {
	files := make([]file, len(names))
	stems := map[string]bool{}
	key := keyFor(names)
	for i, name := range names {
		s := stem(name)
		files[i] = file{name: name, stem: s, base: s}
		stems[key(s)] = true
	}

	if enabled {
		for i := range files {
			f := &files[i]
			if base, page, ok := splitMark(explicitMark, f.stem); ok {
				f.base, f.page = base, page
			} else if base, page, ok := splitMark(simpleMark, f.stem); ok && stems[key(base)] {
				f.base, f.page = base, page
			}
		}
	}

	// L'ordre des pages est fixé avant la répartition en groupes.
	slices.SortFunc(files, func(a, b file) int {
		return cmp.Or(cmp.Compare(a.page, b.page), cmp.Compare(a.name, b.name))
	})

	var groups []Group
	index := map[string]int{}
	for _, f := range files {
		k := key(f.base)
		i, found := index[k]
		if !found || !enabled {
			i = len(groups)
			index[k] = i
			groups = append(groups, Group{Name: f.base})
		}
		groups[i].Files = append(groups[i].Files, f.name)
	}
	slices.SortStableFunc(groups, func(a, b Group) int { return cmp.Compare(a.Name, b.Name) })
	return groups
}
