// Package office prépare les conversions bureautiques sans modifier l'original.
// Le moteur externe n'est jamais exécuté en production tant que son isolation OS
// n'est pas implémentée et qualifiée. Une prélecture ne constitue PAS un sandbox.
package office

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const MaxInput = 20 << 20
const MaxExpanded = 100 << 20
const MaxEntry = 16 << 20
const MaxEntries = 1000
const MaxOutput = 50 << 20

var ErrIsolationRequired = errors.New("conversion Office désactivée : environnement d'exécution isolé non qualifié")
var ErrUnsupported = errors.New("format Office non accepté dans le sous-ensemble expérimental")
var ErrUnsafe = errors.New("contenu bureautique actif ou non sûr refusé")
var ErrLimit = errors.New("document bureautique hors limites")

type Plan struct {
	Extension   string
	PDFFilter   string
	InputFilter string
}

var formats = map[string]Plan{
	".docx": {".docx", "writer_pdf_Export", ""},
	".xlsx": {".xlsx", "calc_pdf_Export", ""},
	".pptx": {".pptx", "impress_pdf_Export", ""},
	".odt":  {".odt", "writer_pdf_Export", ""},
	".ods":  {".ods", "calc_pdf_Export", ""},
	".odp":  {".odp", "impress_pdf_Export", ""},
	".txt":  {".txt", "writer_pdf_Export", "Text (encoded):UTF8,LF"},
	".rtf":  {".rtf", "writer_pdf_Export", ""},
	".csv":  {".csv", "calc_pdf_Export", "Text - txt - csv (StarCalc):44,34,76,1,,1036,true,false,false,false,false,0,false"},
}

// PlanFor classifie une extension, mais ne valide pas les octets et ne les ouvre pas.
func PlanFor(name string) (Plan, error) {
	p, ok := formats[strings.ToLower(filepath.Ext(name))]
	if !ok {
		return Plan{}, ErrUnsupported
	}
	return p, nil
}

// ConversionDisponible reste fail closed. L'activation future exige un vrai adaptateur
// à privilèges minimaux, réseau interdit et une validation indépendante de la sortie.
func ConversionDisponible() error { return ErrIsolationRequired }

// Preflight vérifie un sous-ensemble volontairement strict : pas de macros,
// objets externes, formules, liens distants ou documents binaires hérités. Le
// résultat n'autorise jamais à lancer LibreOffice sur une machine hôte.
func Preflight(name string, data []byte) (Plan, error) {
	p, err := PlanFor(name)
	if err != nil {
		return Plan{}, err
	}
	if len(data) == 0 || len(data) > MaxInput {
		return Plan{}, ErrLimit
	}
	switch p.Extension {
	case ".txt", ".csv", ".rtf":
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return Plan{}, ErrUnsafe
		}
		if p.Extension == ".csv" {
			reader := csv.NewReader(bytes.NewReader(data))
			reader.FieldsPerRecord = -1
			for rows := 0; ; rows++ {
				record, err := reader.Read()
				if err == io.EOF {
					break
				}
				if err != nil {
					return Plan{}, ErrUnsafe
				}
				if rows >= 10000 || len(record) > 256 {
					return Plan{}, ErrLimit
				}
				for _, cell := range record {
					cell = strings.TrimSpace(cell)
					if len(cell) > 8192 {
						return Plan{}, ErrLimit
					}
					if len(cell) > 0 && strings.ContainsRune("=+-@", rune(cell[0])) {
						return Plan{}, ErrUnsafe
					}
				}
			}
		}
		if p.Extension == ".rtf" {
			// RTF accepte des représentations échappées et extensibles : ce filtre ne
			// constitue pas une désinfection. Seul un lecteur isolé serait admissible.
			s := strings.ToLower(string(data))
			if !strings.HasPrefix(s, "{\\rtf1") {
				return Plan{}, ErrUnsafe
			}
			for _, token := range []string{"\\object", "\\objdata", "\\field", "\\filetbl", "\\datastore", "\\bin", "\\pict", "\\dde", "\\datafield", "\\link"} {
				if strings.Contains(s, token) {
					return Plan{}, ErrUnsafe
				}
			}
		}
	default:
		if err := inspectZip(p.Extension, data); err != nil {
			return Plan{}, err
		}
	}
	return p, nil
}

func inspectZip(ext string, data []byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ErrUnsafe
	}
	if len(z.File) > MaxEntries {
		return ErrLimit
	}
	files := map[string]bool{}
	var expanded uint64
	contentType := false
	mainPart := false
	for _, f := range z.File {
		n := f.Name
		clean := strings.TrimSuffix(n, "/")
		if clean == "" || strings.ContainsAny(n, "\\:\x00") || strings.HasPrefix(n, "/") || path.Clean(clean) != clean || strings.HasPrefix(clean, "../") || clean == ".." || f.Mode()&os.ModeSymlink != 0 || (!f.Mode().IsRegular() && !f.FileInfo().IsDir()) || f.Flags&1 != 0 {
			return ErrUnsafe
		}
		// Reject duplicate names even when a case-insensitive filesystem might collide.
		key := strings.ToLower(clean)
		if files[key] {
			return ErrUnsafe
		}
		files[key] = true
		if anyPart(key, []string{"vbaproject", "vbasignature", "/embeddings/", "/externallinks/", "oleobject", "/activex/", "/basic/", "basic/", "scripts/", "/scripts/", "/customui/", "encryptedpackage", "encryptioninfo"}) {
			return ErrUnsafe
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > MaxEntry || f.UncompressedSize64 > MaxExpanded-expanded {
			return ErrLimit
		}
		expanded += f.UncompressedSize64
		// Only inspect XML and MIME metadata; don't extract arbitrary members.
		if key == "mimetype" || strings.HasSuffix(key, ".xml") || strings.HasSuffix(key, ".rels") {
			r, err := f.Open()
			if err != nil {
				return ErrUnsafe
			}
			b, readErr := io.ReadAll(io.LimitReader(r, MaxEntry+1))
			closeErr := r.Close()
			if readErr != nil || closeErr != nil || len(b) > MaxEntry || uint64(len(b)) != f.UncompressedSize64 {
				return ErrUnsafe
			}
			if key == "mimetype" {
				expected := map[string]string{".odt": "application/vnd.oasis.opendocument.text", ".ods": "application/vnd.oasis.opendocument.spreadsheet", ".odp": "application/vnd.oasis.opendocument.presentation"}[ext]
				if expected == "" || string(b) != expected {
					return ErrUnsafe
				}
				contentType = true
			} else {
				if err := inspectXML(key, b); err != nil {
					return err
				}
				if key == "[content_types].xml" {
					// Require the format-specific Office main media type and reject macro-enabled.
					k := strings.ToLower(string(b))
					mime := map[string]string{".docx": "wordprocessingml.document.main+xml", ".xlsx": "spreadsheetml.sheet.main+xml", ".pptx": "presentationml.presentation.main+xml"}[ext]
					if mime == "" || !strings.Contains(k, mime) || strings.Contains(k, "macroenabled") {
						return ErrUnsafe
					}
					contentType = true
				}
			}
		}
		expected := map[string]string{".docx": "word/document.xml", ".xlsx": "xl/workbook.xml", ".pptx": "ppt/presentation.xml", ".odt": "content.xml", ".ods": "content.xml", ".odp": "content.xml"}[ext]
		if key == expected {
			mainPart = true
		}
	}
	if !contentType || !mainPart {
		return ErrUnsafe
	}
	return nil
}
func anyPart(s string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func inspectXML(member string, data []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	for count := 0; ; count++ {
		token, e := dec.Token()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return ErrUnsafe
		}
		if count > 500000 {
			return ErrLimit
		}
		switch t := token.(type) {
		case xml.Directive:
			return ErrUnsafe // Includes DTD/entity declarations.
		case xml.StartElement:
			depth++
			if depth > 128 {
				return ErrLimit
			}
			local := strings.ToLower(t.Name.Local)
			if local == "f" || local == "formula" || local == "ddelink" || local == "ddelinks" || local == "externalreference" || local == "oleobject" || local == "script" || local == "event-listener" || local == "event-listeners" || local == "instrtext" || local == "fldsimple" {
				return ErrUnsafe
			}
			for _, a := range t.Attr {
				k := strings.ToLower(a.Name.Local)
				v := strings.TrimSpace(a.Value)
				lv := strings.ToLower(v)
				if k == "targetmode" && lv == "external" {
					return ErrUnsafe
				}
				if k == "formula" || k == "ddeservice" || k == "dde-service" || k == "dde-topic" || k == "dde-item" {
					return ErrUnsafe
				}
				if (k == "href" || k == "target" || k == "src") && externalReference(member, v) {
					return ErrUnsafe
				}
			}
		case xml.EndElement:
			depth--
		}
	}
}
func externalReference(member, v string) bool {
	v = strings.TrimSpace(v)
	// Reject encoded, URI, filesystem and network references. Only relative
	// package paths and internal fragments belong to this narrow subset.
	if strings.ContainsAny(v, "\\:%\x00\r\n\t") || strings.HasPrefix(v, "/") {
		return true
	}
	if v == "" || strings.HasPrefix(v, "#") {
		return false
	}
	base := "."
	if strings.HasSuffix(member, ".rels") {
		// word/_rels/document.xml.rels -> relationship base word ; _rels/.rels -> .
		base = path.Dir(path.Dir(member))
	}
	resolved := path.Clean(path.Join(base, v))
	return resolved == ".." || strings.HasPrefix(resolved, "../")
}

// profileRegistry is a NEW temporary profile: level 3 (very high), no trusted
// locations added, no inherited user registry. Not a substitute for OS isolation.
const profileRegistry = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
 <item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="MacroSecurityLevel" oor:op="fuse"><value>3</value></prop><prop oor:name="DisableMacrosExecution" oor:op="fuse"><value>true</value></prop><prop oor:name="BlockUntrustedRefererLinks" oor:op="fuse"><value>true</value></prop></item>
</oor:items>`

const pdfOptions = `{"ExportFormFields":{"type":"boolean","value":"false"},"IsAddStream":{"type":"boolean","value":"false"},"ExportNotes":{"type":"boolean","value":"false"},"ExportHiddenSlides":{"type":"boolean","value":"false"},"SelectPdfVersion":{"type":"long","value":"2"}}`

// FixtureArgs builds a subprocess description only; production never calls an
// executable with these parameters yet. URI must be the fresh profile directory
// in the dedicated test and all three paths must be confined by its caller.
func fixtureArgs(p Plan, profileURI, input, out string) ([]string, error) {
	expected, err := PlanFor(input)
	if err != nil || p != expected || !strings.HasPrefix(profileURI, "file:///") || !filepath.IsAbs(input) || !filepath.IsAbs(out) {
		return nil, fmt.Errorf("%w: arguments", ErrUnsafe)
	}
	args := []string{"-env:UserInstallation=" + profileURI, "--headless", "--nologo", "--nodefault", "--norestore"}
	if p.InputFilter != "" {
		args = append(args, "--infilter="+p.InputFilter)
	}
	return append(args, "--convert-to", "pdf:"+p.PDFFilter+":"+pdfOptions, "--outdir", out, input), nil
}
