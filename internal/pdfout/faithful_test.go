package pdfout

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// joined réunit des PDF et des images sans aucun des contrôles d'avant, et rend ce que
// faithful compare. err : pdfcpu refuse de les réunir.
func joined(t testing.TB, sources ...Source) (parts []part, merged []byte, pages int, err error) {
	t.Helper()
	ctx := context.Background()
	var readers []io.ReadSeeker
	add := func(pdf []byte, source int) {
		parts = append(parts, part{pdf, source})
		readers = append(readers, newReader(ctx, pdf))
		doc, err := readDrawing(ctx, pdf, 1)
		if err != nil {
			t.Fatal(err)
		}
		for doc.next() != nil {
			pages++
		}
	}
	for i, s := range sources {
		if s.PDF != nil {
			add(s.PDF, i)
		}
		for _, p := range s.Pages {
			pdf, err := imagePDF(ctx, p, configuration())
			if err != nil {
				t.Fatal(err)
			}
			add(pdf, i)
		}
	}
	var b bytes.Buffer
	err = merge(ctx, readers, &b, false, configuration())
	return parts, b.Bytes(), pages, err
}

// onePage rend un PDF d'une page : les entrées de plus du catalogue et de la page, son
// contenu (l'objet 4), puis d'autres objets, à partir de 5. Il en a assez pour qu'un numéro
// changé deux fois en désigne un autre.
func onePage(catalog, page, content string, more ...string) []byte {
	bodies := append([]string{
		"<</Type/Catalog/Pages 2 0 R" + catalog + ">>",
		"<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 300]/Contents 4 0 R" + page + ">>",
		stream("", content),
	}, more...)
	for i := range 60 {
		bodies = append(bodies, fmt.Sprintf("<</Zz %d>>", i))
	}
	return pdfOf(bodies...)
}

const (
	helvetica = "<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding>>"
	letters   = "BT /F1 20 Tf 20 250 Td (Bonjour) Tj ET"
	withFont  = "/Resources<</Font<</F1" + helvetica + ">>>>"
	square    = "1 0 0 rg 0 0 100 100 re f"
)

// drawing rend un formulaire, au sens de PDF : un dessin que d'autres reprennent.
func formOf(dict, content string) string {
	return stream("/Type/XObject/Subtype/Form/BBox[0 0 100 100]"+dict, content)
}

// stampsKept dit si les deux tampons de la dernière page ont encore leur dessin.
func stampsKept(t *testing.T, merged []byte) bool {
	t.Helper()
	d, err := readDrawing(context.Background(), merged, 1)
	if err != nil {
		t.Fatal(err)
	}
	var last *branch
	for page := d.next(); page != nil; page = d.next() {
		last = page
	}
	if last == nil {
		return false
	}
	want := []string{square, "0 0 1 rg 0 0 100 100 re f"}
	list := d.annotations(last.dict)
	for i, a := range list {
		form, ok := d.get(d.dict(a["AP"])["N"]).(types.StreamDict)
		if !ok || form.Decode() != nil || i >= len(want) || string(form.Content) != want[i] {
			return false
		}
	}
	return len(list) == len(want)
}

// Chaque perte connue de pdfcpu est vue par le contrôle de fidélité seul, sans les
// contrôles d'avant la réunion.
func TestFideliteSeule(t *testing.T) {
	const cid = "<</Type/Font/Subtype/CIDFontType2/BaseFont/ABC/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/DW 1000.0/FontDescriptor %d 0 R>>"
	const descriptor = "<</Type/FontDescriptor/FontName/ABC/Flags 4/FontBBox[0 0 9 9]/ItalicAngle 0/Ascent 9/Descent 0/CapHeight 9/StemV 1>>"
	const type0 = "<</Type/Font/Subtype/Type0/BaseFont/ABC/Encoding/Identity-H/DescendantFonts[%d 0 R]>>"
	const code = "BT /F1 12 Tf 50 100 Td <0041> Tj ET"
	stamp := func(n int) string {
		return fmt.Sprintf("<</Type/Annot/Subtype/Stamp/F 4/Rect[50 50 150 150]/AP<</N %d 0 R>>>>", n)
	}
	const field = "<</Type/Annot/Subtype/Widget/FT/Tx/T(n)/V(Dupont)/F 4/Rect[50 50 250 80]%s>>"
	const settings = "/AcroForm<</NeedAppearances true/DA(/Helv 12 Tf 0 g)/DR<</Font<</Helv 6 0 R>>>>/Fields[%s]>>"
	layer := func(state string) []byte {
		return onePage("/OCProperties<</OCGs[5 0 R]/D<<"+state+">>>>", "/Resources<</Properties<</C1 5 0 R>>>>", "/OC/C1 BDC "+square+" EMC", "<</Type/OCG/Name(Calque)>>")
	}
	image := stream("/Type/XObject/Subtype/Image/Width 8/Height 8/ColorSpace/DeviceGray/BitsPerComponent 8/Filter/DCTDecode", greyJPEG(t, 50))
	photo := source(t, "petit.jpg")
	const always, first, second, never = 3, 1, 2, 0 // où la perte se produit
	for name, c := range map[string]struct {
		pdf  []byte
		lost int
	}{
		"texte": {onePage("", withFont, letters), never},
		"police annulée": {onePage("", "/Resources<</Font<</F1 5 0 R>>>>", code,
			fmt.Sprintf(type0, 6), fmt.Sprintf(cid, 7), descriptor), always},
		"police d'un formulaire annulée": {onePage("", "/Resources<</XObject<</X 5 0 R>>>>", "/X Do",
			formOf("/Resources<</Font<</F1 6 0 R>>>>", code), fmt.Sprintf(type0, 7), fmt.Sprintf(cid, 8), descriptor), always},
		"tampon":        {onePage("", withFont+"/Annots["+stamp(5)+"]", letters, formOf("", square)), never},
		"tampon retiré": {onePage("", withFont+"/Annots["+stamp(5)+"]", letters, formOf("/Group<</CS/DeviceRGB>>", square)), always},
		"tampons dans une liste à part": {onePage("", withFont+"/Annots 5 0 R", letters,
			"["+stamp(6)+stamp(7)+"]", formOf("", square), formOf("", "0 0 1 rg 0 0 100 100 re f")), second},
		"champ":                          {onePage(fmt.Sprintf(settings, "5 0 R"), withFont+"/Annots[5 0 R]", letters, fmt.Sprintf(field, ""), helvetica), never},
		"champ sans formulaire":          {onePage(fmt.Sprintf(settings, ""), withFont+"/Annots[5 0 R]", letters, fmt.Sprintf(field, ""), helvetica), always},
		"champ dessiné, sans formulaire": {onePage("/AcroForm<</Fields[]>>", withFont+"/Annots[5 0 R]", letters, fmt.Sprintf(field, "/AP<</N 6 0 R>>"), formOf("", square)), always},
		"calque":                         {layer(""), never},
		"calque masqué":                  {layer("/OFF[5 0 R]"), second},
		"calque masqué d'office":         {layer("/BaseState/OFF"), second},
		"calque masqué, sans son type":   {bytes.Replace(layer("/OFF[5 0 R]"), []byte("/Type/OCG"), []byte("/Zype/OCG"), 1), second},
		"image d'un formulaire": {onePage("", "/Resources<</XObject<</X 5 0 R>>>>", "/X Do",
			formOf("/Resources<</XObject<</I 6 0 R>>>>", "/I Do"), image), never},
		// Un seul de ces numéros suffit, et il y en a que la réunion ne donne à personne.
		"images d'un formulaire, sans objet": {onePage("", "/Resources<</XObject<</X 5 0 R>>>>", "/X Do",
			formOf("/Resources<</XObject<</A 66 0 R/B 67 0 R/C 68 0 R/D 69 0 R>>>>", "/A Do /B Do /C Do /D Do")), always},
	} {
		for order, sources := range map[int][]Source{first: {{PDF: c.pdf}, photo}, second: {photo, {PDF: c.pdf}}} {
			parts, merged, pages, err := joined(t, sources...)
			if err != nil {
				if name != "images d'un formulaire, sans objet" { // pdfcpu s'en aperçoit parfois
					t.Errorf("%s, position %d : %v", name, order, err)
				}
				continue
			}
			err = faithful(context.Background(), parts, merged, pages)
			var damaged *DamagedError
			if err == nil && name == "tampons dans une liste à part" && stampsKept(t, merged) {
				continue // pdfcpu tombe parfois sur les bons numéros : rien n'est perdu
			}
			switch {
			case c.lost&order == 0 && err != nil:
				t.Errorf("%s, position %d : %v", name, order, err)
			case c.lost&order != 0 && (!errors.As(err, &damaged) || !errors.Is(err, ErrDamaged) || damaged.Source != order-1):
				t.Errorf("%s, position %d : perte non vue, ou mal désignée : %#v", name, order, err)
			}
		}
	}
}

// formPDF rend un PDF qui a un champ rempli : les entrées de plus de son formulaire (l'objet
// 6 est sa police, l'objet 7 un dessin), et celles du champ.
func formPDF(settings, field string) []byte {
	return onePage("/AcroForm<</DA(/He 12 Tf 0 g)/Fields[5 0 R]"+settings+">>", withFont+"/Annots[5 0 R]", letters,
		"<</Type/Annot/Subtype/Widget/T(n)/F 4/Rect[50 50 250 80]"+field+">>", helvetica, formOf("", square), "<</FT/Sig/T(s)/Kids[5 0 R]>>")
}

const (
	textField = "/FT/Tx/V(Dupont)"
	signature = "/FT/Sig/AP<</N 7 0 R>>"
	painted   = "/AP<</N 7 0 R>>"
	fieldFont = "/DR<</Font<</He 6 0 R>>>>"
)

// Un document garde son formulaire tel qu'il était, réuni à des photos, à des PDF ordinaires
// ou à des PDF signés. Deux formulaires ne sont jamais réunis : pdfcpu donne aux champs de l'un
// les réglages de l'autre, et les lecteurs les redessinent avec d'autres valeurs.
func TestBuildFormulaires(t *testing.T) {
	ctx, photo := context.Background(), source(t, "petit.jpg")
	plain := Source{PDF: onePage("", withFont, letters)}
	signed := Source{PDF: formPDF("/SigFlags 3", signature)}
	signedFont := Source{PDF: formPDF("/SigFlags 3/DR<</Font<</Co "+strings.Replace(helvetica, "Helvetica", "Courier", 1)+">>>>", signature)}
	signedMore := Source{PDF: formPDF("/SigFlags 3/DR<</Font<</He 6 0 R/Co "+strings.Replace(helvetica, "Helvetica", "Courier", 1)+">>>>", signature)}
	inherited := Source{PDF: bytes.Replace(formPDF("/SigFlags 3", "/Parent 8 0 R"+painted), []byte("/Fields[5"), []byte("/Fields[8"), 1)}
	for _, redrawn := range []string{"", "/NeedAppearances false", "/NeedAppearances true"} {
		for _, look := range []string{"", painted} {
			form := Source{PDF: formPDF(fieldFont+redrawn, textField+look)}
			for name, other := range map[string]Source{"photo": photo, "ordinaire": plain, "signé": signed, "signé, avec une autre police": signedFont, "signé, avec une police de plus": signedMore, "signé, par héritage": inherited} {
				// Le premier PDF impose ses polices : le champ que le lecteur dessine perdrait la sienne.
				lost := name == "signé, avec une autre police" && (look == "" || strings.HasSuffix(redrawn, "true"))
				if n, err := Build(ctx, []Source{form, other}, io.Discard); err != nil || n != 2 {
					t.Errorf("formulaire%s%s, puis %s : %d pages, %v", redrawn, look, name, n, err)
				}
				if n, err := Build(ctx, []Source{other, form}, io.Discard); lost != errors.Is(err, ErrForms) || !lost && n != 2 {
					t.Errorf("%s, puis formulaire%s%s : %d pages, %v", name, redrawn, look, n, err)
				}
			}
			var forms *FormsError
			_, err := Build(ctx, []Source{form, photo, {PDF: formPDF(fieldFont, textField+painted)}}, io.Discard)
			if !errors.As(err, &forms) || !errors.Is(err, ErrForms) || !slices.Equal(forms.Sources, []int{0, 2}) {
				t.Errorf("deux formulaires%s%s : %v", redrawn, look, err)
			}
		}
	}
	if n, err := Build(ctx, []Source{signed, signedFont, inherited}, io.Discard); err != nil || n != 3 {
		t.Errorf("trois PDF signés : %d pages, %v", n, err)
	}
	// Un bouton « Imprimer » n'est pas un champ à remplir ; une case à cocher, si.
	form := Source{PDF: formPDF(fieldFont, textField+painted)}
	for flags, ok := range map[string]bool{"/Ff 65536": true, "/Ff 65540": true, "": false, "/Ff 32768": false} {
		button := Source{PDF: formPDF(fieldFont, "/FT/Btn"+flags+painted)}
		for name, sources := range map[string][]Source{"deux boutons": {button, button}, "puis formulaire": {button, form}, "après formulaire": {form, button}} {
			if n, err := Build(ctx, sources, io.Discard); ok && (err != nil || n != 2) || !ok && !errors.Is(err, ErrForms) {
				t.Errorf("bouton%s, %s : %d pages, %v", flags, name, n, err)
			}
		}
	}
}

// Les réglages d'un formulaire sans champ visible s'étendraient aux champs de l'autre.
func TestFideliteReglagesDuFormulaire(t *testing.T) {
	photo := source(t, "petit.jpg")
	signed := Source{PDF: formPDF("/NeedAppearances true", signature)}
	form := Source{PDF: formPDF(fieldFont, textField+painted)}
	for name, sources := range map[string][]Source{"ensuite": {photo, signed, form}, "d'abord": {photo, form, signed}} {
		var forms *FormsError
		if _, err := Build(context.Background(), sources, io.Discard); !errors.As(err, &forms) || !slices.Equal(forms.Sources, []int{1, 2}) {
			t.Errorf("champs redessinés, formulaire %s : %v", name, err)
		}
	}
	// Et l'inverse : le réglage serait perdu.
	parts := []part{{formPDF(fieldFont+"/NeedAppearances true", textField+painted), 0}}
	if err := faithful(context.Background(), parts, formPDF(fieldFont, textField+painted), 1); !errors.Is(err, ErrDamaged) {
		t.Errorf("réglage perdu : %v", err)
	}
	if n, err := Build(context.Background(), []Source{photo, form}, io.Discard); err != nil || n != 2 {
		t.Errorf("formulaire seul : %d pages, %v", n, err)
	}
}

// Un formulaire d'Adobe (XFA) dessine lui-même ses pages : sans champ ordinaire pour le
// doubler, il ne resterait que « Veuillez patienter ».
func TestBuildFormulaireAdobe(t *testing.T) {
	photo := source(t, "petit.jpg")
	for name, c := range map[string]struct {
		pdf []byte
		ok  bool
	}{
		"dit par le catalogue": {onePage("/NeedsRendering true", withFont, letters), false},
		"sans champ":           {onePage("/AcroForm<</XFA 5 0 R/Fields[]>>", withFont, letters, stream("", "<x/>")), false},
		"doublé de champs":     {formPDF(fieldFont+"/XFA[(a)7 0 R]", textField+painted), true},
	} {
		for order, sources := range map[string][]Source{"d'abord": {{PDF: c.pdf}, photo}, "ensuite": {photo, {PDF: c.pdf}}} {
			if n, err := Build(context.Background(), sources, io.Discard); c.ok && (err != nil || n != 2) || !c.ok && !errors.Is(err, ErrDamaged) {
				t.Errorf("%s, %s : %d pages, %v", name, order, n, err)
			}
		}
	}
}

// Un nombre que pdfcpu ne sait pas lire déplacerait le dessin, ou le ferait disparaître : les
// deux lectures auraient le même manque.
func TestBuildNombreIllisible(t *testing.T) {
	for text, ok := range map[string]bool{
		"<</A[1 -2 +3 4. .5 -.5 0.25 007]>>":         true,
		"<</A 12 0 R/B(50-3 \\) (5e1) --5)/C<5e1>>>": true,
		"<</5e1/50-3/C[/1.2.3]>>%50-3\n12":           true,
		"1234endobj 50-3":                            true,
		"<</Length 5>>stream\n50-3":                  true,
		"-9223372036854775808":                       true,
		"[50-3]":                                     false,
		"[5e1]":                                      false,
		"[1 --50]":                                   false,
		"<</CA 5e-1>>":                               false,
		"[0.00-35]":                                  false,
		"[1.2.3]":                                    false,
		"[-]":                                        false,
		"[99999999999999999999]":                     false,
		"(a\\)b(c)d)5e1":                             false,
		"<</A<5e1>/B 5e1>>":                          false,
	} {
		if legible([]byte(text)) != ok {
			t.Errorf("%q : %v", text, !ok)
		}
	}
	photo := source(t, "petit.jpg")
	page := func(number string) []string {
		return []string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
			"<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 300]/Resources<</ExtGState<</G1<</LW " + number + ">>>>>>>>"}
	}
	for number, ok := range map[string]bool{"50": true, "50.0": true, "50-3": false, "99999999999999999999": false} {
		for name, pdf := range map[string][]byte{"à part": pdfOf(page(number)...), "compressé": packedObjects(page(number)...)} {
			if n, err := Build(context.Background(), []Source{{PDF: pdf}, photo}, io.Discard); ok && (err != nil || n != 2) || !ok && !errors.Is(err, ErrDamaged) {
				t.Errorf("%s, %s : %d pages, %v", number, name, n, err)
			}
		}
	}
}

// Ces écarts de pdfcpu ne se voient pas : ils ne doivent pas faire refuser un bon PDF.
func TestFideliteTolerances(t *testing.T) {
	page := func(resources, contents string, more ...string) []byte {
		return pdfOf(append([]string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
			"<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Resources<<" + resources + ">>/Contents " + contents + ">>", stream("", square)}, more...)...)
	}
	const measured = "<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding/FirstChar 0/LastChar 0/Widths[0]/FontDescriptor<<>>>>"
	for name, c := range map[string][2][]byte{
		"mesures ajoutées":                  {page("/Font<</F1"+helvetica+">>", "4 0 R"), page("/Font<</F1"+measured+">>", "4 0 R")},
		"sorte inconnue":                    {page("/Autre<</A 4 0 R>>", "4 0 R"), page("", "4 0 R")},
		"propriété qui n'est pas un calque": {page("/Properties<</M<</MCID 1>>>>", "4 0 R"), page("/Properties<</M<</MCID 2>>>>", "4 0 R")},
		"contenu vide":                      {page("", "[5 0 R 4 0 R]", stream("", "")), page("", "[4 0 R]")},
		"treizième décimale":                {page("/ExtGState<</G<</LW 0.12345678901234>>>>", "4 0 R"), page("/ExtGState<</G<</LW 0.123456789012>>>>", "4 0 R")},
	} {
		if err := faithful(context.Background(), []part{{c[0], 0}}, c[1], 1); err != nil {
			t.Errorf("%s : %v", name, err)
		}
	}
}

// Un dessin qui se montre quand un calque est masqué suit les réglages du PDF : ailleurs qu'en
// premier, ils sont perdus.
func TestBuildCalqueInverse(t *testing.T) {
	photo := source(t, "petit.jpg")
	for rule, ok := range map[string]bool{"/P/AllOff": false, "/P/AnyOff": false, "/VE[/Not 5 0 R]": false, "/P/AnyOn": true, "": true} {
		pdf := bytes.Replace(onePage("/OCProperties<</OCGs[5 0 R]/D<<>>>>", "/Resources<</Properties<</C1 6 0 R>>>>", "/OC/C1 BDC "+square+" EMC",
			"<</Type/OCG/Name(Calque)>>", "<</Type/OCMD/OCGs[5 0 R]"+rule+">>"), []byte("%PDF-1.4"), []byte("%PDF-1.7"), 1)
		if n, err := Build(context.Background(), []Source{{PDF: pdf}, photo}, io.Discard); err != nil || n != 2 {
			t.Errorf("%s, d'abord : %d pages, %v", rule, n, err)
		}
		if n, err := Build(context.Background(), []Source{photo, {PDF: pdf}}, io.Discard); ok && (err != nil || n != 2) || !ok && !errors.Is(err, ErrDamaged) {
			t.Errorf("%s, ensuite : %d pages, %v", rule, n, err)
		}
	}
}

// richPDF rend les objets d'une page qui emploie toutes les sortes de ressources et
// d'annotations. Les cinq premiers sont le catalogue, l'arbre des pages, la page, son
// contenu et ses ressources.
func richPDF(t testing.TB) []string {
	image := "/Type/XObject/Subtype/Image/Width 8/Height 8/BitsPerComponent 8/Filter/DCTDecode/ColorSpace"
	return []string{
		"<</Type/Catalog/Pages 2 0 R/OCProperties<</OCGs[18 0 R]/D<<>>>>/AcroForm<</Fields[17 0 R]/DA(/He 9 Tf)/DR<</Font<</He 20 0 R>>>>>>>>",
		"<</Type/Pages/Kids[3 0 R]/Count 1/Rotate 90/MediaBox[0 0 300 200]>>",
		"<</Type/Page/Parent 2 0 R/CropBox[10 10 200 150]/UserUnit 2/Contents[4 0 R]/Resources 5 0 R/Group<</S/Transparency/I true>>/Annots[16 0 R 17 0 R 21 0 R]>>",
		stream("", "/Fm Do /Im Do /P1 scn /S1 sh /G1 gs /C1 cs"),
		"<</Font<</F1 6 0 R/T3 7 0 R>>/XObject<</Im 9 0 R/Fm 11 0 R>>/Pattern<</P1 12 0 R>>/Shading<</S1 13 0 R>>/ExtGState<</G1 14 0 R>>/ColorSpace<</C1[/Indexed/DeviceRGB 1<FF000000FF00>]>>/Properties<</OC1 18 0 R>>>>",
		"<</Type/Font/Subtype/TrueType/BaseFont/ABC/FirstChar 65/LastChar 65/Widths[500]/FontDescriptor 19 0 R>>",
		"<</Type/Font/Subtype/Type3/FontBBox[0 0 750 750]/FontMatrix[.001 0 0 .001 0 0]/CharProcs<</a 8 0 R/P 8 0 R>>/Encoding<</Differences[97/a/P]>>/FirstChar 97/LastChar 98/Widths[1000 900]/Resources<</XObject<</P 9 0 R>>>>>>",
		stream("", "1000 0 0 0 750 750 d1 0 0 750 750 re f"),
		stream(image+"/DeviceGray/SMask 10 0 R", greyJPEG(t, 50)),
		stream(image+"/DeviceGray/Matte[0]", greyJPEG(t, 90)),
		formOf("/Matrix[1 0 0 1 5 5]/Resources<</XObject<</Im 9 0 R/Fm 11 0 R>>>>", "/Im Do"), // se cite lui-même
		stream("/Type/Pattern/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 20 20]/XStep 20/YStep 21/Resources<<>>", "1 0 0 rg 0 0 10 10 re f"),
		"<</ShadingType 2/ColorSpace/DeviceRGB/Coords[0 0 300 1]/Extend[true false]/Function<</FunctionType 2/Domain[0 1]/C0[1 0 0]/C1[0 0 1]/N 1>>>>",
		"<</Type/ExtGState/ca .5/CA .25/BM/Multiply/SMask<</S/Luminosity/G 15 0 R>>>>",
		formOf("/Group<</S/Transparency/CS/DeviceGray>>", "0 0 5 5 re f"),
		"<</Type/Annot/Subtype/Stamp/F 4/Rect[50 50 150 150]/AP<</N 11 0 R>>>>",
		"<</Type/Annot/Subtype/Widget/FT/Tx/T(n)/V(Dupont)/Q 1/F 4/Rect[50 50 250 80]/MK<</BG[1 0 0]>>>>",
		"<</Type/OCG/Name(Calque)>>",
		"<</Type/FontDescriptor/FontName/ABC/Flags 32/FontBBox[0 0 9 9]/ItalicAngle 0/Ascent 9/Descent 0/CapHeight 9/StemV 1>>",
		helvetica,
		"<</Type/Annot/Subtype/Square/F 4/Rect[50 50 150 150]/C[1 0 0]/BS<</W 3>>/P 3 0 R>>",
	}
}

// Rien de ce qui dessine une page ne peut changer sans être vu : chaque nom, chaque nombre et
// chaque objet d'un PDF est changé tour à tour, et le contrôle ne laisse passer que ce qui ne
// se dessine pas.
func TestFideliteToutChangement(t *testing.T) {
	bodies := richPDF(t)
	same := func(changed []string) bool {
		return faithful(context.Background(), []part{{pdfOf(bodies...), 0}}, pdfOf(changed...), 1) == nil
	}
	if !same(bodies) {
		t.Fatal("un PDF n'est pas égal à lui-même")
	}
	token := regexp.MustCompile(`\d+ 0 R|/\w+|[.\d]+|\([^)]*\)|<[0-9A-F]+>|true|false`)
	unseen := map[string]bool{}
	for i := range bodies {
		dict, data, _ := strings.Cut(bodies[i], "\nstream\n")
		try := func(what, change string) {
			changed := slices.Clone(bodies)
			if changed[i] = change; same(changed) {
				unseen[fmt.Sprintf("%d %s", i+1, what)] = true
			}
		}
		for _, at := range token.FindAllStringIndex(dict, -1) {
			for _, other := range []string{"/Zq", "7777", "null"} {
				try(dict[at[0]:at[1]], dict[:at[0]]+" "+other+dict[at[1]:]+bodies[i][len(dict):])
			}
		}
		if data != "" {
			try("données", dict+"\nstream\n"+strings.Replace(data, data[:1], "%", 1))
		}
		try("objet", "null")
	}
	// Ce qui ne se dessine pas : longueurs des flux, types que l'emploi dit déjà, retour à la
	// page, noms d'un champ et d'un calque, ressources vides. Du catalogue et de l'arbre des
	// pages, seul compte ce qui touche la page.
	aside := strings.Fields("Length 42 38 375 6 23 12 Type Annot Page Pages Parent 2_0_R P 3_0_R T (n) Name (Calque) 0")
	for what := range unseen {
		object, token, _ := strings.Cut(what, " ")
		token = strings.ReplaceAll(strings.TrimPrefix(token, "/"), " ", "_")
		if object != "1" && what != "12 /Resources" && !slices.Contains(aside, token) {
			t.Errorf("objet %s changé, et rien n'est vu", what)
		}
	}
	if len(unseen) == 0 || len(unseen) > 45 {
		t.Errorf("%d changements non vus", len(unseen))
	}
}

// packedObjects rend un PDF dont tous les objets sont dans un flux compressé : quelques Ko
// peuvent alors citer des millions d'objets.
func packedObjects(bodies ...string) []byte {
	var index, all, table, b bytes.Buffer
	row := func(kind byte, at, place int) {
		table.WriteByte(kind)
		table.Write(binary.BigEndian.AppendUint32(nil, uint32(at)))
		table.Write(binary.BigEndian.AppendUint16(nil, uint16(place)))
	}
	n := len(bodies)
	row(0, 0, 0)
	for i, body := range bodies {
		fmt.Fprintf(&index, "%d %d ", i+1, all.Len())
		all.WriteString(body + "\n")
		row(2, n+1, i)
	}
	b.WriteString("%PDF-1.5\n")
	row(1, b.Len(), 0)
	fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n+1, stream(fmt.Sprintf("/Type/ObjStm/N %d/First %d/Filter/FlateDecode", n, index.Len()),
		string(deflate(append(index.Bytes(), all.Bytes()...)))))
	start := b.Len()
	row(1, start, 0)
	fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\nstartxref\n%d\n%%%%EOF\n", n+2,
		stream(fmt.Sprintf("/Type/XRef/Size %d/W[1 4 2]/Root 1 0 R/Filter/FlateDecode", n+3), string(deflate(table.Bytes()))), start)
	return b.Bytes()
}

// Des PDF de quelques Ko qui citent mille fois mille objets, ou se citent eux-mêmes : les
// contrôles s'arrêtent vite, et prennent peu de mémoire.
func TestFidelitePiege(t *testing.T) {
	const page = "<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]%s>>"
	const pages = "<</Type/Pages/Kids[3 0 R]/Count 1>>"
	fonts := func(n int) (names string) {
		for i := range n {
			names += fmt.Sprintf("/F%d 5 0 R", i)
		}
		return names
	}(3000)
	photo := source(t, "petit.jpg")
	for name, c := range map[string]struct {
		pdf []byte
		ok  bool
	}{
		"polices citées partout": {packedObjects("<</Type/Catalog/Pages 2 0 R/Zz 4 0 R>>", pages, fmt.Sprintf(page, ""),
			"["+strings.Repeat("<</Font 6 0 R>>", 3000)+"]", helvetica, "<<"+fonts+">>"), true},
		"mille pages, mêmes polices": {packedObjects("<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids["+strings.Repeat("3 0 R ", 1000)+"]/Count 1000/Resources<</Font 6 0 R>>>>",
			fmt.Sprintf(page, ""), "null", helvetica, "<<"+fonts+">>"), true},
		"calques": {packedObjects("<</Type/Catalog/Pages 2 0 R/OCProperties<</OCGs 6 0 R/D<</BaseState/OFF/ON 7 0 R>>>>>>", pages,
			fmt.Sprintf(page, "/Resources<</Properties<</C1 5 0 R>>>>"), "<</Type/OCG/Name(a)>>", "<</Type/OCG/Name(b)>>",
			"["+strings.Repeat("5 0 R ", 40_000)+"]", "["+strings.Repeat("4 0 R ", 40_000)+"5 0 R]"), true},
		"formulaire dans lui-même": {onePage("", "/Resources<</XObject<</X 5 0 R>>>>", "/X Do",
			formOf("/Resources<</XObject<</X 5 0 R/Y 6 0 R>>>>", "/Y Do"), formOf("/Resources<</XObject<</X 5 0 R>>>>", square)), true},
	} {
		for order, sources := range map[string][]Source{"d'abord": {{PDF: c.pdf}, photo}, "ensuite": {photo, {PDF: c.pdf}}} {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			_, err := Build(context.Background(), sources, io.Discard)
			took := time.Since(start)
			runtime.ReadMemStats(&after)
			if (err == nil) != c.ok {
				t.Errorf("%s, %s : %v", name, order, err)
			}
			if mega := (after.TotalAlloc - before.TotalAlloc) >> 20; took > 5*time.Second || mega > 300 {
				t.Errorf("%s, %s : %v, %d Mo", name, order, took, mega)
			} else {
				t.Logf("%s, %s : %v, %d Mo pour %d Ko", name, order, took, mega, len(c.pdf)>>10)
			}
		}
	}
}

// Un arbre de pages qui se cite lui-même, ou sans fin, ne retient pas la relecture ; un délai
// passé non plus.
func TestFideliteArretee(t *testing.T) {
	loop := pdfOf("<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[2 0 R 2 0 R]/Count 1>>")
	if err := faithful(context.Background(), []part{{loop, 0}}, loop, 1); !errors.Is(err, ErrDamaged) {
		t.Errorf("arbre sans fin : %v", err)
	}
	pdf := scanPDF(1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := faithful(ctx, []part{{pdf, 0}}, pdf, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("délai passé : %v", err)
	}
	if err := faithful(context.Background(), []part{{pdf, 0}}, []byte("%PDF-1.4 rien"), 1); !errors.Is(err, ErrDamaged) {
		t.Errorf("PDF réuni illisible : %v", err)
	}
	if err := faithful(context.Background(), []part{{pdf, 0}}, scanPDF(2), 1); !errors.Is(err, ErrDamaged) {
		t.Errorf("une page de trop : %v", err)
	}
}

// Mille pages qui partagent vingt mille contenus vides, en 10 Ko : les contrôles s'arrêtent
// avec le délai, et le disent.
func TestBuildDelaiPasse(t *testing.T) {
	const pages, repeated = 1000, 20_000
	bodies := []string{"<</Type/Catalog/Pages 2 0 R>>", ""}
	var kids strings.Builder
	for i := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 3+i)
		bodies = append(bodies, fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Contents %d 0 R>>", 3+pages))
	}
	bodies[1] = fmt.Sprintf("<</Type/Pages/Kids[%s]/Count %d>>", kids.String(), pages)
	bodies = append(bodies, "["+strings.Repeat(fmt.Sprintf("%d 0 R ", 4+pages), repeated)+"]", stream("/Filter/FlateDecode", string(deflate(nil))))
	pdf := pdfOf(bodies...)
	for name, run := range map[string]func(ctx context.Context) error{
		"avant la réunion": func(ctx context.Context) error {
			_, err := Build(ctx, []Source{{PDF: pdf}, {PDF: scanPDF(1)}}, io.Discard)
			return err
		},
		"après": func(ctx context.Context) error { return faithful(ctx, []part{{pdf, 0}}, pdf, pages) },
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		start := time.Now()
		err := run(ctx)
		if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || took > 4*time.Second {
			t.Errorf("%s : %v après %v", name, err, took)
		}
		cancel()
	}
}

// countdown est un contexte annulé après left regards.
type countdown struct {
	context.Context
	left *int
}

func after(left int) countdown { return countdown{context.Background(), &left} }

func (c countdown) Err() error {
	if *c.left--; *c.left < 0 {
		return context.Canceled
	}
	return nil
}

// Où que tombe l'arrêt, une réunion interrompue le dit : elle ne rend jamais un bon PDF pour
// abîmé.
func TestBuildInterrompuPartout(t *testing.T) {
	sources := []Source{{PDF: pdfOf(richPDF(t)...)}, {PDF: pdfOf(scanBodies(t)...)}}
	stops := 0
	for left := 0; ; left += 7 {
		_, err := Build(after(left), sources, io.Discard)
		if err == nil {
			break
		}
		if stops++; !errors.Is(err, context.Canceled) {
			t.Errorf("arrêt au regard %d : %v", left, err)
		}
	}
	if stops < 100 {
		t.Errorf("%d regards seulement", stops)
	}
}

// Chaque boucle qu'un PDF peut allonger à volonté regarde le délai.
func TestDelaiDansLesBoucles(t *testing.T) {
	pdf := pdfOf("<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Contents[4 0 R 4 0 R 4 0 R]/Annots[5 0 R 5 0 R 5 0 R]>>", stream("", square),
		"<</Type/Annot/Subtype/Square/Rect[0 0 5 5]>>")
	doc, err := readDrawing(context.Background(), pdf, 1)
	if err != nil {
		t.Fatal(err)
	}
	page := doc.next()
	check := func(ctx context.Context) *checker {
		return &checker{ctx: ctx, doc: doc.Context, pdf: pdf, seen: map[int]bool{}, listed: map[int]bool{}, budget: 1 << 20}
	}
	compare := func(ctx context.Context) *comparison {
		return &comparison{ctx: ctx, a: doc, b: doc, seen: map[pair]bool{}}
	}
	blank := node{dict: types.Dict{"Type": types.Name("Page")}}
	for name, loop := range map[string]struct {
		run  func(ctx context.Context) bool
		left int
	}{
		"objets":       {func(ctx context.Context) bool { return check(ctx).objects() }, 2},
		"pages, avant": {func(ctx context.Context) bool { return check(ctx).page(blank) }, 0},
		"formulaires, avant": {func(ctx context.Context) bool {
			c := check(ctx)
			c.forms = slices.Repeat([]form{{StreamDict: types.StreamDict{Dict: types.Dict{"Resources": types.Dict{}}}}}, 3)
			return c.allForms()
		}, 2},
		"contenus, avant": {func(ctx context.Context) bool { return check(ctx).page(node{dict: page.dict}) }, 2},
		"pages, après": {func(ctx context.Context) bool {
			return compare(ctx).page(&branch{dict: blank.dict}, &branch{dict: blank.dict})
		}, 0},
		"annotations, après": {func(ctx context.Context) bool { return compare(ctx).own(page.dict, page.dict) }, 2},
		"contenus, après": {func(ctx context.Context) bool {
			return len((&drawing{Context: doc.Context, ctx: ctx}).contents(page.dict)) == 3
		}, 2},
	} {
		if !loop.run(context.Background()) {
			t.Errorf("%s : l'essai ne dit rien", name)
		}
		if loop.run(after(loop.left)) {
			t.Errorf("%s : le délai n'est pas regardé", name)
		}
	}
}

// Les gardes du contrôle lui-même.
func TestFideliteGardes(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	c := comparison{ctx: stopped, a: &drawing{}, b: &drawing{}}
	long := slices.Repeat(types.Array{types.Integer(1)}, 5000)
	if c.values(long, long) {
		t.Error("délai passé : la comparaison continue")
	}
	// Deux tableaux qui se citent l'un l'autre, à une épaisseur près : la récursion est coupée.
	page := func(group string, more ...string) []byte {
		return pdfOf(append([]string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
			"<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Group " + group + ">>"}, more...)...)
	}
	if err := faithful(context.Background(), []part{{page("4 0 R", "[[4 0 R]]"), 0}}, page("[4 0 R]", "[[4 0 R]]"), 1); !errors.Is(err, ErrDamaged) {
		t.Errorf("tableaux sans fin : %v", err)
	}
	// Neuf cents objets, tous comparés les uns aux autres : la table est bornée.
	const n = 900
	left, right := make([]string, n), strings.Builder{}
	for i := range n {
		fmt.Fprintf(&right, "%d 0 R ", 5+i)
		left[i] = strings.Repeat(fmt.Sprintf("%d 0 R ", 5+i), n)
	}
	zeros := slices.Repeat([]string{"0"}, n)
	one := packedObjects(append([]string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Group 4 0 R>>", "[" + strings.Join(left, "") + "]"}, zeros...)...)
	two := packedObjects(append([]string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Group 4 0 R>>", "[" + strings.Repeat(right.String(), n) + "]"}, zeros...)...)
	if err := faithful(context.Background(), []part{{one, 0}}, two, 1); !errors.Is(err, ErrDamaged) {
		t.Errorf("table pleine : %v", err)
	}
	// Sans réglage de calques au départ, il n'y en a pas à perdre.
	free := page("null", "null")
	free = bytes.Replace(free, []byte("/Group null"), []byte("/Resources<</Properties<</C1<</Type/OCMD/P/AllOff>>>>>>"), 1)
	if err := faithful(context.Background(), []part{{free, 0}}, free, 1); err != nil {
		t.Errorf("calque sans réglage : %v", err)
	}
	// La page cite le flux qui range les objets : deux valeurs que Go ne sait pas comparer.
	odd := packedObjects("<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>", "<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Group 4 0 R>>")
	if err := faithful(context.Background(), []part{{odd, 0}}, odd, 1); !errors.Is(err, ErrDamaged) {
		t.Errorf("faute rattrapée : %v", err)
	}
}
