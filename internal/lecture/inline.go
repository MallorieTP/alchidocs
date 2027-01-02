package lecture

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

var inlineKeys = map[string]string{"W": "Width", "H": "Height", "BPC": "BitsPerComponent", "CS": "ColorSpace", "F": "Filter", "D": "Decode", "DP": "DecodeParms", "IM": "ImageMask"}
var inlineFilters = map[string]string{"Fl": "FlateDecode", "AHx": "ASCIIHexDecode", "A85": "ASCII85Decode", "RL": "RunLengthDecode", "LZW": "LZWDecode", "DCT": "DCTDecode"}

// Les dictionnaires BI ne contiennent que des objets directs.
func (l *lexer) inlineValue(t token, depth int) types.Object {
	if depth > 6 {
		panic(ErrTooBig)
	}
	switch t.k {
	case '/':
		return types.Name(t.s)
	case '0':
		v := t.num()
		if v == float64(int(v)) {
			return types.Integer(v)
		}
		return types.Float(v)
	case 's':
		return types.HexLiteral(hex.EncodeToString([]byte(t.s)))
	case 'o':
		switch t.s {
		case "true", "false":
			return types.Boolean(t.s == "true")
		case "null":
			return nil
		}
	case '[':
		var a types.Array
		for t := l.next(); t.k != ']'; t = l.next() {
			if len(a) >= 32 {
				panic(ErrTooBig)
			}
			a = append(a, l.inlineValue(t, depth+1))
		}
		return a
	case '<':
		m := types.Dict{}
		for t := l.next(); t.k != '>'; t = l.next() {
			if t.k != '/' || len(m) >= 32 {
				panic(ErrUnreadable)
			}
			m[t.s] = l.inlineValue(l.next(), depth+1)
		}
		return m
	}
	panic(ErrUnreadable)
}

func (l *lexer) image(res types.Dict) (*types.StreamDict, bool) {
	m := types.Dict{}
	for {
		t := l.next()
		if t.k == 'o' && t.s == "ID" {
			break
		}
		if t.k != '/' || len(m) >= 32 {
			panic(ErrUnreadable)
		}
		key := t.s
		if k := inlineKeys[key]; k != "" {
			key = k
		}
		m[key] = l.inlineValue(l.next(), 0)
	}
	if c, ok := m["ColorSpace"].(types.Name); ok && l.d.components(c) == 0 {
		m["ColorSpace"] = l.d.dict(res["ColorSpace"])[string(c)]
	}
	img := &types.StreamDict{Dict: m}
	if f := m["Filter"]; f != nil {
		filters, ok := f.(types.Array)
		if !ok {
			filters = types.Array{f}
		}
		params := m["DecodeParms"]
		if a, ok := params.(types.Array); ok && len(a) != len(filters) {
			panic(ErrUnreadable)
		}
		for i, v := range filters {
			filter, ok := v.(types.Name)
			if !ok {
				panic(ErrUnreadable)
			}
			name := string(filter)
			if s := inlineFilters[name]; s != "" {
				name = s
			}
			p := params
			if a, ok := params.(types.Array); ok {
				p = a[i]
			}
			img.FilterPipeline = append(img.FilterPipeline, types.PDFFilter{Name: name, DecodeParms: l.d.dict(p)})
		}
	}
	if c := l.pop(); !space(c) {
		panic(ErrUnreadable)
	} else if c == '\r' && len(l.b) > 0 && l.b[0] == '\n' {
		l.pop()
	}
	n := l.imageLength(img)
	uncertain := n == -1
	if uncertain {
		n = imageEnd(l.b)
	}
	if n < 0 || n > len(l.b) {
		panic(ErrUnreadable)
	}
	img.Raw = l.b[:n]
	l.b = l.b[n:]
	if len(l.b) == 0 || !space(l.b[0]) {
		panic(ErrUnreadable)
	}
	if t := l.next(); t.k != 'o' || t.s != "EI" {
		panic(ErrUnreadable)
	}
	return img, uncertain
}

// Ne jamais prendre un « EI » contenu dans les pixels pour un opérateur.
func (l *lexer) imageLength(img *types.StreamDict) int {
	if len(img.FilterPipeline) == 0 {
		w, h, n, bits, _ := l.d.imageSize(img.Dict, true)
		if n == 0 {
			return -1
		}
		stride := (int64(w)*int64(n*bits) + 7) / 8
		if stride > int64(len(l.b))/int64(h) {
			panic(ErrUnreadable)
		}
		return int(stride) * h
	}
	switch img.FilterPipeline[0].Name {
	case "FlateDecode":
		// Le lecteur d'octets s'arrête exactement après la somme de contrôle.
		src := bytes.NewReader(l.b)
		z, err := zlib.NewReader(src)
		if err != nil {
			panic(ErrUnreadable)
		}
		left := int64(64<<20 - l.d.decoded)
		count, err := io.Copy(io.Discard, io.LimitReader(z, left+1))
		z.Close()
		if count > left {
			panic(ErrTooBig)
		}
		if err != nil {
			panic(ErrUnreadable)
		}
		return len(l.b) - src.Len()
	case "LZWDecode":
		left := int64(64<<20 - l.d.decoded)
		if left <= 0 {
			panic(ErrTooBig)
		}
		params := map[string]int{}
		if v := img.FilterPipeline[0].DecodeParms["EarlyChange"]; v != nil {
			params["EarlyChange"] = int(l.d.num(v))
		}
		codec, err := filter.NewFilter(filter.LZW, params, left)
		if err != nil {
			panic(ErrUnreadable)
		}
		src := bytes.NewReader(l.b)
		if _, err := codec.Decode(src); err != nil {
			panic(readError(err))
		}
		return len(l.b) - src.Len()
	case "ASCIIHexDecode":
		return bytes.IndexByte(l.b, '>') + 1
	case "ASCII85Decode":
		return bytes.Index(l.b, []byte("~>")) + 2
	case "DCTDecode":
		n, _ := jpegMarkers(l.b)
		return n
	case "RunLengthDecode":
		for i := 0; i < len(l.b); {
			n := int(l.b[i])
			if n == 128 {
				return i + 1
			}
			if n < 128 {
				i += n + 2
			} else {
				i += 2
			}
		}
	default:
		return -1
	}
	panic(ErrUnreadable)
}

const ambiguousEnd = refusal("fin d’image intégrée ambiguë")

// Prendre la première fin plausible. La lecture normale du contenu vérifie
// la suite jusqu'au prochain BI, sans rescanner les images suivantes.
func imageEnd(b []byte) int {
	for start := 0; start < len(b); {
		k := bytes.Index(b[start:], []byte("EI"))
		if k < 0 {
			break
		}
		i := start + k
		start = i + 2
		if i > 0 && space(b[i-1]) && (start == len(b) || space(b[start])) && clearAfterImage(b[start:]) {
			return i - 1
		}
	}
	return -1
}

// Contrôler le premier mot entier, sans inspecter une chaîne ou une image suivante.
func clearAfterImage(b []byte) bool {
	for len(b) > 0 && space(b[0]) {
		b = b[1:]
	}
	for _, c := range b {
		if delim(c) {
			break
		}
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}
