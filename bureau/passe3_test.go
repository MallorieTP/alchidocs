package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alchidocs/internal/cli"
	"alchidocs/internal/run"
)

func TestRefusAvantLecture(t *testing.T) {
	for _, ext := range []string{".doc", ".XLS", ".ppt", ".xlsx", ".XlsM", ".PPTX", ".pptm"} {
		name := "introuvable" + ext
		_, _, reason, err := convert(t.Context(), name)
		if !recognized(name) || err != nil || !strings.Contains(reason, "exportez") || len(ext) == 5 && !strings.Contains(reason, excludedFormat) {
			t.Error(ext, err, reason)
		}
	}
}
func TestPertesRepetees(t *testing.T) {
	for _, text := range []string{"Rivière Rivière", "Verre bois verre bois"} {
		if compareText(text, strings.Fields(text)[0]+" bois") == nil {
			t.Error(text)
		}
	}
}
func TestPartiesLiees(t *testing.T) {
	p := wordParts("Place")
	ns := wordNS
	p[2][1] = strings.Replace(p[2][1], "</body>", `<object><t>Objet</t></object><sectPr><headerReference r:id="h"/></sectPr></body>`, 1)
	p = append(p, [2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="h" Type="` + docRel + `header" Target="annexe.xml"/></Relationships>`}, [2]string{"word/annexe.xml", `<hdr xmlns="` + ns + `"><p><r><t>Sommet</t></r></p></hdr>`}, [2]string{"word/headerOrphelin.xml", `<hdr xmlns="` + ns + `"><p><r><t>Oubli</t></r></p></hdr>`})
	i, e := Preflight("p.docx", zipData(t, p))
	if e != nil {
		t.Fatal(e)
	}
	if s := i.text.String(); !strings.Contains(s, "Sommet") || strings.Contains(s, "Oubli") || strings.Contains(s, "Objet") {
		t.Fatal(s)
	}
}
func avecAccessoires(t *testing.T) []byte {
	p := wordParts("Vélos")
	p = append(p, [2]string{"customXml/item1.xml", "<proprietes><include/></proprietes>"}, [2]string{"docProps/thumbnail.png", illustration(t)}, [2]string{"word/printerSettings/printerSettings1.bin", "réglages"}, [2]string{"word/fonts/font1.odttf", "police"}, [2]string{"word/media/image1.emf", "dessin"}, [2]string{"word/drawings/vmlDrawing1.vml", "<xml/>"})
	data := zipData(t, p)
	n := bytes.Index(data, []byte("PK\x07\x08"))
	if n < 0 {
		t.Fatal("descripteur absent")
	}
	clear(data[n+8 : n+16])
	return data
}
func TestDescripteurs(t *testing.T) {
	data := avecAccessoires(t)
	if _, e := Preflight("v.docx", data); e != nil {
		t.Error(e)
	}
	n := bytes.Index(data, []byte("PK\x01\x02"))
	data[n+16] ^= 1
	if _, e := Preflight("v.docx", data); e == nil || !strings.Contains(e.Error(), "endommagé") {
		t.Error(e)
	}
}
func TestAnnulationTri(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, why, _ := prepare(ctx, "test.docx", []byte("invalide"), func(context.Context, []byte) ([]byte, error) { t.Fatal("lancement"); return nil, nil })
	if !strings.Contains(why, "interrompue") {
		t.Fatal(why)
	}
}

func TestSeuilsSurDocuments(t *testing.T) {
	for _, n := range []int{99999, 100000, 100001} {
		for _, tag := range []string{`<pt idx="%d"/>`, `<ptCount val="%d"/>`, `<lvl ptCount="%d"/>`} {
			parts := officeFixture([2]string{"word/charts/chart1.xml", fmt.Sprintf(tag, n)})
			_, err := Preflight("relevé.docx", zipData(t, parts))
			if err != chartRefusal {
				t.Fatal(n, tag, err)
			}
		}
	}
}
func TestCapaciteIndisponible(t *testing.T) {
	o := folders(t)
	cli.MemoryCapped = false
	configureBureau()
	t.Cleanup(func() { run.BureauUnavailable = "" })
	name := filepath.Join(o.In[0], "fleurs.docx")
	if e := os.WriteFile(name, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(o.In[0], "fleurs.png"), []byte(illustration(t)), 0600); e != nil {
		t.Fatal(e)
	}
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		t.Fatal("lecture")
		return nil, "", "", nil
	}
	r, e := run.Execute(t.Context(), o)
	if e != nil || r.ExitCode() != 1 || len(r.Made) != 1 || len(r.Skipped) != 1 || r.Skipped[0].Reason != unavailable() || run.BureauReady() {
		t.Fatal(r, e)
	}
	if b, e := os.ReadFile(name); e != nil || string(b) != "original" {
		t.Fatal(e)
	}
}
func TestPaquetApresEssais(t *testing.T) {
	b, e := os.ReadFile("build.ps1")
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Index(b, []byte("[IO.Directory]::Move")) < bytes.Index(b, []byte("go test -count")) || bytes.Contains(b, []byte("'dist/alchidocs-bureau.exe'")) {
		t.Fatal("candidat préparé directement dans la distribution")
	}
}

func TestEnteteInutilisee(t *testing.T) {
	p := wordParts("Place")
	p = append(p, [2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="h" Type="` + docRel + `header" Target="header2.xml"/></Relationships>`}, [2]string{"word/header2.xml", `<hdr xmlns="` + wordNS + `"><p><r><t>Orphelin</t></r></p></hdr>`})
	i, e := Preflight("plan.docx", zipData(t, p))
	if e != nil || strings.Contains(i.text.String(), "Orphelin") {
		t.Fatal(e)
	}
}

// Déclencher une vraie annulation au premier contrôle suivant le début
// du décodage, sans faire dépendre le résultat de la vitesse du poste.
type cancelDuringXML struct {
	context.Context
	cancel     context.CancelFunc
	inspection *inspection
}

func (c cancelDuringXML) Err() error {
	if c.inspection.nodes > 0 {
		c.cancel()
	}
	return c.Context.Err()
}
func TestAnnulationPendantTri(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	i := &inspection{}
	i.ctx = cancelDuringXML{ctx, cancel, i}
	xml := "<doc>" + strings.Repeat("<p/>", 1000) + "</doc>"
	if err := i.xml("word/extra.xml", []byte(xml)); err != context.Canceled || i.nodes < 1 || i.nodes > 256 {
		t.Fatal(err, i.nodes)
	}
}

func TestOmissionLocale(t *testing.T) {
	body := strings.Repeat("lavande sauge ", 500)
	for _, pos := range []int{0, 250, 499} {
		start := pos * len("lavande sauge ")
		got := body[:start] + body[start+len("lavande sauge "):]
		var i inspection
		if i.compare(t.Context(), body, "", got, 1, len(got)) != nil || !strings.Contains(i.note(), "2 mots sur 1000 non retrouvés") {
			t.Fatal(pos)
		}
	}
	if !errors.Is(compareText("Lot 1458", "Lot 1485"), missing) {
		t.Fatal("nombre modifié")
	}
	if !errors.Is(compareText("début "+body+"fin", "fin "+body+"début"), unordered) {
		t.Fatal("témoins permutés")
	}
	if compareText("oﬃce", "office") != nil {
		t.Fatal("ligature")
	}
}
func TestNotesReferencees(t *testing.T) {
	i, err := Preflight("semis.docx", letter(t))
	if err != nil {
		t.Fatal(err)
	}
	text := i.text.String()
	for _, note := range []string{"Germination", "Récolte"} {
		if !errors.Is(compareWord(t.Context(), text[:i.bodyEnd], text[i.bodyEnd:], strings.Replace(text, note, "", 1)), missing) {
			t.Fatal(note)
		}
	}
	p := wordParts("Nuages")
	p[2][1] = strings.Replace(p[2][1], "</r>", `<endnoteReference id="5"/></r>`, 1)
	if _, err = Preflight("ciel.docx", zipData(t, p)); err == nil || !strings.Contains(err.Error(), "note Word") {
		t.Fatal(err)
	}
}
func TestPoliceEtRevisions(t *testing.T) {
	for _, tag := range []string{"ins", "del", "moveFrom", "moveTo", "pPrChange", "rPrChange", "webHidden", "specVanish", "vanish"} {
		p := wordParts("Atelier")
		p[2][1] = strings.Replace(p[2][1], "<r>", "<r><"+tag+"/>", 1)
		p = append(p, [2]string{"word/fonts/police.ttf", "inerte"})
		_, e := Preflight("atelier.docx", zipData(t, p))
		if e != tracked && e != hidden {
			t.Fatal(tag, e)
		}
	}
}
