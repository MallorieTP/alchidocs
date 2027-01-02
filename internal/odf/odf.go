// Package odf écrit les parties communes aux documents OpenDocument 1.3.
package odf

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
)

const NS = ` office:version="1.3" xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" xmlns:number="urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0" xmlns:config="urn:oasis:names:tc:opendocument:xmlns:config:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0" xmlns:xlink="http://www.w3.org/1999/xlink"`

type Package struct {
	data     bytes.Buffer
	zip      *zip.Writer
	manifest strings.Builder
}

func New(kind string) (*Package, error) {
	p := new(Package)
	p.zip = zip.NewWriter(&p.data)
	mime := "application/vnd.oasis.opendocument." + kind
	// Aucun champ supplémentaire ni descripteur avant la partie suivante.
	size := uint64(len(mime))
	w, err := p.zip.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(mime)), CompressedSize64: size, UncompressedSize64: size, ReaderVersion: 20, CreatorVersion: 20})
	if err != nil {
		return nil, err
	}
	if _, err = io.WriteString(w, mime); err != nil {
		return nil, err
	}
	fmt.Fprintf(&p.manifest, `<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.3"><manifest:file-entry manifest:full-path="/" manifest:version="1.3" manifest:media-type="%s"/>`, mime)
	return p, nil
}

func (p *Package) Create(name, mime string) (io.Writer, error) {
	fmt.Fprintf(&p.manifest, `<manifest:file-entry manifest:full-path="%s" manifest:media-type="%s"/>`, name, mime)
	return p.zip.Create(name)
}

func (p *Package) Add(name, mime string, data []byte) error {
	w, err := p.Create(name, mime)
	if err == nil {
		_, err = w.Write(data)
	}
	return err
}

func (p *Package) Finish() ([]byte, error) {
	w, err := p.zip.Create("META-INF/manifest.xml")
	if err != nil {
		return nil, err
	}
	p.manifest.WriteString("</manifest:manifest>")
	if _, err = io.WriteString(w, p.manifest.String()); err != nil {
		return nil, err
	}
	if err = p.zip.Close(); err != nil {
		return nil, err
	}
	return p.data.Bytes(), nil
}

// Les lecteurs ODF réduisent les suites d'espaces ordinaires.
func Text(w io.Writer, s string) {
	for len(s) > 0 {
		i := strings.IndexAny(s, " \t\n\r")
		if i < 0 {
			xml.EscapeText(w, []byte(s))
			return
		}
		xml.EscapeText(w, []byte(s[:i]))
		ch := s[i]
		s = s[i+1:]
		switch ch {
		case ' ':
			n := len(s)
			s = strings.TrimLeft(s, " ")
			fmt.Fprintf(w, `<text:s text:c="%d"/>`, n-len(s)+1)
		case '\t':
			io.WriteString(w, "<text:tab/>")
		default:
			if ch == '\r' {
				s = strings.TrimPrefix(s, "\n")
			}
			io.WriteString(w, "<text:line-break/>")
		}
	}
}
