package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"alchidocs/internal/run"
)

const (
	openXML        = "http://schemas.openxmlformats.org/"
	mainMIME       = "application/vnd.openxmlformats-officedocument."
	wordMain       = "word/document.xml"
	wordNS         = openXML + "wordprocessingml/2006/main"
	wordMIME       = mainMIME + "wordprocessingml.document.main+xml"
	macroMIME      = "application/vnd.ms-word.document.macroEnabled.main+xml"
	oldFormat      = "ancien format : enregistrez-le en .docx ou exportez-le en PDF depuis son application"
	excludedFormat = "Excel et PowerPoint ne sont pas encore pris en charge : exportez le document en PDF depuis son application"
)

var le = binary.LittleEndian

// Le mode images laisse aussi les sept formats refusés à leur place.
func recognized(name string) bool {
	return formatError(name) != unknownFormat
}

var chartRefusal = refused("graphique : exportez le document en PDF depuis Word")
var unknownFormat = refused("format inconnu")
var excluded = refused(excludedFormat)
var legacy = errors.New(oldFormat)

func formatError(name string) error {
	if run.WordFile(name) {
		return nil
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".doc":
		return legacy
	case ".xlsx", ".xlsm", ".pptx", ".pptm", ".xls", ".ppt":
		return excluded
	}
	return unknownFormat
}

type inspection struct {
	entries                     []*zip.File
	descriptions                map[string][]textSpan
	placeholders                map[string]bool
	boxText, plainText, picture bool
	running                     []runningPart
	tableHeaders                []tableSpan
	unmapped                    int
	automatic
	warnings                               []string
	ctx                                    context.Context
	roles                                  map[string]string
	usedStories                            map[string]bool
	references                             map[string]string
	notes                                  map[string]bool
	omitted                                map[string]bool
	bodyEnd                                int
	variant, vector, embedded, missingFont bool
	members                                map[string]string
	mime, body, relationship, macros       bool
	audit
}

func refused(reason string) error { return fmt.Errorf("%w : %s", ErrUnsafe, reason) }

func limit(reason string) error { return fmt.Errorf("%w : %s", ErrLimit, reason) }

const MaxExpanded = 100 << 20
const MaxEntry = 16 << 20
const MaxEntries = 4096

var ErrUnsafe = errors.New("document refusé")
var ErrLimit = errors.New("limite bureautique")

func anyPart(s string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func Preflight(name string, data []byte) (*inspection, error) {
	return inspect(context.Background(), name, data)
}
func inspect(ctx context.Context, name string, data []byte) (*inspection, error) {
	if err := formatError(name); err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > MaxInput {
		return nil, limit("fichier vide ou supérieur à 20 Mio")
	}
	i := &inspection{
		automatic:    automatic{usedStyles: map[string]bool{}, numberedStyles: map[string]bool{}, basedOn: map[string]string{}},
		placeholders: map[string]bool{}, omitted: map[string]bool{}, ctx: ctx, macros: strings.EqualFold(filepath.Ext(name), ".docm"),
		roles: map[string]string{}, usedStories: map[string]bool{},
		members: map[string]string{}, notes: map[string]bool{}, references: map[string]string{},
	}
	if err := i.archive(data); err != nil {
		return i, err
	}
	i.checkStyles()
	for _, found := range i.notes {
		if !found {
			return i, refused("note Word référencée absente")
		}
	}
	return i, nil
}

func (i *inspection) archive(data []byte) error {
	if bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0")) {
		return refused("document chiffré ou ancien format binaire")
	}
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return refused("ce fichier n’est pas une archive bureautique")
	}
	// Le nombre et la taille de l'index sont bornés avant toute allocation par archive/zip.
	if len(data) < 22 || string(data[len(data)-22:len(data)-18]) != "PK\x05\x06" {
		return refused("archive tronquée ou commentée")
	}
	end := data[len(data)-22:]
	if binary.LittleEndian.Uint16(end[10:]) > MaxEntries || binary.LittleEndian.Uint32(end[12:]) > 1<<20 {
		return limit("index trop volumineux")
	}
	if uint64(le.Uint32(end[16:]))+uint64(le.Uint32(end[12:])) != uint64(len(data)-22) || le.Uint32(end[4:]) != 0 || le.Uint16(end[8:]) != le.Uint16(end[10:]) {
		return refused("index ZIP incohérent")
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return refused("archive illisible ou tronquée")
	}
	if len(z.File) != int(le.Uint16(end[10:])) {
		return refused("nombre de parties incohérent")
	}
	if len(z.File) > MaxEntries {
		return limit("trop de fichiers dans l’archive")
	}
	var expanded uint64
	next := 0
	for _, f := range z.File {
		if err := i.ctx.Err(); err != nil {
			return err
		}
		n := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(n)
		if n == "" || !utf8.ValidString(n) || strings.ContainsAny(n, "\\:%\x00?#") || strings.HasPrefix(n, "/") || path.Clean(n) != n || strings.HasPrefix(n, "../") || n == ".." || n == "." || (!f.Mode().IsRegular() && !f.Mode().IsDir()) || i.members[key] != "" {
			return refused("chemin interdit ou en double dans l’archive")
		}
		i.members[key] = f.Name
		if f.Flags&0x41 != 0 || anyPart(key, []string{"encryptedpackage", "encryptioninfo"}) {
			return refused("fichier chiffré")
		}
		if f.UncompressedSize64 > MaxEntry || f.UncompressedSize64 > MaxExpanded-expanded {
			return limit("taille décompressée excessive")
		}
		expanded += f.UncompressedSize64
		if f.CompressedSize64 > uint64(len(data)) || f.UncompressedSize64 > 200*f.CompressedSize64 {
			return limit("compression excessive")
		}
		// Exclure les données intercalées et les divergences entre index et en-têtes locaux.
		offset, err := f.DataOffset()
		if err != nil || next+30 > len(data) || offset+int64(f.CompressedSize64) > int64(len(data)) {
			return refused("archive incomplète")
		}
		h := data[next:]
		le := binary.LittleEndian
		if string(h[:4]) != "PK\x03\x04" || le.Uint16(h[6:]) != f.Flags || le.Uint16(h[8:]) != f.Method || int(offset) != next+30+len(f.Name)+int(le.Uint16(h[28:])) || int(le.Uint16(h[26:])) != len(f.Name) || string(h[30:30+len(f.Name)]) != f.Name {
			return refused("index de l’archive incohérent")
		}
		next = int(offset) + int(f.CompressedSize64)
		// Tailles du répertoire central. Le lecteur vérifie les données et le CRC.
		if f.Flags&8 != 0 {
			if bytes.HasPrefix(data[next:], []byte("PK\x07\x08")) {
				next += 4
			}
			next += 12
		}
		if next > len(data) {
			return refused("descripteur tronqué")
		}
		if key == "xl/workbook.xml" || key == "ppt/presentation.xml" || key == "mimetype" {
			return refused("formats mélangés")
		}
		if fixedRoles[key] != "macro" && anyPart("/"+key+"/", []string{"vba", "/basic/", "/scripts/", "/macrosheets/", "/customui/"}) {
			return refused("macro ou script")
		}
		if strings.Contains("/"+key+"/", "/webextensions/") {
			return refused("objet incorporé ou connexion externe")
		}
	}
	if uint64(next) != uint64(binary.LittleEndian.Uint32(end[16:])) || !bytes.HasPrefix(data[next:], []byte("PK\x01\x02")) {
		return refused("index inattendu")
	}
	i.entries = z.File
	// Lire toutes les relations avant de classer les parties, indépendamment de l'ordre du ZIP.
	var parts []*zip.File
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			if f.UncompressedSize64 != 0 {
				return refused("répertoire non vide")
			}
			continue
		}
		if strings.HasSuffix(strings.ToLower(f.Name), ".rels") {
			if err := i.classify(f.Name); err != nil {
				return err
			}
			if err := i.member(f); err != nil {
				return err
			}
		} else {
			parts = append(parts, f)
		}
	}
	// Le corps désigne les en-têtes, pieds et notes utilisés. Le lire en premier.
	var main *zip.File
	for _, f := range parts {
		if err := i.classify(f.Name); err != nil {
			return err
		}
		if i.roles[f.Name] == "document" {
			main = f
		}
	}
	if main == nil {
		return unusualStructure
	}
	if err := i.member(main); err != nil {
		return err
	}
	i.bodyEnd = i.text.Len()
	for _, f := range parts {
		if f == main {
			continue
		}
		start := i.text.Len()
		if err := i.member(f); err != nil {
			return err
		}
		role := i.roles[f.Name]
		if i.usedStories[f.Name] && (role == "hdr" || role == "ftr") {
			i.running = append(i.running, runningPart{textSpan{start, i.text.Len()}, role})
		}
	}
	if !i.mime || !i.body || !i.relationship {
		return refused("structure absente ou incompatible avec l’extension")
	}
	return nil
}

func (i *inspection) member(f *zip.File) error {
	if err := i.ctx.Err(); err != nil {
		return err
	}
	r, e := f.Open()
	if e != nil {
		return refused("élément illisible")
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
	if e != nil || uint64(len(b)) != f.UncompressedSize64 || crc32.ChecksumIEEE(b) != f.CRC32 {
		return refused("élément endommagé")
	}
	if i.roles[f.Name] == "relations" {
		return i.xml(f.Name, b)
	}
	ext := strings.ToLower(path.Ext(f.Name))
	switch i.roles[f.Name] {
	case "customXml", "metadata", "stylesWithEffects", "font", "printerSettings":
		return nil
	case "image":
		switch ext {
		case ".png", ".jpg", ".jpeg", ".jfif", ".gif", ".tiff", ".tif", ".bmp", ".emf", ".wmf", ".svg", ".webp", ".ico", ".wdp", ".eps":
			return nil
		}
		return refused("type de média non reconnu")
	}
	if i.omitted[f.Name] {
		return nil
	}
	switch ext {
	case ".vml", ".xml", ".rdf":
		return i.xml(f.Name, b)
	}
	return refused("élément binaire ou format interne non autorisé")
}

// topdf peut imprimer les commentaires. Seul l’auxiliaire prépare cette
// vue transitoire après contrôle du ZIP. Seuls les XML retouchés sont recomprimés.
func (i *inspection) renderInput(data []byte) ([]byte, error) {
	if len(i.omitted) == 0 && len(i.descriptions) == 0 {
		return data, nil
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	out := zip.NewWriter(&buf)
	for _, f := range z.File {
		if err := i.ctx.Err(); err != nil {
			return nil, err
		}
		if i.omitted[f.Name] {
			continue
		}
		if spans := i.descriptions[f.Name]; len(spans) > 0 {
			if err := withoutDescriptions(out, f, spans); err != nil {
				return nil, err
			}
			continue
		}
		if err := out.Copy(f); err != nil {
			return nil, err
		}
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxInput {
		return nil, limit("archive de rendu trop volumineuse")
	}
	return buf.Bytes(), nil
}

// Conserver les préfixes XML et les autres attributs octet pour octet.
func withoutDescriptions(out *zip.Writer, f *zip.File, spans []textSpan) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := out.Create(f.Name)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
	if err != nil || uint64(len(b)) != f.UncompressedSize64 {
		return refused("XML de rendu illisible")
	}
	at := 0
	for _, span := range spans {
		if _, err := w.Write(b[at:span.start]); err != nil {
			return err
		}
		at = span.end
	}
	_, err = w.Write(b[at:])
	return err
}
