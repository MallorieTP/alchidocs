package lecture

import (
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

type token struct {
	k byte
	s string
}

func (t token) num() float64 {
	v, e := strconv.ParseFloat(t.s, 64)
	if t.k != '0' || e != nil || v > 1e9 || v < -1e9 {
		panic(ErrUnreadable)
	}
	return v
}

func (t token) integer() int {
	v := t.num()
	if float64(int(v)) != v {
		panic(ErrUnreadable)
	}
	return int(v)
}

type lexer struct {
	d *document
	b []byte
}

func space(c byte) bool { return c == 0 || c == 9 || c == 10 || c == 12 || c == 13 || c == 32 }
func delim(c byte) bool { return space(c) || strings.IndexByte("()<>[]{}/%", c) >= 0 }
func (l *lexer) pop() byte {
	if len(l.b) == 0 {
		panic(ErrUnreadable)
	}
	if len(l.b)%32768 == 0 {
		l.d.check()
	}
	c := l.b[0]
	l.b = l.b[1:]
	return c
}

func (l *lexer) next() token { return l.readToken(false) }

func (l *lexer) readToken(afterImage bool) token {
	l.d.ops++
	l.d.check()
	for len(l.b) > 0 {
		c := l.pop()
		if space(c) {
			continue
		}
		if c == '%' {
			comment := l.b
			for len(l.b) > 0 && l.b[0] != '\n' && l.b[0] != '\r' {
				l.pop()
			}
			// Un faux début de commentaire dans les pixels peut masquer la vraie fin.
			if afterImage && imageEnd(comment[:len(comment)-len(l.b)]) >= 0 {
				panic(ambiguousEnd)
			}
			continue
		}
		if c == '(' {
			var s []byte
			for depth := 1; depth > 0; {
				c = l.pop()
				switch c {
				case '(':
					depth++
				case ')':
					depth--
					if depth == 0 {
						break
					}
				case '\r':
					if len(l.b) > 0 && l.b[0] == '\n' {
						l.pop()
					}
					c = '\n'
				case '\\':
					c = l.pop()
					switch c {
					case '\n':
						continue
					case '\r':
						if len(l.b) > 0 && l.b[0] == '\n' {
							l.pop()
						}
						continue
					case 'n':
						c = '\n'
					case 'r':
						c = '\r'
					case 't':
						c = '\t'
					case 'b':
						c = '\b'
					case 'f':
						c = '\f'
					default:
						if c >= '0' && c <= '7' {
							c -= '0'
							for range 2 {
								if len(l.b) == 0 || l.b[0] < '0' || l.b[0] > '7' {
									break
								}
								c = c*8 + l.pop() - '0'
							}
						}
					}
				}
				if depth > 0 {
					s = append(s, c)
				}
				if len(s) > 1<<20 {
					panic(ErrTooBig)
				}
			}
			return token{'s', string(s)}
		}
		if (c == '<' || c == '>') && len(l.b) > 0 && l.b[0] == c {
			l.pop()
			return token{c, string([]byte{c, c})}
		}
		if c == '<' {
			var s []byte
			for c = l.pop(); c != '>'; c = l.pop() {
				if !space(c) {
					s = append(s, c)
				}
				if len(s) > 2<<20 {
					panic(ErrTooBig)
				}
			}
			if len(s)%2 != 0 {
				s = append(s, '0')
			}
			n, e := hex.Decode(s, s)
			if e != nil {
				panic(ErrUnreadable)
			}
			return token{'s', string(s[:n])}
		}
		if delim(c) && c != '/' {
			return token{c, string(c)}
		}
		n := 0
		for n < len(l.b) && n <= 4096 && !delim(l.b[n]) {
			n++
		}
		if n > 4096 {
			panic(ErrTooBig)
		}
		s := string(l.b[:n])
		l.b = l.b[n:]
		if c == '/' {
			name, e := types.DecodeName(s)
			if e != nil {
				panic(ErrUnreadable)
			}
			return token{'/', name}
		}
		k := byte('o')
		if c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.' {
			k = '0'
		}
		return token{k, string(c) + s}
	}
	return token{}
}
