package pdfout

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"alchidocs/internal/imgload"
)

// stream rend un objet fait d'un flux ; dict donne les entrées de son dictionnaire.
func stream(dict, data string) string {
	return fmt.Sprintf("<<%s/Length %d>>\nstream\n%s\nendstream", dict, len(data), data)
}

// greyJPEG rend un JPEG de 8 × 8 pixels, tout de ce gris.
func greyJPEG(t testing.TB, grey uint8) string {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		img.Pix[i] = grey
	}
	var b strings.Builder
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

const drawImage = "q 595 0 0 842 0 0 cm /Im0 Do Q"

// scanBodies rend les objets d'un PDF de numérisation de deux pages : 3 et 6 sont les
// pages, 4 et 7 leur contenu, 5 et 8 leur image.
func scanBodies(t testing.TB) []string {
	t.Helper()
	image := "/Type/XObject/Subtype/Image/Width 8/Height 8/ColorSpace/DeviceGray/BitsPerComponent 8/Filter/DCTDecode"
	return []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[3 0 R 6 0 R]/Count 2>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</XObject<</Im0 5 0 R>>>>/Contents 4 0 R>>",
		stream("", drawImage),
		stream(image, greyJPEG(t, 50)),
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</XObject<</Im0 8 0 R>>>>/Contents 7 0 R>>",
		stream("", drawImage),
		stream(image, greyJPEG(t, 100)),
	}
}

// Réuni à d'autres pages, un PDF que pdfcpu n'a pas su lire en entier donnerait une page
// vide, sans un mot : il est refusé. Seul, il est recopié tel quel. Un PDF sain, même
// tordu, passe.
func TestBuildPDFAbime(t *testing.T) {
	const page, text = "<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]", "BT /F1 12 Tf 50 700 Td (N/A Do (copie)) Tj ET"
	photo := source(t, "petit.jpg")
	for name, c := range map[string]struct {
		object      int    // l'objet remplacé, à partir de 1 ; 9 : un de plus
		old, new    string // old vide : tout l'objet
		ok          bool
		extraObject string
	}{
		"intact": {2, "Count 2", "Count 2", true, ""},

		"page illisible (texte non fermé)": {6, "/Contents", "(((/Contents", false, ""},
		"page nulle":                       {2, "6 0 R", "null", false, ""},
		"page sans objet":                  {2, "6 0 R", "99 0 R", false, ""},
		"page sans ressources":             {6, "/Resources<</XObject<</Im0 8 0 R>>>>", "", false, ""},
		"contenu illisible":                {7, "", "<</Length 30(((>>\nstream\n" + drawImage + "\nendstream", false, ""},
		"contenu sans objet":               {6, "7 0 R", "99 0 R", false, ""},
		"contenu nommé de travers":         {6, "/Contents", "/Contexts", false, ""},
		"contenu perdu à la lecture":       {6, "/Resources", "!Resources", false, ""},
		"image illisible":                  {8, "/Width 8", "/Width ((((", false, ""},
		"image sans objet":                 {6, "8 0 R", "99 0 R", false, ""},
		"image nommée de travers":          {6, "/Im0", "/Im1", false, ""},
		"image coupée (longueur fausse)":   {8, fmt.Sprintf("/Length %d", len(greyJPEG(t, 100))), "/Length 20", false, ""},
		"contenu coupé (longueur fausse)":  {7, "/Length 30", "/Length 3", false, ""},
		"police sans objet":                {6, "", page + "/Resources<</Font<</F1 99 0 R>>>>/Contents 9 0 R>>", false, stream("", text)},
		"objet inutile illisible":          {9, "", "", false, "<</Title (((>>"},
		"masque sans objet":                {8, "/Width 8", "/SMask 99 0 R/Width 8", false, ""},

		"page blanche sans contenu":  {6, "", page + "/Resources<</ProcSet[/PDF]>>>>", true, ""},
		"page blanche, le minimum":   {6, "", page + ">>", true, ""},
		"objet nul":                  {9, "", "", true, "null"},
		"ressources héritées":        {6, "", page + "/Contents 7 0 R>>", true, ""},
		"texte qui dit « Do »":       {6, "", page + "/Resources<</Font<</F1<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>/Contents 9 0 R>>", true, stream("", text)},
		"marque collée au nom":       {7, "", stream("", "q 595 0 0 842 0 0 cm/Figure<<>>BDC/Im0 Do EMC Q"), true, ""},
		"marque collée, autre nom":   {7, "", stream("", "q 595 0 0 842 0 0 cm/Figure<<>>BDC/Im1 Do EMC Q"), false, ""},
		"marque collée à la police":  {6, "", page + "/Resources<</Font<</F1<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>/Contents 9 0 R>>", true, stream("", "/P<<>>BDC/F1 12 Tf EMC")},
		"traits, sans ressources":    {6, "", page + "/Contents 9 0 R>>", true, stream("", "1 0 0 rg 0 0 m 5 5 l S")},
		"illisible, sans ressources": {6, "", page + "/Contents 9 0 R>>", false, stream("/Filter/FlateDecode", "0 0 m 5 5 l S")},
		"longueur un peu courte":     {8, "\nendstream", "\r\n\nendstream", true, ""},
		"blancs avant la fin":        {8, "\nendstream", "    \nendstream", true, ""},
		"zéros avant la fin":         {8, "\nendstream", strings.Repeat("\x00", 8) + "\nendstream", true, ""},
		"contenu en deux flux":       {6, "7 0 R", "[7 0 R 9 0 R]", true, stream("", " ")},
		"contenu vide":               {6, "7 0 R", "[]", true, ""},
		"longueur trop grande":       {8, fmt.Sprintf("/Length %d", len(greyJPEG(t, 100))), fmt.Sprintf("/Length %d", len(greyJPEG(t, 100))+30), true, ""},
	} {
		bodies := scanBodies(t)
		if name == "ressources héritées" {
			bodies[1] = strings.Replace(bodies[1], "/Count", "/Resources<</XObject<</Im0 8 0 R>>>>/Count", 1)
		}
		if c.extraObject != "" {
			bodies = append(bodies, c.extraObject)
		}
		if c.object < 9 {
			old := bodies[c.object-1]
			if bodies[c.object-1] = c.new; c.old != "" {
				if bodies[c.object-1] = strings.Replace(old, c.old, c.new, 1); !strings.Contains(old, c.old) {
					t.Fatalf("%s : %q introuvable", name, c.old)
				}
			}
		}
		pdf := pdfOf(bodies...)
		for order, sources := range map[string][]Source{"d'abord": {{PDF: pdf}, photo}, "ensuite": {photo, {PDF: pdf}}} {
			n, err := Build(context.Background(), sources, io.Discard)
			if c.ok && (err != nil || n != 3) || !c.ok && !errors.Is(err, ErrDamaged) {
				t.Errorf("%s, %s : %d pages, %v", name, order, n, err)
			}
		}
		var alone bytes.Buffer
		if _, err := Build(context.Background(), []Source{{PDF: pdf}}, &alone); err != nil || !bytes.Equal(alone.Bytes(), pdf) {
			t.Errorf("%s, seul : %v, recopié %v", name, err, bytes.Equal(alone.Bytes(), pdf))
		}
	}
}

// La page peut dessiner un formulaire (un dessin rangé dans un objet à part), et c'est lui
// qui montre l'image : il ne doit rien perdre non plus.
func TestBuildPDFFormulaireAbime(t *testing.T) {
	const image = "/Type/XObject/Subtype/Image/Width 8/Height 8/ColorSpace/DeviceGray/BitsPerComponent 8/Filter/DCTDecode"
	const formHead, inner = "/Type/XObject/Subtype/Form/BBox[0 0 595 842]", "/Resources<</XObject<</Im0 6 0 R>>>>"
	const text, font = "BT /F1 12 Tf 50 700 Td (NOTE) Tj ET", "/Font<</F1<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>"
	photo := source(t, "petit.jpg")
	pdf := func(resources, form string, more ...string) []byte {
		return pdfOf(append([]string{
			"<</Type/Catalog/Pages 2 0 R>>",
			"<</Type/Pages/Kids[3 0 R]/Count 1>>",
			"<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<<" + resources + ">>/Contents 4 0 R>>",
			stream("", "q /Fm0 Do Q"), form, stream(image, greyJPEG(t, 50)),
		}, more...)...)
	}
	const uses = "/XObject<</Fm0 5 0 R>>"
	lines := strings.Repeat("0 0 m 5 5 l S\n", 90_000) // 1,2 Mo de traits
	packed := func(content string) string {
		return stream(formHead+"/Filter/FlateDecode", string(deflate([]byte(content))))
	}
	var names strings.Builder
	var many []string
	for i := range 20 { // plus que le contrôle n'en regarde en tout
		fmt.Fprintf(&names, "/T%d %d 0 R", i, 7+i)
		many = append(many, packed(lines))
	}
	for name, c := range map[string]struct {
		pdf []byte
		ok  bool
	}{
		"intact":                          {pdf(uses, stream(formHead+inner, drawImage)), true},
		"ressources à part":               {pdf(uses, stream(formHead+"/Resources 7 0 R", drawImage), "<</XObject<</Im0 6 0 R>>>>"), true},
		"un formulaire dans l'autre":      {pdf(uses, stream(formHead+"/Resources<</XObject<</Fm1 7 0 R>>>>", "/Fm1 Do"), stream(formHead+inner, drawImage)), true},
		"traits seuls, sans ressources":   {pdf(uses, stream(formHead, "0 0 50 50 re f")), true},
		"ressources de la page":           {pdf("/XObject<</Fm0 5 0 R/Im0 6 0 R>>", stream(formHead, drawImage)), true},
		"police de la page":               {pdf(uses+font, stream(formHead, text)), true},
		"police après une marque collée":  {pdf(uses+font, stream(formHead, "/P<<>>BDC/F1 12 Tf EMC")), true},
		"trop gros, sans ressources":      {pdf(uses, stream(formHead, lines)), true},
		"trop gros et compressé":          {pdf(uses, packed(lines)), true},
		"beaucoup de trop gros":           {pdf("/XObject<</Fm0 5 0 R"+names.String()+">>", packed("0 0 m 5 5 l S"), many...), true},
		"trop gros, ressources perdues":   {pdf(uses, stream(formHead+"/!esources<</XObject<</Im0 6 0 R>>>>", drawImage+"\n"+lines)), false},
		"trop gros et illisible":          {pdf(uses, stream(formHead+"/Filter/FlateDecode", string(deflate([]byte(lines)))[:20]+strings.Repeat("x", 2000))), false},
		"ressources perdues":              {pdf(uses, stream(formHead+"/!esources<</XObject<</Im0 6 0 R>>>>", drawImage)), false},
		"police perdue":                   {pdf(uses, stream(formHead+"/!esources<<"+font+">>", text)), false},
		"image sans objet":                {pdf(uses, stream(formHead+"/Resources<</XObject<</Im0 96 0 R>>>>", drawImage)), false},
		"image nommée de travers":         {pdf(uses, stream(formHead+"/Resources<</XObject<</Im1 6 0 R>>>>", drawImage)), false},
		"formulaire sans son type":        {pdf(uses, stream("/Type/XObject/!ubtype/Form/BBox[0 0 595 842]"+inner, drawImage)), false},
		"perdu dans le second formulaire": {pdf(uses, stream(formHead+"/Resources<</XObject<</Fm1 7 0 R>>>>", "/Fm1 Do"), stream(formHead+"/!esources<<>>", drawImage)), false},
	} {
		n, err := Build(context.Background(), []Source{{PDF: c.pdf}, photo}, io.Discard)
		if c.ok && (err != nil || n != 2) || !c.ok && !errors.Is(err, ErrDamaged) {
			t.Errorf("%s : %d pages, %v", name, n, err)
		}
	}
	// Des formulaires qui se dessinent l'un l'autre : le contrôle s'arrête.
	loop := pdf(uses, stream(formHead+"/Resources<</XObject<</Fm1 7 0 R>>>>", "/Fm1 Do"), stream(formHead+"/Resources<</XObject<</Fm0 5 0 R>>>>", "/Fm0 Do"))
	Damaged(context.Background(), loop)
}

// packedPDF rend un PDF 1.5 dont l'annotation, rangée dans un flux d'objets compressé, cite
// l'objet ref. Le dernier objet est le 7.
func packedPDF(ref int) []byte {
	var b, table bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	row := func(kind byte, at int) {
		table.WriteByte(kind)
		table.Write(binary.BigEndian.AppendUint32(nil, uint32(at)))
		table.WriteByte(0)
	}
	row(0, 0)
	annotation := fmt.Sprintf("5 0 <</Type/Annot/Subtype/Stamp/Rect[0 0 100 100]/AP<</N %d 0 R>>>>", ref)
	for i, body := range []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<<>>/Contents 4 0 R/Annots[5 0 R]>>",
		stream("", "0 0 m 5 5 l S"),
		"", // l'annotation : le premier objet du flux 6
		stream("/Type/ObjStm/N 1/First 4/Filter/FlateDecode", string(deflate([]byte(annotation)))),
	} {
		if body == "" {
			row(2, 6)
			continue
		}
		row(1, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	start := b.Len()
	row(1, start)
	fmt.Fprintf(&b, "7 0 obj\n%s\nendobj\nstartxref\n%d\n%%%%EOF\n", stream("/Type/XRef/Size 8/W[1 4 1]/Root 1 0 R", table.String()), start)
	return b.Bytes()
}

// Une référence sans objet est vue aussi dans un flux d'objets compressé : réunie, elle
// désignerait l'objet d'un autre PDF.
func TestBuildPDFReferenceCompressee(t *testing.T) {
	photo := source(t, "petit.jpg")
	for ref, ok := range map[int]bool{4: true, 8: false, 9: false, 12: false, 99: false} {
		n, err := Build(context.Background(), []Source{{PDF: packedPDF(ref)}, photo}, io.Discard)
		if ok && (err != nil || n != 2) || !ok && !errors.Is(err, ErrDamaged) {
			t.Errorf("objet %d : %d pages, %v", ref, n, err)
		}
	}
}

// Deux PDF que la liste des objets ne suffit pas à décrire : des octets de trop avant le
// début, qui décalent toutes les adresses ; et une génération que pdfcpu n'écrirait pas en
// entier, ce qui rendrait illisible tout le PDF réuni.
func TestBuildPDFAdressesTordues(t *testing.T) {
	pdf, photo := pdfOf(append(scanBodies(t), "null")...), source(t, "petit.jpg")
	shifted := append([]byte("Content-Type: application/pdf\r\n\r\n"), pdf...)
	if n, err := Build(context.Background(), []Source{{PDF: shifted}, photo}, io.Discard); err != nil || n != 3 {
		t.Errorf("précédé d'octets : %d pages, %v", n, err)
	}
	for generation, ok := range map[string]bool{" 65535 n": true, " 65536 n": false} {
		var merged bytes.Buffer
		n, err := Build(context.Background(), []Source{{PDF: bytes.Replace(pdf, []byte(" 00000 n"), []byte(generation), 1)}, photo}, &merged)
		if ok && (err != nil || n != 3 || len(emptied(t, merged.Bytes())) != 0) || !ok && !errors.Is(err, ErrDamaged) {
			t.Errorf("génération%s : %d pages, %v", generation, n, err)
		}
	}
}

// Un PDF protégé qui s'ouvre sans mot de passe n'est jamais réuni. pdfcpu ne voit la
// protection que derrière une référence : décrite dans la fin du fichier même, il en
// recopierait les pages encore chiffrées, donc illisibles, sans rien dire.
func TestBuildPDFProtege(t *testing.T) {
	conf := model.NewAESConfiguration("", "secret", 128)
	conf.WriteObjectStream, conf.WriteXRefStream = false, false
	var b bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(pdfOf(scanBodies(t)...)), &b, conf); err != nil {
		t.Fatal(err)
	}
	reference := regexp.MustCompile(`/Encrypt (\d+) 0 R`).FindSubmatch(b.Bytes())
	if reference == nil {
		t.Fatal("pas de référence /Encrypt")
	}
	dict := regexp.MustCompile(`(?s)\n` + string(reference[1]) + ` 0 obj\s*(<<.*?>>)\s*endobj`).FindSubmatch(b.Bytes())
	if dict == nil {
		t.Fatal("pas de dictionnaire")
	}
	inline := bytes.Replace(b.Bytes(), reference[0], slices.Concat([]byte("/Encrypt"), dict[1]), 1)
	for name, pdf := range map[string][]byte{"par une référence": b.Bytes(), "dans la fin du fichier": inline} {
		if n, err := Build(context.Background(), []Source{{PDF: pdf}}, io.Discard); err != nil || n != 2 {
			t.Errorf("%s, seul : %d pages, %v", name, n, err)
		}
		if n, err := Build(context.Background(), []Source{{PDF: pdf}, source(t, "petit.jpg")}, io.Discard); err == nil || errors.Is(err, ErrDamaged) {
			t.Errorf("%s, réuni : %d pages, %v", name, n, err)
		}
		if Damaged(context.Background(), pdf) {
			t.Errorf("%s : dit abîmé", name)
		}
	}
}

// emptied dit quelles pages d'un PDF ne montrent plus rien : ni contenu, ni image.
func emptied(t *testing.T, pdf []byte) (pages []int) {
	t.Helper()
	doc, err := api.ReadAndValidate(context.Background(), bytes.NewReader(pdf), configuration())
	if err != nil {
		t.Fatal(err)
	}
	for i := range doc.PageCount {
		page, _, attrs, err := doc.PageDict(context.Background(), i+1, false)
		if err != nil {
			t.Fatal(err)
		}
		content, _ := doc.PageContent(page, i+1)
		images := 0
		if attrs.Resources != nil {
			named, _ := doc.DereferenceDict(attrs.Resources["XObject"])
			for image := range maps.Values(named) {
				if sd, _, _ := doc.DereferenceStreamDict(image); sd != nil {
					images++
				}
			}
		}
		if images == 0 || len(bytes.TrimSpace(content)) == 0 {
			pages = append(pages, i+1)
		}
	}
	return pages
}

// Des octets abîmés au hasard, partout sauf dans les images : aucun PDF réuni ne perd une
// page, ni ce qu'elle montre.
func TestBuildPDFAbimeAuHasard(t *testing.T) {
	bodies := scanBodies(t)
	pdf := pdfOf(bodies...)
	photo := Source{Pages: []imgload.Page{{Data: []byte(greyJPEG(t, 200)), Format: "jpeg", Width: 8, Height: 8}}}
	var places []int
	for i := range pdf {
		places = append(places, i)
	}
	for _, grey := range []uint8{50, 100} {
		at := bytes.Index(pdf, []byte(greyJPEG(t, grey)))
		places = slices.DeleteFunc(places, func(i int) bool { return i >= at && i < at+len(greyJPEG(t, grey)) })
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	refused := 0
	for range 300 {
		damaged := bytes.Clone(pdf)
		var where []string
		for range 1 + rnd.IntN(3) {
			i := places[rnd.IntN(len(places))]
			damaged[i] = byte(rnd.IntN(256))
			where = append(where, fmt.Sprintf("%q", damaged[max(0, i-10):min(len(damaged), i+10)]))
		}
		var merged bytes.Buffer
		n, err := Build(context.Background(), []Source{{PDF: damaged}, photo}, &merged)
		if err != nil {
			refused++
			continue
		}
		if empty := emptied(t, merged.Bytes()); n != 3 || len(empty) != 0 {
			t.Errorf("%d pages, vides : %v ; abîmé en %s", n, empty, strings.Join(where, ", "))
		}
	}
	if t.Logf("%d refusés sur 300", refused); refused < 100 || refused > 250 {
		t.Error("l'essai ne dit plus rien : trop ou trop peu de refus")
	}
}

// En validant un PDF avant de le réunir, pdfcpu met à « null », ou remplace par une autre
// du même nom, une police dont un détail lui déplaît : le texte devient illisible. De même,
// il retire l'apparence d'un tampon ou d'une signature. Les lecteurs, eux, montrent tout.
func TestBuildPDFChangeParLaValidation(t *testing.T) {
	photo := source(t, "petit.jpg")
	pdf := func(resources, width, annots string, more ...string) []byte {
		return pdfOf(append([]string{
			"<</Type/Catalog/Pages 2 0 R>>",
			"<</Type/Pages/Kids[3 0 R]/Count 1>>",
			"<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources " + resources + "/Contents 4 0 R" + annots + ">>",
			stream("", "BT /F1 12 Tf 50 700 Td <0041> Tj ET"),
			"<</Type/Font/Subtype/Type0/BaseFont/ABC/Encoding/Identity-H/DescendantFonts[6 0 R]>>",
			"<</Type/Font/Subtype/CIDFontType2/BaseFont/ABC/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/DW " + width + "/FontDescriptor 7 0 R>>",
			"<</Type/FontDescriptor/FontName/ABC/Flags 4/FontBBox[0 0 9 9]/ItalicAngle 0/Ascent 9/Descent 0/CapHeight 9/StemV 1>>",
			"<</Type/Font/Subtype/Type1/BaseFont/ABC/FirstChar 65/LastChar 65/Widths[9]/FontDescriptor 7 0 R>>",
		}, more...)...)
	}
	const font, both, text = "<</Font<</F1 5 0 R>>>>", "<</Font<</F1 5 0 R/F2 8 0 R>>>>", "BT /F1 12 Tf 5 7 Td <0041> Tj ET"
	const stamp = "<</Type/Annot/Subtype/Stamp/Rect[0 0 100 100]/AP<</N 9 0 R>>>>"
	form := func(more string) string {
		return stream("/Type/XObject/Subtype/Form/BBox[0 0 9 9]"+more, "0 0 5 5 re f")
	}
	for name, c := range map[string]struct {
		pdf []byte
		ok  bool
	}{
		"police intacte":               {pdf(font, "1000", ""), true},
		"police annulée":               {pdf(font, "1000.0", ""), false},
		"police écrite sur place":      {pdf("<</Font<</F1<</Type/Font/Subtype/Type0/BaseFont/ABC/Encoding/Identity-H/DescendantFonts[6 0 R]>>>>>>", "1000.0", ""), false},
		"police remplacée":             {pdf(both, "1000.0", ""), false},
		"deux polices intactes":        {pdf(both, "1000", ""), true},
		"police d'un formulaire":       {pdf("<</XObject<</Fm0 9 0 R>>/Font<</F1 8 0 R>>>>", "1000.0", "", stream("/Type/XObject/Subtype/Form/BBox[0 0 9 9]/Resources"+font, text)), false},
		"codage rangé avec les fontes": {pdf("<</Font<</F1 5 0 R/Encoding<</E1<</Type/Encoding>>>>>>>>", "1000", ""), true},
		"tampon intact":                {pdf(font, "1000", "/Annots["+stamp+"]", form("")), true},
		"tampon retiré":                {pdf(font, "1000", "/Annots["+stamp+"]", form("/Group<</CS/DeviceRGB>>")), false},
	} {
		for order, sources := range map[string][]Source{"d'abord": {{PDF: c.pdf}, photo}, "ensuite": {photo, {PDF: c.pdf}}} {
			n, err := Build(context.Background(), sources, io.Discard)
			if c.ok && (err != nil || n != 2) || !c.ok && !errors.Is(err, ErrDamaged) {
				t.Errorf("%s, %s : %d pages, %v", name, order, n, err)
			}
		}
		if _, err := Build(context.Background(), []Source{{PDF: c.pdf}}, io.Discard); err != nil {
			t.Errorf("%s, seul : %v", name, err)
		}
	}
}

// Seuls les réglages de calques du premier document sont gardés : ailleurs, un calque
// masqué deviendrait visible, par-dessus le texte peut-être. Un calque qu'aucune page
// n'emploie ne compte pas.
func TestBuildPDFCalqueMasque(t *testing.T) {
	photo := source(t, "petit.jpg")
	for name, c := range map[string]struct {
		layers string // l'entrée /D, et la suite de /OCProperties
		usage  string
		ok     bool
	}{
		"visible":                         {"/D<</Order[9 0 R]/ON[9 0 R]/OFF[]>>", "", true},
		"masqué":                          {"/D<</OFF[9 0 R]>>", "", false},
		"masqués d'office":                {"/D<</BaseState/OFF>>", "", false},
		"masqués d'office, tous rétablis": {"/D<</BaseState/OFF/ON[9 0 R 10 0 R]>>", "", true},
		"masqué à l'écran":                {"/D<</AS[<</Event/View/Category[/View]/OCGs[9 0 R]>>]>>", "/Usage<</View<</ViewState/OFF>>>>", false},
		"montré à l'écran":                {"/D<</AS[<</Event/View/Category[/View]/OCGs[9 0 R]>>]>>", "/Usage<</View<</ViewState/ON>>>>", true},
		"masqué, sans emploi":             {"/D<</OFF[10 0 R]>>", "", true},
	} {
		bodies := append(scanBodies(t), "<</Type/OCG/Name(Fond)"+c.usage+">>", "<</Type/OCG/Name(Autre)>>")
		bodies[5] = strings.Replace(bodies[5], "/XObject", "/Properties<</C1 9 0 R>>/XObject", 1)
		bodies[6] = stream("", "/OC/C1 BDC "+drawImage+" EMC")
		bodies[0] = "<</Type/Catalog/Pages 2 0 R/OCProperties<</OCGs[9 0 R 10 0 R]" + c.layers + ">>>>"
		pdf := Source{PDF: pdfOf(bodies...)}
		if n, err := Build(context.Background(), []Source{pdf, photo}, io.Discard); err != nil || n != 3 {
			t.Errorf("%s, d'abord : %d pages, %v", name, n, err)
		}
		if n, err := Build(context.Background(), []Source{photo, pdf}, io.Discard); c.ok && (err != nil || n != 3) || !c.ok && !errors.Is(err, ErrDamaged) {
			t.Errorf("%s, ensuite : %d pages, %v", name, n, err)
		}
	}
}
