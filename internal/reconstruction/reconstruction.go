package reconstruction

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxPages    = 100
	maxInput    = 128 << 20
	maxManifest = 4 << 20
	maxText     = 2 << 20
	maxBreaks   = 200_000 // sauts de ligne et tabulations, toutes pages réunies
	maxImage    = 20 << 20
	maxPixels   = 25_000_000
	maxCells    = 10000
	nsRel       = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsPkg       = "http://schemas.openxmlformats.org/package/2006/relationships"
	nsCT        = "http://schemas.openxmlformats.org/package/2006/content-types"
	nsP         = "http://schemas.openxmlformats.org/presentationml/2006/main"
	nsA         = "http://schemas.openxmlformats.org/drawingml/2006/main"
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var safeHash = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
var decimal = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// Le contrat accepte les champs d'information supplémentaires du fournisseur
// de rendus. Les champs nécessaires à la reconstruction sont validés strictement.
type Page struct {
	Number int    `json:"number"`
	File   string `json:"file"`
	Width  int    `json:"width_px"`
	Height int    `json:"height_px"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	Format       string `json:"format"`
	SourceSHA256 string `json:"source_sha256"`
	Pages        []Page `json:"pages"`
}
type Cell struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}
type Table struct {
	Page int      `json:"page"`
	Rows [][]Cell `json:"rows"`
}
type Tables struct {
	Format       string  `json:"format"`
	SourceSHA256 string  `json:"source_sha256"`
	PageCount    int     `json:"page_count"`
	Verified     bool    `json:"verified"`
	Verification string  `json:"verification"`
	Tables       []Table `json:"tables"`
}
type Part struct {
	Name string
	Data []byte
}
type ImagePage struct {
	Width, Height int
	Data          []byte
}
type Output struct {
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
	Bytes    int    `json:"bytes"`
	Notice   string `json:"notice"`
}
type Report struct {
	Engine              string   `json:"engine"`
	InputManifestSHA256 string   `json:"input_manifest_sha256"`
	SourceSHA256        string   `json:"source_sha256"`
	Mode                string   `json:"mode"`
	Outputs             []Output `json:"outputs"`
	Warnings            []string `json:"warnings"`
}

func fail(s string) error    { return errors.New(s) }
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func equalHash(want, actual string) bool {
	return safeHash.MatchString(want) && strings.EqualFold(want, actual)
}
func readBounded(r *os.Root, name string, cap int64) ([]byte, error) {
	if !safeName.MatchString(name) || name == "." || name == ".." {
		return nil, fail("nom de fichier simple exigé (aucun chemin)")
	}
	f, e := r.Open(name)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > cap {
		return nil, fail("entrée non régulière ou trop volumineuse")
	}
	b, e := io.ReadAll(io.LimitReader(f, cap+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > cap {
		return nil, fail("entrée trop volumineuse")
	}
	return b, nil
}
func readVerified(r *os.Root, name, want string, limit int64) ([]byte, error) {
	b, e := readBounded(r, name, limit)
	if e != nil {
		return nil, e
	}
	if !equalHash(want, digest(b)) {
		return nil, fail("empreinte d'une entrée normalisée non concordante")
	}
	return b, nil
}
func validXML(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if !(c == 9 || c == 10 || c == 13 || (c >= 0x20 && c <= 0xd7ff) || (c >= 0xe000 && c <= 0xfffd) || (c >= 0x10000 && c <= 0x10ffff)) {
			return false
		}
	}
	return true
}
func esc(s string) string   { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }
func p(name, s string) Part { return Part{name, []byte(s)} }
func pack(parts []Part) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	seen := map[string]bool{}
	for _, p := range parts {
		if seen[p.Name] {
			return nil, fail("partie dupliquée")
		}
		seen[p.Name] = true
		w, e := z.Create(p.Name)
		if e != nil {
			return nil, e
		}
		if _, e = w.Write(p.Data); e != nil {
			return nil, e
		}
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	if b.Len() > maxInput {
		return nil, fail("sortie volumineuse")
	}
	return b.Bytes(), nil
}
func ctStart() string {
	return `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="` + nsCT + `"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`
}
func override(name, typ string) string {
	return `<Override PartName="` + name + `" ContentType="` + typ + `"/>`
}
func relStart() string {
	return `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="` + nsPkg + `">`
}
func rel(id, typ, target string) string {
	return `<Relationship Id="` + id + `" Type="` + nsRel + `/` + typ + `" Target="` + target + `"/>`
}
func rootRels(target string) Part {
	return p("_rels/.rels", relStart()+rel("rId1", "officeDocument", target)+`</Relationships>`)
}
func parseManifest(b []byte, source string) (Manifest, error) {
	var m Manifest
	if e := json.Unmarshal(b, &m); e != nil {
		return m, e
	}
	if !equalHash(m.SourceSHA256, source) {
		return m, fail("empreinte PDF source différente")
	}
	if len(m.Pages) == 0 || len(m.Pages) > maxPages {
		return m, fail("nombre de pages hors limite")
	}
	seen := map[string]bool{}
	for i, x := range m.Pages {
		if x.Number != i+1 || !safeName.MatchString(x.File) || !safeHash.MatchString(x.SHA256) || seen[strings.ToLower(x.File)] {
			return m, fail("pages manquantes, désordonnées ou dupliquées")
		}
		seen[strings.ToLower(x.File)] = true
	}
	return m, nil
}
func paragraph(text string, bold bool) string {
	var b strings.Builder
	b.WriteString(`<w:p><w:r>`)
	if bold {
		b.WriteString(`<w:rPr><w:b/></w:rPr>`)
	}
	for i, s := range strings.Split(text, "\t") {
		if i > 0 {
			b.WriteString(`<w:tab/>`)
		}
		b.WriteString(`<w:t xml:space="preserve">` + esc(s) + `</w:t>`)
	}
	b.WriteString(`</w:r></w:p>`)
	return b.String()
}
func docx(r *os.Root, m Manifest) ([]byte, error) {
	mode := strings.ToLower(m.Format)
	if mode != "ocr" && mode != "ocr-txt" && mode != "txt" && mode != "text" && mode != "extracted" {
		return nil, fail("manifest texte/OCR exigé")
	}
	var body strings.Builder
	body.WriteString(paragraph("RECONSTRUCTION DU PDF — TEXTE ÉDITABLE, MISE EN PAGE NON RECONSTITUÉE", true))
	if mode == "ocr" || mode == "ocr-txt" {
		body.WriteString(paragraph("Transcription OCR automatique : approximations possibles. Relire le PDF original.", false))
	} else {
		body.WriteString(paragraph("Texte extrait : ordre de lecture, tableaux et mise en forme d'origine non garantis. Relire le PDF original.", false))
	}
	total, breaks := 0, 0
	for i, x := range m.Pages {
		b, e := readVerified(r, x.File, x.SHA256, maxText)
		if e != nil {
			return nil, e
		}
		total += len(b)
		if total > maxText {
			return nil, fail("texte total trop volumineux")
		}
		s := strings.TrimPrefix(string(b), "\uFEFF")
		if !validXML(s) {
			return nil, fail("texte UTF-8 ou caractères XML invalides")
		}
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
		// Chacune devient une balise : sans limite, un petit texte donne un document énorme.
		breaks += strings.Count(s, "\n") + strings.Count(s, "\t")
		if breaks > maxBreaks {
			return nil, fail("trop de sauts de ligne ou de tabulations")
		}
		if i > 0 {
			body.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
		}
		body.WriteString(paragraph(fmt.Sprintf("Page source %d", x.Number), true))
		if strings.TrimSpace(s) == "" {
			body.WriteString(paragraph("[Aucun texte fourni pour cette page : consulter le PDF original.]", false))
		}
		for _, line := range strings.Split(s, "\n") {
			body.WriteString(paragraph(line, false))
		}
	}
	body.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>`)
	doc := `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body.String() + `</w:body></w:document>`
	return pack([]Part{p("[Content_Types].xml", ctStart()+override("/word/document.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml")+`</Types>`), rootRels("word/document.xml"), p("word/document.xml", doc)})
}
func images(r *os.Root, m Manifest) ([]ImagePage, error) {
	if format := strings.ToLower(m.Format); format != "png" && format != "jpeg" && format != "jpg" && format != "images" {
		return nil, fail("manifest d'images exigé")
	}
	var result []ImagePage
	total := 0
	for _, pg := range m.Pages {
		b, e := readVerified(r, pg.File, pg.SHA256, maxImage)
		if e != nil {
			return nil, e
		}
		config, kind, e := image.DecodeConfig(bytes.NewReader(b))
		if e != nil {
			return nil, fail("image de page illisible")
		}
		if declared := strings.ToLower(m.Format); (declared == "png" && kind != "png") || ((declared == "jpeg" || declared == "jpg") && kind != "jpeg") {
			return nil, fail("format annoncé de l’image différent")
		}
		if (kind != "png" && kind != "jpeg") || config.Width != pg.Width || config.Height != pg.Height || config.Width <= 0 || config.Height <= 0 || config.Width > 12000 || config.Height > 12000 || int64(config.Width)*int64(config.Height) > maxPixels {
			return nil, fail("dimensions d'image incohérentes ou trop grandes")
		}
		im, _, e := image.Decode(bytes.NewReader(b))
		if e != nil {
			return nil, fail("image de page corrompue")
		}
		var clean bytes.Buffer
		if e = png.Encode(&clean, im); e != nil {
			return nil, e
		}
		total += clean.Len()
		if total > maxInput {
			return nil, fail("images totales trop volumineuses")
		}
		result = append(result, ImagePage{config.Width, config.Height, clean.Bytes()})
	}
	return result, nil
}
func pTree() string {
	return `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
}
func pNamespaces() string {
	return ` xmlns:p="` + nsP + `" xmlns:a="` + nsA + `" xmlns:r="` + nsRel + `"`
}
func theme() string {
	return `<?xml version="1.0" encoding="UTF-8"?><a:theme xmlns:a="` + nsA + `" name="Simple"><a:themeElements><a:clrScheme name="Simple"><a:dk1><a:srgbClr val="000000"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1><a:dk2><a:srgbClr val="333333"/></a:dk2><a:lt2><a:srgbClr val="EEEEEE"/></a:lt2><a:accent1><a:srgbClr val="467886"/></a:accent1><a:accent2><a:srgbClr val="A04040"/></a:accent2><a:accent3><a:srgbClr val="47855A"/></a:accent3><a:accent4><a:srgbClr val="A08840"/></a:accent4><a:accent5><a:srgbClr val="606BA0"/></a:accent5><a:accent6><a:srgbClr val="777777"/></a:accent6><a:hlink><a:srgbClr val="2845A0"/></a:hlink><a:folHlink><a:srgbClr val="7B4893"/></a:folHlink></a:clrScheme><a:fontScheme name="Arial"><a:majorFont><a:latin typeface="Arial"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont><a:minorFont><a:latin typeface="Arial"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont></a:fontScheme><a:fmtScheme name="Simple"><a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst><a:lnStyleLst>` + strings.Repeat(`<a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:prstDash val="solid"/></a:ln>`, 3) + `</a:lnStyleLst><a:effectStyleLst>` + strings.Repeat(`<a:effectStyle><a:effectLst/></a:effectStyle>`, 3) + `</a:effectStyleLst><a:bgFillStyleLst>` + strings.Repeat(`<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`, 3) + `</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`
}
func pptx(ims []ImagePage) ([]byte, error) {
	// Une taille globale de présentation ; pages de proportions différentes centrées sans recadrage.
	const W int64 = 9144000
	ratio := float64(ims[0].Height) / float64(ims[0].Width)
	if ratio < 0.4 {
		ratio = 0.4
	}
	if ratio > 2.0 {
		ratio = 2.0
	}
	H := int64(float64(W)*ratio) + 320000
	avail := H - 320000
	ct := ctStart() + `<Default Extension="png" ContentType="image/png"/>` + override("/ppt/presentation.xml", "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml") + override("/ppt/slideMasters/slideMaster1.xml", "application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml") + override("/ppt/slideLayouts/slideLayout1.xml", "application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml") + override("/ppt/theme/theme1.xml", "application/vnd.openxmlformats-officedocument.theme+xml")
	master := `<?xml version="1.0" encoding="UTF-8"?><p:sldMaster` + pNamespaces() + `><p:cSld><p:spTree>` + pTree() + `</p:spTree></p:cSld><p:clrMap accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" bg1="lt1" bg2="lt2" tx1="dk1" tx2="dk2" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`
	layout := `<?xml version="1.0" encoding="UTF-8"?><p:sldLayout` + pNamespaces() + ` type="blank" preserve="1"><p:cSld name="Blank"><p:spTree>` + pTree() + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`
	parts := []Part{rootRels("ppt/presentation.xml"), p("ppt/slideMasters/slideMaster1.xml", master), p("ppt/slideMasters/_rels/slideMaster1.xml.rels", relStart()+rel("rId1", "slideLayout", "../slideLayouts/slideLayout1.xml")+rel("rId2", "theme", "../theme/theme1.xml")+`</Relationships>`), p("ppt/slideLayouts/slideLayout1.xml", layout), p("ppt/slideLayouts/_rels/slideLayout1.xml.rels", relStart()+rel("rId1", "slideMaster", "../slideMasters/slideMaster1.xml")+`</Relationships>`), p("ppt/theme/theme1.xml", theme())}
	pres := `<?xml version="1.0" encoding="UTF-8"?><p:presentation` + pNamespaces() + `><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst>`
	rels := relStart() + rel("rId1", "slideMaster", "slideMasters/slideMaster1.xml")
	for i, im := range ims {
		n := i + 1
		k := strconv.Itoa(n)
		picW := W
		picH := int64(float64(picW) * float64(im.Height) / float64(im.Width))
		if picH > avail {
			picH = avail
			picW = int64(float64(picH) * float64(im.Width) / float64(im.Height))
		}
		x, y := (W-picW)/2, (avail-picH)/2
		pic := fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="2" name="Page PDF %d" descr="Page PDF %d, image non éditable"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="rId2"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`, n, n, x, y, picW, picH)
		footer := fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Avertissement"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="0" y="%d"/><a:ext cx="%d" cy="320000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="EEEEEE"/></a:solidFill><a:ln><a:noFill/></a:ln></p:spPr><p:txBody><a:bodyPr anchor="ctr" lIns="40000" rIns="40000" tIns="0" bIns="0"/><a:lstStyle/><a:p><a:pPr algn="ctr"/><a:r><a:rPr lang="fr-FR" sz="1000"><a:solidFill><a:srgbClr val="333333"/></a:solidFill><a:latin typeface="Arial"/></a:rPr><a:t>Page PDF %d — reproduction visuelle, contenu non éditable</a:t></a:r></a:p></p:txBody></p:sp>`, avail, W, n)
		slide := `<?xml version="1.0" encoding="UTF-8"?><p:sld` + pNamespaces() + `><p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:effectLst/></p:bgPr></p:bg><p:spTree>` + pTree() + pic + footer + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`
		parts = append(parts, p("ppt/slides/slide"+k+".xml", slide), p("ppt/slides/_rels/slide"+k+".xml.rels", relStart()+rel("rId1", "slideLayout", "../slideLayouts/slideLayout1.xml")+rel("rId2", "image", "../media/page"+k+".png")+`</Relationships>`), Part{"ppt/media/page" + k + ".png", im.Data})
		ct += override("/ppt/slides/slide"+k+".xml", "application/vnd.openxmlformats-officedocument.presentationml.slide+xml")
		pres += fmt.Sprintf(`<p:sldId id="%d" r:id="rId%d"/>`, 256+i, n+1)
		rels += rel(fmt.Sprintf("rId%d", n+1), "slide", "slides/slide"+k+".xml")
	}
	pres += fmt.Sprintf(`</p:sldIdLst><p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`, W, H)
	parts = append(parts, p("[Content_Types].xml", ct+`</Types>`), p("ppt/presentation.xml", pres), p("ppt/_rels/presentation.xml.rels", rels+`</Relationships>`))
	return pack(parts)
}
func parseTables(b []byte, source string) (Tables, error) {
	var t Tables
	if e := json.Unmarshal(b, &t); e != nil {
		return t, e
	}
	if !equalHash(t.SourceSHA256, source) || t.Format != "tables_verified" || !t.Verified || strings.TrimSpace(t.Verification) == "" || !validXML(t.Verification) || len(t.Verification) > 4096 {
		return t, fail("tableaux non vérifiés ou empreinte source différente")
	}
	if t.PageCount < 1 || t.PageCount > maxPages || len(t.Tables) < 1 || len(t.Tables) > 50 {
		return t, fail("nombre de tables/pages hors limite")
	}
	total := 0
	for _, a := range t.Tables {
		if a.Page < 1 || a.Page > t.PageCount || len(a.Rows) == 0 || len(a.Rows) > maxCells {
			return t, fail("page ou lignes de tableau invalides")
		}
		width := len(a.Rows[0])
		if width < 1 || width > 250 {
			return t, fail("colonnes hors limite")
		}
		for _, row := range a.Rows {
			if len(row) != width {
				return t, fail("tableau non rectangulaire : aucun remplissage inventé")
			}
			for _, c := range row {
				total++
				if total > maxCells || len(c.Value) > 4096 || !validXML(c.Value) {
					return t, fail("cellule invalide ou quota dépassé")
				}
				switch c.Kind {
				case "text":
				case "number":
					digits := strings.ReplaceAll(strings.TrimPrefix(c.Value, "-"), ".", "")
					if !decimal.MatchString(c.Value) || len(digits) > 15 {
						return t, fail("nombre non canonique ou précision Excel excessive ; confirmer comme texte")
					}
				default:
					return t, fail("type de cellule non vérifié")
				}
			}
		}
	}
	return t, nil
}
func col(n int) string {
	var s string
	for n > 0 {
		n--
		s = string(rune('A'+n%26)) + s
		n /= 26
	}
	return s
}
func sheet(rows [][]Cell) string {
	var b strings.Builder
	widths := []int{}
	for _, row := range rows {
		for j, c := range row {
			if j >= len(widths) {
				widths = append(widths, 12)
			}
			for _, line := range strings.Split(c.Value, "\n") {
				n := utf8.RuneCountInString(line) + 3
				if n > 45 {
					n = 45
				}
				if n > widths[j] {
					widths[j] = n
				}
			}
		}
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><cols>`)
	for j, w := range widths {
		b.WriteString(fmt.Sprintf(`<col min="%d" max="%d" width="%d" customWidth="1"/>`, j+1, j+1, w))
	}
	b.WriteString(`</cols><sheetData>`)
	for i, row := range rows {
		h := 16
		for j, c := range row {
			lines := 0
			for _, line := range strings.Split(c.Value, "\n") {
				lines += 1 + utf8.RuneCountInString(line)/widths[j]
			}
			if lines*16 > h {
				h = lines * 16
			}
		}
		if h > 408 {
			h = 408
		}
		b.WriteString(fmt.Sprintf(`<row r="%d" ht="%d" customHeight="1">`, i+1, h))
		for j, c := range row {
			ref := col(j+1) + strconv.Itoa(i+1)
			if c.Kind == "number" {
				b.WriteString(`<c r="` + ref + `" t="n"><v>` + c.Value + `</v></c>`)
			} else {
				b.WriteString(`<c r="` + ref + `" s="1" t="inlineStr"><is><t xml:space="preserve">` + esc(c.Value) + `</t></is></c>`)
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}
func styles() string {
	return `<?xml version="1.0" encoding="UTF-8"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="1"><font><sz val="11"/><name val="Arial"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" applyAlignment="1"><alignment wrapText="1" vertical="top"/></xf></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`
}
func xlsx(t Tables) ([]byte, error) {
	ct := ctStart() + override("/xl/workbook.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml") + override("/xl/styles.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml")
	wb := `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="` + nsRel + `"><sheets>`
	rels := relStart()
	parts := []Part{rootRels("xl/workbook.xml"), p("xl/styles.xml", styles())}
	tables := append([]Table{{Rows: [][]Cell{{{"text", "Reconstruction de tableaux explicitement vérifiés, pas de formule ni présentation d’origine."}}, {{"text", "Ne pas considérer comme extraction automatique de tableau."}}, {{"text", "SHA-256 du PDF source"}, {"text", t.SourceSHA256}}, {{"text", "Vérification"}, {"text", t.Verification}}}}}, t.Tables...)
	for i, a := range tables {
		n := strconv.Itoa(i + 1)
		name := "Notice"
		if i > 0 {
			name = fmt.Sprintf("P%d Tableau %d", a.Page, i)
		}
		wb += `<sheet name="` + name + `" sheetId="` + n + `" r:id="rId` + n + `"/>`
		rels += rel("rId"+n, "worksheet", "worksheets/sheet"+n+".xml")
		ct += override("/xl/worksheets/sheet"+n+".xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml")
		parts = append(parts, p("xl/worksheets/sheet"+n+".xml", sheet(a.Rows)))
	}
	return pack(append(parts, p("[Content_Types].xml", ct+`</Types>`), p("xl/workbook.xml", wb+`</sheets></workbook>`), p("xl/_rels/workbook.xml.rels", rels+rel("rIdStyles", "styles", "styles.xml")+`</Relationships>`)))
}
func csvTable(a Table) ([]byte, error) {
	var b bytes.Buffer
	b.Write([]byte{0xef, 0xbb, 0xbf})
	w := csv.NewWriter(&b)
	w.UseCRLF = true
	for _, row := range a.Rows {
		out := make([]string, len(row))
		for i, c := range row {
			v := strings.TrimSpace(c.Value)
			if c.Kind == "text" && (strings.ContainsAny(c.Value, "\r\n\t\uFEFF\u200B\u200C\u200D\u202A\u202B\u202C\u202D\u202E\u2066\u2067\u2068\u2069") || v == "" && c.Value != "" || len(v) > 0 && strings.ContainsRune("=+-@＝＋－＠", []rune(v)[0])) {
				return nil, fail("CSV refusé : texte pouvant devenir une formule ou cellule ambiguë ; utiliser XLSX")
			}
			out[i] = c.Value
		}
		if e := w.Write(out); e != nil {
			return nil, e
		}
	}
	w.Flush()
	if e := w.Error(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

// Output must be a new sibling (not the input root or a descendant), in a private staging parent.
func outputSeparate(input, out string) error {
	inAbs, e := filepath.Abs(input)
	if e != nil {
		return e
	}
	outAbs, e := filepath.Abs(out)
	if e != nil {
		return e
	}
	inReal, ie := filepath.EvalSymlinks(inAbs)
	parent, pe := filepath.EvalSymlinks(filepath.Dir(outAbs))
	if ie == nil && pe == nil {
		resolved := filepath.Join(parent, filepath.Base(outAbs))
		rel, e := filepath.Rel(inReal, resolved)
		if e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fail("sortie non distincte du dossier des entrées")
		}
		return nil
	}
	// Windows can expose the whole Documents directory through a redirected mount point.
	// If canonical resolution fails, accept only an ordinary input directory and a new
	// sibling: both parent handles must identify the same existing directory. Otherwise
	// fail closed; the caller can use a separate staging job with a canonical path.
	info, e := os.Lstat(inAbs)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fail("chemin d’entrée non canonique : dossier ordinaire exigé")
	}
	ip, ie := os.Stat(filepath.Dir(inAbs))
	op, pe := os.Stat(filepath.Dir(outAbs))
	if ie != nil || pe != nil || !ip.IsDir() || !op.IsDir() || !os.SameFile(ip, op) || strings.EqualFold(filepath.Base(inAbs), filepath.Base(outAbs)) {
		return fail("chemin de sortie non canonique : dossier frère neuf dans le staging exigé")
	}
	return nil
}

// Run converts a previously normalized PDF in a caller-controlled private staging directory.
// A successful call creates manifest-sortie.json last. Errors leave the source intact;
// the caller may quarantine an incomplete output and must never publish it.
func Run(input, sourceName, manifestName, mode, out string) error {
	if input == "" || out == "" || sourceName == "" || manifestName == "" {
		return fail("dossiers entrée/sortie, PDF source et manifest requis")
	}
	if e := outputSeparate(input, out); e != nil {
		return e
	}
	in, e := os.OpenRoot(input)
	if e != nil {
		return e
	}
	defer in.Close()
	pdf, e := readBounded(in, sourceName, maxInput)
	if e != nil {
		return e
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return fail("source non PDF")
	}
	source := digest(pdf)
	pdf = nil
	var parts []Part
	raw, e := readBounded(in, manifestName, maxManifest)
	if e != nil {
		return e
	}
	report := Report{Engine: "alchidocs-office-reconstruction-v0.3.0", InputManifestSHA256: digest(raw), SourceSHA256: source, Mode: mode}
	switch mode {
	case "docx":
		m, e := parseManifest(raw, source)
		if e != nil {
			return e
		}
		b, e := docx(in, m)
		if e != nil {
			return e
		}
		parts = append(parts, Part{"reconstruction-texte.docx", b})
		report.Warnings = []string{"Texte extrait/OCR éditable, ordre de lecture et mise en page non garantis, relecture nécessaire."}
	case "pptx":
		m, e := parseManifest(raw, source)
		if e != nil {
			return e
		}
		imgs, e := images(in, m)
		if e != nil {
			return e
		}
		b, e := pptx(imgs)
		if e != nil {
			return e
		}
		parts = append(parts, Part{"reconstruction-visuelle.pptx", b})
		report.Warnings = []string{"Une image par page, proportions préservées, contenu non éditable. Pas de texte, objets ou animations reconstitués."}
	case "xlsx", "csv":
		t, e := parseTables(raw, source)
		if e != nil {
			return e
		}
		if mode == "xlsx" {
			b, e := xlsx(t)
			if e != nil {
				return e
			}
			parts = append(parts, Part{"tableaux-verifies.xlsx", b})
		} else {
			for i, a := range t.Tables {
				b, e := csvTable(a)
				if e != nil {
					return e
				}
				parts = append(parts, Part{fmt.Sprintf("page-%03d-table-%03d.csv", a.Page, i+1), b})
			}
		}
		report.Warnings = []string{"Tableaux fournis et explicitement vérifiés ; aucune détection/inférence de colonnes, aucune formule inventée. L'attestation du vérificateur doit être garantie hors de ce module."}
	default:
		return fail("format non supporté")
	}
	for _, a := range parts {
		report.Outputs = append(report.Outputs, Output{a.Name, digest(a.Data), len(a.Data), strings.Join(report.Warnings, " ")})
	}
	j, e := json.MarshalIndent(report, "", "  ")
	if e != nil {
		return e
	}
	parts = append(parts, Part{"manifest-sortie.json", j})
	// La sortie doit être nouvelle : rien n'est écrasé ni supprimé. Les entrées ont déjà été validées.
	if e = os.Mkdir(out, 0700); e != nil {
		return fmt.Errorf("sortie non créée : %w", e)
	}
	dest, e := os.OpenRoot(out)
	if e != nil {
		return e
	}
	defer dest.Close()
	for _, a := range parts {
		f, e := dest.OpenFile(a.Name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, we := f.Write(a.Data)
		ce := f.Close()
		if we != nil {
			return we
		}
		if ce != nil {
			return ce
		}
	}
	return nil
}
