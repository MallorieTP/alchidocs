package lecture

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/text/encoding/charmap"
)

type codeRange struct{ lo, hi string }
type cmap struct {
	ranges []codeRange
	text   map[string]string
	cid    map[string]int
}

func code(s string) int {
	if len(s) < 1 || len(s) > 4 {
		panic(ErrUnreadable)
	}
	n := 0
	for i := range len(s) {
		n = n*256 + int(s[i])
	}
	return n
}

func unichars(s string) string {
	if len(s)%2 != 0 || len(s) > 128 {
		return ""
	}
	var u []uint16
	for i := 0; i < len(s); i += 2 {
		u = append(u, uint16(s[i])<<8|uint16(s[i+1]))
	}
	v := string(utf16.Decode(u))
	if strings.ContainsAny(v, "\uFFFD\x00") {
		return ""
	}
	return v
}

func increment(s string, n int) string {
	a := []byte(s)
	for i := len(a) - 1; i >= 0 && n > 0; i-- {
		n += int(a[i])
		a[i] = byte(n)
		n >>= 8
	}
	if n != 0 {
		panic(ErrUnreadable)
	}
	return string(a)
}

func (d *document) readMap(o types.Object) cmap {
	s := d.get(o).(types.StreamDict)
	l := lexer{d, d.stream(s)}
	m := cmap{text: map[string]string{}, cid: map[string]int{}}
	str := func() string {
		t := l.next()
		if t.k != 's' {
			panic(ErrUnreadable)
		}
		return t.s
	}
	var prev token
	for {
		t := l.next()
		if t.k == 0 {
			return m
		}
		switch t.s {
		case "usecmap":
			panic(refusal(Uncertain))
		case "begincodespacerange", "beginbfchar", "beginbfrange", "begincidchar", "begincidrange":
			n := prev.integer()
			for range n {
				lo := str()
				hi := lo
				if strings.HasSuffix(t.s, "range") {
					hi = str()
				}
				count := code(hi) - code(lo) + 1
				if len(lo) != len(hi) || count <= 0 {
					panic(ErrUnreadable)
				}
				if t.s == "begincodespacerange" {
					if len(m.ranges) >= 128 {
						panic(ErrTooBig)
					}
					m.ranges = append(m.ranges, codeRange{lo, hi})
					continue
				}
				d.mappings += count
				d.check()
				v := l.next()
				if v.k == 's' && len(v.s) > 128 {
					panic(ErrTooBig)
				}
				for i := range count {
					if i%1024 == 0 {
						d.check()
					}
					key := increment(lo, i)
					if strings.HasPrefix(t.s, "begincid") {
						if _, exists := m.cid[key]; exists {
							panic(ErrUnreadable)
						}
						m.cid[key] = v.integer() + i
						continue
					}
					var dst string
					switch v.k {
					case '[':
						dst = str()
					case 's':
						dst = increment(v.s, i)
					default:
						panic(ErrUnreadable)
					}
					if _, ok := m.text[key]; ok {
						panic(ErrUnreadable)
					}
					m.text[key] = unichars(dst)
				}
				if v.k == '[' && l.next().k != ']' {
					panic(ErrUnreadable)
				}
			}
			if l.next().s != "end"+t.s[5:] {
				panic(ErrUnreadable)
			}
		}
		prev = t
	}
}

type face struct {
	bold, italic    bool
	multi, identity bool
	mapping, enc    cmap
	simple          [256]string
	widths          map[int]float64
	dw              float64
	base            string
	type3           bool
	fontMatrix      matrix
	bbox            []float64
}

func (d *document) loadFont(o types.Object) *face {
	ref, indirect := o.(types.IndirectRef)
	if f := d.fonts[ref]; indirect && f != nil {
		return f
	}
	// Une CMap refusée ne doit jamais laisser une police à moitié initialisée.
	f := d.parseFont(d.dict(o))
	if indirect {
		d.fonts[ref] = f
	}
	return f
}

func (d *document) parseFont(m types.Dict) *face {
	d.work += 256
	d.check()
	f := &face{widths: map[int]float64{}, dw: -1}
	if d.layout {
		d.style(f, m)
	}
	if d.get(m["Subtype"]) == types.Name("Type3") {
		f.type3 = true
		if len(d.array(m["FontMatrix"])) == 6 && len(d.array(m["FontBBox"])) == 4 {
			f.fontMatrix = matrix(d.nums(m["FontMatrix"], 6))
			f.bbox = d.nums(m["FontBBox"], 4)
		}
		if w := d.array(m["Widths"]); len(w) <= 256 && m["FirstChar"] != nil {
			first := int(d.num(m["FirstChar"]))
			for i, v := range w {
				f.widths[first+i] = d.num(v)
			}
		}
		return f
	}
	if m["ToUnicode"] != nil {
		f.mapping = d.readMap(m["ToUnicode"])
	}
	enc := d.get(m["Encoding"])
	if d.get(m["Subtype"]) == types.Name("Type0") {
		base, _ := d.get(m["BaseFont"]).(types.Name)
		f.base = string(base)
		f.multi = true
		f.dw = 1000
		if stream, ok := enc.(types.StreamDict); ok {
			if stream.Dict["WMode"] != nil && d.num(stream.Dict["WMode"]) != 0 {
				panic(refusal(Uncertain))
			}
			f.enc = d.readMap(enc)
		} else {
			if enc != types.Name("Identity-H") {
				panic(refusal("encodage de police Type0 non pris en charge"))
			}
			f.identity = true
		}
		sub := d.dict(d.array(m["DescendantFonts"])[0])
		if d.layout {
			d.style(f, sub)
		}
		if sub["DW"] != nil {
			f.dw = d.num(sub["DW"])
		}
		w := d.array(sub["W"])
		for len(w) > 0 {
			start := int(d.num(w[0]))
			a := d.array(w[1])
			if a != nil {
				d.mappings += len(a)
				d.check()
				for i, v := range a {
					f.widths[start+i] = d.num(v)
				}
				w = w[2:]
			} else {
				end := int(d.num(w[1]))
				width := d.num(w[2])
				if start < 0 || end > 65535 || end < start {
					panic(ErrUnreadable)
				}
				d.mappings += end - start + 1
				d.check()
				for i := start; i <= end; i++ {
					f.widths[i] = width
				}
				w = w[3:]
			}
		}
		return f
	}
	base, _ := d.get(m["BaseFont"]).(types.Name)
	f.base = string(base)
	desc := d.dict(m["FontDescriptor"])
	if w := d.array(m["Widths"]); len(w) > 0 {
		if len(w) > 256 {
			panic(ErrUnreadable)
		}
		first := int(d.num(m["FirstChar"]))
		for i, v := range w {
			f.widths[first+i] = d.num(v)
		}
		if desc["MissingWidth"] != nil {
			f.dw = d.num(desc["MissingWidth"])
		}
	}
	name, _ := enc.(types.Name)
	e := d.dict(enc)
	if e != nil {
		name, _ = d.get(e["BaseEncoding"]).(types.Name)
	}
	for i := range 256 {
		var r rune
		switch name {
		case "WinAnsiEncoding":
			if i >= 32 && i != 127 {
				r = charmap.Windows1252.DecodeByte(byte(i))
			}
		case "MacRomanEncoding":
			if i >= 32 && i != 127 {
				r = charmap.Macintosh.DecodeByte(byte(i))
			}
		case "", "StandardEncoding":
			if i >= 32 && i <= 126 {
				r = rune(i)
			}
			if f.base == "Symbol" || f.base == "ZapfDingbats" {
				r = special(f.base, i)
			} else if name == "" && !font.IsCoreFont(f.base) {
				// Le codage interne d'une police incorporée n'est pas forcément Standard.
				r = 0
			} else if x := standard[i]; x != 0 {
				r = x
			}
		}
		if r != 0 && r != utf8.RuneError {
			f.simple[i] = string(r)
		}
	}
	pos := 0
	for _, o := range d.array(e["Differences"]) {
		d.work++
		d.check()
		switch v := d.get(o).(type) {
		case types.Integer:
			pos = int(v)
		case types.Name:
			f.simple[pos] = glyphName(string(v))
			pos++
		default:
			panic(ErrUnreadable)
		}
	}
	if f.mapping.text != nil {
		embedded := false
		for _, key := range []string{"FontFile", "FontFile2", "FontFile3"} {
			if _, ok := d.get(desc[key]).(types.StreamDict); ok {
				embedded = true
				break
			}
		}
		for i, s := range f.simple {
			v, ok := f.mapping.text[string([]byte{byte(i)})]
			if !ok || s == "" || s == v {
				continue
			}
			// L'incorporation ne résout pas deux lectures incompatibles d'un chiffre.
			if !embedded && font.IsCoreFont(f.base) || digits(s) && digits(v) {
				panic(refusal("ToUnicode contredit l’encodage de la police"))
			}
		}
	}
	return f
}

// Ne pas attribuer aux symboles la lettre latine de même code.
func special(base string, id int) rune {
	if id == 32 {
		return ' '
	}
	if base == "ZapfDingbats" {
		switch id {
		case 33:
			return '✁'
		case 34:
			return '✂'
		case 51:
			return '✓'
		case 52:
			return '✔'
		case 55:
			return '✗'
		case 56:
			return '✘'
		}
		if id >= 172 && id <= 181 {
			return rune(0x2460 + id - 172)
		}
		return 0
	}
	if id >= 65 && id <= 90 {
		return []rune("ΑΒΧΔΕΦΓΗΙϑΚΛΜΝΟΠΘΡΣΤΥςΩΞΨΖ")[id-65]
	}
	if id >= 97 && id <= 122 {
		return []rune("αβχδεφγηιϕκλμνοπθρστυϖωξψζ")[id-97]
	}
	if strings.ContainsRune("!#%&()+,./0123456789:;<=>?[]_{|}", rune(id)) {
		return rune(id)
	}
	switch id {
	case 45:
		return '−'
	case 176:
		return '°'
	case 177:
		return '±'
	case 180:
		return '×'
	case 184:
		return '÷'
	case 185:
		return '≠'
	}
	return 0
}

var standard = map[int]rune{39: '’', 96: '‘', 161: '¡', 162: '¢', 163: '£', 164: '⁄', 165: '¥', 166: 'ƒ', 167: '§', 168: '¤', 169: '\'', 170: '“', 171: '«', 172: '‹', 173: '›', 174: 'ﬁ', 175: 'ﬂ', 177: '–', 178: '†', 179: '‡', 180: '·', 182: '¶', 183: '•', 184: '‚', 185: '„', 186: '”', 187: '»', 188: '…', 189: '‰', 191: '¿', 193: '\x60', 194: '´', 195: 'ˆ', 196: '˜', 197: '¯', 198: '˘', 199: '˙', 200: '¨', 202: '˚', 203: '¸', 205: '˝', 206: '˛', 207: 'ˇ', 208: '—', 225: 'Æ', 227: 'ª', 232: 'Ł', 233: 'Ø', 234: 'Œ', 235: 'º', 241: 'æ', 245: 'ı', 248: 'ł', 249: 'ø', 250: 'œ', 251: 'ß'}
var names = func() map[string]string {
	m := map[string]string{"Euro": "€", "minus": "−", "oe": "œ", "OE": "Œ", "fi": "ﬁ", "fl": "ﬂ", "endash": "–", "emdash": "—", "quotedblleft": "“", "quotedblright": "”", "quoteright": "’", "quoteleft": "‘", "ellipsis": "…", "bullet": "•", "nonbreakingspace": "\u00a0"}
	for i, n := range strings.Fields("space exclam quotedbl numbersign dollar percent ampersand quotesingle parenleft parenright asterisk plus comma hyphen period slash zero one two three four five six seven eight nine colon semicolon less equal greater question at A B C D E F G H I J K L M N O P Q R S T U V W X Y Z bracketleft backslash bracketright asciicircum underscore grave a b c d e f g h i j k l m n o p q r s t u v w x y z braceleft bar braceright asciitilde") {
		m[n] = string(rune(i + 32))
	}
	for i, n := range strings.Fields("nbspace exclamdown cent sterling currency yen brokenbar section dieresis copyright ordfeminine guillemotleft logicalnot sfthyphen registered macron degree plusminus twosuperior threesuperior acute mu paragraph periodcentered cedilla onesuperior ordmasculine guillemotright onequarter onehalf threequarters questiondown Agrave Aacute Acircumflex Atilde Adieresis Aring AE Ccedilla Egrave Eacute Ecircumflex Edieresis Igrave Iacute Icircumflex Idieresis Eth Ntilde Ograve Oacute Ocircumflex Otilde Odieresis multiply Oslash Ugrave Uacute Ucircumflex Udieresis Yacute Thorn germandbls agrave aacute acircumflex atilde adieresis aring ae ccedilla egrave eacute ecircumflex edieresis igrave iacute icircumflex idieresis eth ntilde ograve oacute ocircumflex otilde odieresis divide oslash ugrave uacute ucircumflex udieresis yacute thorn ydieresis") {
		m[n] = string(rune(i + 160))
	}
	return m
}()

func glyphName(s string) string {
	s, _, _ = strings.Cut(s, ".")
	if v, ok := names[s]; ok {
		return v
	}
	if strings.HasPrefix(s, "uni") && len(s) == 7 {
		s = s[3:]
	} else if strings.HasPrefix(s, "u") && len(s) >= 5 && len(s) <= 7 {
		s = s[1:]
	} else {
		return ""
	}
	v, e := strconv.ParseUint(s, 16, 32)
	if e != nil || !utf8.ValidRune(rune(v)) || v == 0 {
		return ""
	}
	return string(rune(v))
}

func (f *face) glyph(d *document, s string) (int, string, float64) {
	if f == nil {
		return 1, "", -1
	}
	n := 1
	if f.multi {
		ranges := f.enc.ranges
		if f.identity {
			n = 2
		} else {
			if len(ranges) == 0 {
				ranges = f.mapping.ranges
			}
			n = 0
			for _, a := range ranges {
				k := len(a.lo)
				if len(s) >= k && s[:k] >= a.lo && s[:k] <= a.hi {
					if n != 0 && n != k {
						return 1, "", -1
					}
					n = k
				}
			}
			if n == 0 {
				for k := 1; k <= min(4, len(s)); k++ {
					if _, ok := f.mapping.text[s[:k]]; ok {
						if n != 0 {
							return 1, "", -1
						}
						n = k
					}
				}
			}
		}
	}
	if n == 0 || n > len(s) {
		return 1, "", -1
	}
	key := s[:n]
	v := f.mapping.text[key]
	id := code(key)
	if !f.multi && f.mapping.text == nil {
		v = f.simple[id]
	}
	if f.multi && !f.identity {
		cid, ok := f.enc.cid[key]
		if !ok {
			return n, v, -1
		}
		id = cid
	}
	w, ok := f.widths[id]
	if !ok {
		w = f.dw
	}
	if !f.multi && len(f.widths) == 0 && font.IsCoreFont(f.base) {
		r, size := utf8.DecodeRuneInString(f.simple[id])
		b, valid := charmap.Windows1252.EncodeRune(r)
		if f.base == "Symbol" || f.base == "ZapfDingbats" {
			b = byte(id)
			valid = v != "" || f.simple[id] != ""
			size = len(f.simple[id])
		}
		if valid && size == len(f.simple[id]) {
			width, err := font.CharWidth(d.ctx, f.base, rune(b))
			if err == nil {
				w = float64(width)
			}
		}
	}
	return n, v, w * .001
}

func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }
