package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/sys/windows"

	"alchidocs/internal/run"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == aux {
		os.Exit(serve())
	}
	os.Exit(m.Run())
}

func target(t *testing.T) string {
	t.Helper()
	if path := os.Getenv("ALCHIDOCS_BUREAU_EXE"); path != "" && filepath.IsAbs(path) {
		return path
	}
	path, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	return path
}

func TestAuxiliaireWindows(t *testing.T) {
	exe := target(t)
	// Une seule sonde. Si Windows refuse, aucune répétition pour les deux formats.
	input, writer, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer writer.Close()
	reader, output, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	pi, e := launch(exe, input, output)
	input.Close()
	output.Close()
	if e != nil {
		t.Fatal(e)
	}
	defer pi.close()
	timer := time.AfterFunc(10*time.Second, func() { windows.TerminateProcess(pi.Process, 2) })
	defer timer.Stop()
	var cap uint64
	if e = binary.Read(reader, le, &cap); e != nil || cap == 0 || cap > hardMemoryCap {
		t.Fatal("plafond", e)
	}
	if e = windows.TerminateProcess(pi.Process, 2); e != nil {
		t.Fatal(e)
	}
	if status, e := windows.WaitForSingleObject(pi.Process, 3000); e != nil || status != 0 {
		t.Fatal("arrêt", e)
	}
	timer.Stop()
	t.Run("délai", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
		defer cancel()
		_, e := exchange(ctx, exe, wordDocument(t, "Atelier"), nil)
		if ctx.Err() != context.DeadlineExceeded || e == nil || !strings.Contains(e.Error(), "délai") {
			t.Fatal(e)
		}
	})
	t.Run("parent", testParent)
	for ext, s := range map[string]string{".docx": "Jardin", ".docm": "Céramique"} {
		t.Run(ext, func(t *testing.T) {
			data := wordDocument(t, s)
			i, e := Preflight("test"+ext, data)
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			var stats <-chan measures
			start := time.Now()
			pdf, e := exchange(ctx, exe, data, func(pi windows.ProcessInformation) { stats = monitor(pi) })
			if e != nil {
				t.Fatal(e)
			}
			elapsed := time.Since(start)
			m := <-stats
			t.Logf("%s %d ms, pic résident %d octets, %d relevés, %d écritures %d/%d octets. %s", ext, elapsed.Milliseconds(), m.peak, m.samples, m.writes, m.written, len(pdf)+8, i.note())
			if m.writes != 2 || m.written != uint64(len(pdf)+8) || m.samples == 0 || m.peak == 0 || m.err != nil {
				t.Fatal(m)
			}
			if e = i.validate(ctx, pdf); e != nil {
				t.Fatal(e)
			}
			if ext == ".docx" {
				source := wordDocument(t, s+"</t></r></p><p><r><t>Paragraphe perdu")
				testLoss(t, source, pdf)
				if err := i.validate(ctx, withoutUnicode(t, pdf)); err == nil || !strings.Contains(err.Error(), "texte du PDF illisible") || !strings.Contains(err.Error(), "1 page") || !strings.Contains(err.Error(), "0 caractères") {
					t.Fatal(err)
				}
			}
			if compareText(s, pdfText(t, pdf)) != nil {
				t.Fatal("texte témoin absent")
			}
			i.text.Reset()
			i.text.WriteString("Absent")
			i.bodyEnd = i.text.Len()
			if i.validate(ctx, pdf) == nil {
				t.Fatal("texte absent accepté")
			}
		})
	}
	t.Run("rangement", func(t *testing.T) {
		o := folders(t)
		o.Report = filepath.Join(filepath.Dir(o.Done), "bilan.csv")
		data := zipData(t, officeFixture([2]string{"word/vbaProject.bin", "inert"}))
		for _, p := range []string{filepath.Join(o.In[0], "plan.docm"), filepath.Join(o.Done, "plan.docm"), filepath.Join(o.Out, "plan.pdf")} {
			if err := os.WriteFile(p, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		r, e := run.Execute(t.Context(), o)
		if e != nil || len(r.Made) != 1 || len(r.Made[0].Office) != 1 || !strings.Contains(r.Made[0].Office[0], "macros") {
			t.Fatal(r, e)
		}
		saved, err := filepath.Glob(filepath.Join(o.Done, "plan (*).docm"))
		if err != nil || len(saved) != 1 {
			t.Fatal("original horodaté", saved, err)
		}
		for _, p := range []string{filepath.Join(o.Done, "plan.docm"), saved[0], filepath.Join(o.Out, "plan.pdf")} {
			if original, e := os.ReadFile(p); e != nil || !bytes.Equal(original, data) {
				t.Fatal(p, e)
			}
		}
		note := r.Made[0].Office[0]
		report, err := os.ReadFile(o.Report)
		encoded, je := json.Marshal(r)
		if err != nil || je != nil || !strings.Contains(string(report), note) || !strings.Contains(string(encoded), note) || strings.Count(run.Bilan(r, o.Out), note) != 1 {
			t.Fatal("bilan", err, je)
		}
		pdf, e := os.ReadFile(filepath.Join(o.Out, "plan (2).pdf"))
		if e != nil {
			t.Fatal(e)
		}
		i, _ := Preflight("plan.docm", data)
		if e = i.validate(t.Context(), pdf); e != nil {
			t.Fatal(e)
		}
	})
}

// Le grand-parent garde le tube d'entrée ouvert pour distinguer la
// disparition du parent d'une simple fin de fichier.
func testParent(t *testing.T) {
	exe, _ := os.Executable()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestIntermediaire$")
	cmd.Env = append(os.Environ(), "TEST_INTERMEDIAIRE=1")
	in, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	defer in.Close()
	out, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	var pid uint32
	if _, e = fmt.Fscanln(out, &pid); e != nil {
		t.Fatal(e)
	}
	child, e := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if e != nil {
		t.Fatal(e)
	}
	defer windows.CloseHandle(child)
	if e = cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	cmd.Wait()
	if status, e := windows.WaitForSingleObject(child, 3000); e != nil || status != 0 {
		t.Fatal("auxiliaire orphelin", e)
	}
}

func TestIntermediaire(t *testing.T) {
	if os.Getenv("TEST_INTERMEDIAIRE") != "1" {
		return
	}
	reader, output, e := os.Pipe()
	if e != nil {
		os.Exit(2)
	}
	pi, e := launch(target(t), os.Stdin, output)
	if e != nil {
		os.Exit(2)
	}
	output.Close()
	var cap uint64
	if binary.Read(reader, le, &cap) != nil || cap == 0 {
		os.Exit(2)
	}
	fmt.Println(pi.ProcessId)
	windows.WaitForSingleObject(pi.Process, 10000)
	os.Exit(2)
}

func TestExemplesPilote(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"lettre.docx", letter(t)},
		{"atelier.docx", wordDocument(t, "Reliure et gravure")},
		{"stock.docx", wordDocument(t, "Tissu 48 mètres")},
	} {
		t.Run(tc.name, func(t *testing.T) { checkDocument(t, tc.name, tc.data) })
	}
}

func TestAjoutDansPDFReel(t *testing.T) {
	pdf, _ := verifiedDocument(t, "programme.docx", wordDocument(t, "Atelier de poterie</t></r></p><p><r><t>Annexe non prévue"))
	data := wordDocument(t, "Atelier de poterie")
	out, note, reason, _ := prepare(t.Context(), "atelier.docx", data, func(context.Context, []byte) ([]byte, error) { return pdf, nil })
	if out == nil || reason != "" || !strings.Contains(note, "3 mots du PDF sans correspondance dans le texte du fichier") || strings.Contains(note, "Annexe") {
		t.Fatal(reason)
	}
}

func checkDocument(t *testing.T, name string, data []byte) string {
	t.Helper()
	_, note := verifiedDocument(t, name, data)
	return note
}
func verifiedDocument(t *testing.T, name string, data []byte) ([]byte, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	var stats <-chan measures
	wire := 0
	start := time.Now()
	pdf, note, reason, err := prepare(ctx, name, data, func(ctx context.Context, data []byte) ([]byte, error) {
		response, e := exchange(ctx, target(t), data, func(pi windows.ProcessInformation) { stats = monitor(pi) })
		wire = len(response)
		return response, e
	})
	if err != nil || reason != "" || len(pdf) == 0 {
		t.Fatal(name, reason, err)
	}
	m := <-stats
	t.Logf("%s %d ms, pic résident %d octets, %d relevés, écritures %d/%d octets. %s", name, time.Since(start).Milliseconds(), m.peak, m.samples, m.written, wire+8, note)
	if m.writes != 2 || m.written != uint64(wire+8) || m.samples == 0 || m.peak == 0 || m.err != nil {
		t.Fatal(m)
	}
	return pdf, note
}

func testLoss(t *testing.T, source, pdf []byte) {
	t.Helper()
	got, note, reason, _ := prepare(t.Context(), "guide.docx", source, func(context.Context, []byte) ([]byte, error) { return pdf, nil })
	if got != nil || note != "" || !strings.Contains(reason, "2 mots sur 3") {
		t.Fatal("perte de texte non signalée", reason)
	}
}

func TestDocumentsComplets(t *testing.T) {
	data := letter(t)
	i, e := Preflight("semis.docx", data)
	if e != nil {
		t.Fatal(e)
	}
	for _, word := range []string{"Pépinière", "Carottes", "Printemps", "Germination", "Récolte"} {
		if !strings.Contains(i.text.String(), word) {
			t.Fatal("source", word)
		}
	}
	for _, word := range []string{"Annotation", "Inutilisée", "Inventaire"} {
		if strings.Contains(i.text.String(), word) {
			t.Fatal(word)
		}
	}
	pdf, note := verifiedDocument(t, "semis.docx", data)
	text := pdfText(t, pdf)
	for _, omitted := range []string{"Annotation", "Inventaire", "Inutilisée"} {
		if strings.Contains(text, omitted) {
			t.Fatal("donnée non imprimable reproduite", omitted)
		}
	}
	for _, expected := range []string{"Germination", "Récolte", "Carottes", "Radis", "Pépinière", "Printemps"} {
		if !strings.Contains(text, expected) {
			t.Fatal("texte absent du PDF", expected)
		}
	}
	for _, want := range []string{"mise en page", "images", "Commentaires non reproduits"} {
		if !strings.Contains(note, want) {
			t.Fatal(note)
		}
	}
}

func withoutUnicode(t *testing.T, pdf []byte) []byte {
	t.Helper()
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	doc, e := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf), conf)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, entry := range doc.Table {
		if d, ok := entry.Object.(types.Dict); ok && d["ToUnicode"] != nil {
			delete(d, "ToUnicode")
			found = true
		}
	}
	var out bytes.Buffer
	if !found {
		t.Fatal("table Unicode absente")
	}
	if e = api.WriteContext(t.Context(), doc, &out); e != nil {
		t.Fatal(e)
	}
	if _, e = api.ReadAndValidate(t.Context(), bytes.NewReader(out.Bytes()), conf); e != nil {
		t.Fatal(e)
	}
	return out.Bytes()
}

func pdfText(t *testing.T, pdf []byte) string {
	t.Helper()
	conf := model.NewDefaultConfiguration()
	conf.Offline = true
	doc, err := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf), conf)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for page := 1; page <= doc.PageCount; page++ {
		if e := pageText(t.Context(), doc, page, &out, new(int)); e != nil {
			t.Fatal(e)
		}
	}
	return out.String()
}

// Un dossier vide tient lieu de profil, de cache et de répertoire temporaire
// du parent. Windows signale aussi les créations suivies d’un effacement.
// Les compteurs du processus couvrent, eux, tous les chemins.
func TestSansCacheWindows(t *testing.T) {
	dir := t.TempDir()
	for _, k := range []string{"LOCALAPPDATA", "APPDATA", "USERPROFILE", "HOME", "TMP", "TEMP", "TMPDIR", "XDG_CACHE_HOME"} {
		t.Setenv(k, dir)
	}
	lib := windows.NewLazySystemDLL("kernel32.dll")
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, _, err := lib.NewProc("FindFirstChangeNotificationW").Call(uintptr(unsafe.Pointer(path)), 1, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME)
	if windows.Handle(h) == windows.InvalidHandle {
		t.Fatal(err)
	}
	defer lib.NewProc("FindCloseChangeNotification").Call(h)
	checkDocument(t, "serre.docx", letter(t))
	if status, e := windows.WaitForSingleObject(windows.Handle(h), 0); e != nil || status != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("création dans le profil ou le cache", status, e)
	}
}

func TestPoliceEtObjets(t *testing.T) {
	p := wordParts("Astronomie")
	p = append(p, wordDocumentRelation("settings", "settings.xml"))
	p[2][1] = strings.Replace(p[2][1], "<r>", `<r><rPr><rFonts xmlns:w="`+wordNS+`" w:ascii="PoliceAbsenteFictive" w:hAnsi="PoliceAbsenteFictive"/></rPr>`, 1)
	p = append(p, [2]string{"word/fonts/police.ttf", "inerte"}, [2]string{"word/activeX/activeX1.bin", "inerte"}, [2]string{"word/embeddings/objet.bin", "inerte"}, [2]string{"docMetadata/LabelInfo.xml", "<labels/>"}, [2]string{"word/glossary/document.xml", "<document/>"}, [2]string{"word/settings.xml", `<settings xmlns="` + wordNS + `" xmlns:r="` + strings.TrimSuffix(docRel, "/") + `"><attachedTemplate r:id="modele"/></settings>`}, [2]string{"word/_rels/settings.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="modele" Type="` + docRel + `attachedTemplate" TargetMode="External" Target="modele.dotx"/></Relationships>`})
	note := checkDocument(t, "ciel.docx", zipData(t, p))
	for _, part := range []string{"Police manquante", "ActiveX", "Liens externes", "À vérifier"} {
		if !strings.Contains(note, part) || strings.Contains(note, "PoliceAbsenteFictive") {
			t.Fatal(note)
		}
	}
}

func TestAuxiliaireWordSeulement(t *testing.T) {
	for _, name := range []string{"xl/workbook.xml", "ppt/presentation.xml", "mimetype"} {
		data := zipData(t, officeFixture([2]string{name, "<exemple/>"}))
		if _, err := Preflight("renomme.docx", data); err == nil {
			t.Fatal(name)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		pdf, err := exchange(ctx, target(t), data, nil)
		cancel()
		if len(pdf) != 0 || err == nil || !strings.Contains(err.Error(), "non confirmé par") {
			t.Fatal(name, err)
		}
	}
}

func TestPiedNumerote(t *testing.T) {
	p := wordParts("")
	ns := ` xmlns:w="` + wordNS + `"`
	p[2][1] = `<w:document` + ns + ` xmlns:r="` + strings.TrimSuffix(docRel, "/") + `"><w:body><w:p><w:r><w:t>Introduction</w:t></w:r></w:p><w:p><w:r><w:br w:type="page"/><w:t>Suite</w:t></w:r></w:p><w:sectPr><w:footerReference w:type="default" r:id="rel"/></w:sectPr></w:body></w:document>`
	data := zipData(t, append(p, [2]string{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relNS + `"><Relationship Id="rel" Type="` + docRel + `footer" Target="footer1.xml"/></Relationships>`}, [2]string{"word/footer1.xml", `<w:ftr` + ns + `><w:p><w:r><w:t>Feuillet </w:t></w:r><w:fldSimple w:instr="PAGE"><w:r><w:t>1</w:t></w:r></w:fldSimple></w:p></w:ftr>`}))
	i, e := Preflight("saison.docx", data)
	if e != nil {
		t.Fatal(e)
	}
	pdf, e := exchange(t.Context(), target(t), data, nil)
	if e != nil {
		t.Fatal(e)
	}
	if pdf[0] == fontWarning {
		pdf = pdf[1:]
	}
	got := pdfText(t, pdf)
	if e = i.validate(t.Context(), pdf); e != nil || strings.Join(strings.Fields(got), "") != "Feuillet1IntroductionFeuillet2Suite" {
		t.Fatal(e, got)
	}
	verifyFooters(t, pdf, "Feuillet 1", "Feuillet 2")
}
