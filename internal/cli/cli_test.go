package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"alchidocs/internal/run"
)

// call lance Main ; en mode sans surveillance, aucune fenêtre.
func call(t *testing.T, exeDir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	d := &fakeDisplay{}
	code = Main(args, exeDir, profile(exeDir), &out, &errOut, d)
	if len(d.calls) != 0 {
		t.Errorf("aucune fenêtre ne doit s'ouvrir : %q", d.calls)
	}
	return code, out.String(), errOut.String()
}

// profile rend le dossier des réglages personnels d'un essai, à côté de celui du
// programme : jamais le vrai profil.
func profile(exeDir string) string { return exeDir + " profil" }

// personal rend le contenu du fichier personnel, vide s'il manque.
func personal(exeDir string) string {
	data, _ := os.ReadFile(filepath.Join(profile(exeDir), "alchidocs.ini"))
	return string(data)
}

func put(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// photo pose une copie d'une image d'essai.
func photo(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "petit.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, data)
}

// dirs crée un dossier d'entrée avec les photos données.
func dirs(t *testing.T, names ...string) (root, in, out string) {
	t.Helper()
	root = t.TempDir()
	in, out = filepath.Join(root, "entree"), filepath.Join(root, "PDF")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		photo(t, filepath.Join(in, n))
	}
	return root, in, out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func decode(t *testing.T, stdout string) run.Result {
	t.Helper()
	var r run.Result
	d := json.NewDecoder(strings.NewReader(stdout))
	if err := d.Decode(&r); err != nil {
		t.Fatalf("JSON illisible : %v\n%s", err, stdout)
	}
	if d.More() {
		t.Fatalf("plus d'un document : %s", stdout)
	}
	return r
}

func TestMainNominal(t *testing.T) {
	root, in, out := dirs(t, "BL 778.jpg")
	code, stdout, stderr := call(t, root, "--in", in, "--out", out)
	want := "1 PDF créé dans « PDF » :\n  BL 778.pdf   (1 page)\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if !exists(filepath.Join(out, "BL 778.pdf")) {
		t.Error("PDF absent")
	}
}

func TestMainJSON(t *testing.T) {
	root, in, out := dirs(t, "BL 778.jpg")
	code, stdout, stderr := call(t, root, "--in", in, "--out", out, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	if r := decode(t, stdout); len(r.Made) != 1 {
		t.Errorf("Made = %+v", r.Made)
	}
	for _, want := range []string{`"skipped": []`, `"warnings": []`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%s absent de %s", want, stdout)
		}
	}
}

// En ASCII pur, le JSON se lit sous n'importe quelle page de codes.
func TestMainJSONAscii(t *testing.T) {
	const name = "Lettre n°12 – été 🚚"
	root, in, out := dirs(t, name+".jpg")
	_, stdout, _ := call(t, root, "--in", in, "--out", out, "--json")
	for _, c := range []byte(stdout) {
		if c >= 0x80 {
			t.Fatalf("octet non ASCII dans %q", stdout)
		}
	}
	r := decode(t, stdout)
	if len(r.Made) != 1 || r.Made[0].PDF != filepath.Join(out, name+".pdf") || r.Made[0].Sources[0] != filepath.Join(in, name+".jpg") {
		t.Errorf("Made = %+v", r.Made)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestMainJSONNonEcrit(t *testing.T) {
	root, in, out := dirs(t, "a.jpg")
	var stderr bytes.Buffer
	code := Main([]string{"--in", in, "--out", out, "--json"}, root, "", brokenWriter{}, &stderr, nil)
	if code != 2 || stderr.String() != "Le résultat n'a pas pu être écrit : broken pipe\n" {
		t.Errorf("code %d, stderr %q", code, stderr.String())
	}
}

func TestMainJSONVide(t *testing.T) {
	root, in, out := dirs(t)
	code, stdout, _ := call(t, root, "--in", in, "--out", out, "--json")
	if code != 0 || !strings.Contains(stdout, `"made": []`) {
		t.Errorf("code %d, stdout %s", code, stdout)
	}
}

func TestMainFichiersSansTiret(t *testing.T) {
	root, in, out := dirs(t, "a.jpg", "b.jpg", "c.jpg")
	code, stdout, stderr := call(t, root, filepath.Join(in, "a.jpg"), "--out="+out,
		"--in", filepath.Join(in, "b.jpg"), "--json", filepath.Join(in, "c.jpg"))
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	if r := decode(t, stdout); len(r.Made) != 3 {
		t.Errorf("Made = %+v", r.Made)
	}
}

func TestMainCodeUn(t *testing.T) {
	root, in, out := dirs(t, "bon.jpg")
	put(t, filepath.Join(in, "casse.jpg"), []byte("pas une image"))
	code, stdout, stderr := call(t, root, "--in", in, "--out", out)
	if code != 1 || !strings.Contains(stdout, "casse.jpg   (fichier illisible)") || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestMainCodeDeux(t *testing.T) {
	root, _, out := dirs(t)
	for _, extra := range [][]string{nil, {"--json"}} {
		args := append([]string{"--in", filepath.Join(root, "absent"), "--out", out}, extra...)
		code, stdout, stderr := call(t, root, args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "Fichier ou dossier introuvable : ") {
			t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	}
}

func TestMainEntreeOuSortieManquante(t *testing.T) {
	root, in, out := dirs(t)
	for want, args := range map[string][]string{
		"Indiquez les fichiers ou le dossier à convertir avec --in.\n": {"--out", out},
		"Indiquez le dossier de sortie avec --out.\n":                  {"--in", in},
	} {
		code, stdout, stderr := call(t, root, args...)
		if code != 2 || stdout != "" || stderr != want {
			t.Errorf("%v : code %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
}

func TestMainOptionInvalide(t *testing.T) {
	root, in, out := dirs(t, "a.jpg")
	for _, bad := range [][]string{
		{"--group", "peut-etre"},
		{"--quality", "haute"},
		{"--inconnue"},
		{"-x"},
		{"--done"},
		{"--done", "--json"},
		{"--done="},
		{"--json=oui"},
	} {
		args := append([]string{"--in", in, "--out", out}, bad...)
		code, stdout, stderr := call(t, root, args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, strings.SplitN(bad[0], "=", 2)[0]) {
			t.Errorf("%v : code %d, stdout %q, stderr %q", bad, code, stdout, stderr)
		}
	}
	if exists(out) {
		t.Error("rien ne devait être fait")
	}
}

func TestMainGroupNo(t *testing.T) {
	for group, want := range map[string]int{"yes": 1, "no": 2} {
		root, in, out := dirs(t, "NOTE 1.jpg", "NOTE 1 (2).jpg")
		_, stdout, _ := call(t, root, "--in", in, "--out", out, "--group", group, "--json")
		if r := decode(t, stdout); len(r.Made) != want {
			t.Errorf("--group %s : %+v", group, r.Made)
		}
	}
}

func TestMainDoneEtErrors(t *testing.T) {
	for _, avec := range []bool{true, false} {
		root, in, out := dirs(t, "bon.jpg")
		put(t, filepath.Join(in, "notes.docx"), []byte("x"))
		done, errs := filepath.Join(root, "Traités"), filepath.Join(root, "Erreurs")
		args := []string{"--in", in, "--out", out}
		if avec {
			args = append(args, "--done", done, "--errors", errs)
		}
		call(t, root, args...)
		if exists(filepath.Join(done, "bon.jpg")) != avec || exists(filepath.Join(in, "bon.jpg")) == avec {
			t.Errorf("avec=%v : bon.jpg mal rangé", avec)
		}
		if exists(filepath.Join(errs, "notes.docx")) != avec || exists(filepath.Join(in, "notes.docx")) == avec {
			t.Errorf("avec=%v : notes.docx mal rangé", avec)
		}
	}
}

// En ligne de commande, alchidocs.ini n'est pas lu : ses dossiers, son suivi et sa
// qualité n'ont aucun effet, qu'il soit à côté du programme ou dans le profil.
func TestMainIniSansEffet(t *testing.T) {
	exeDir, in, out := dirs(t)
	photo, err := os.ReadFile(filepath.Join("..", "..", "testdata", "photo.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(in, "a.jpg"), photo)
	put(t, filepath.Join(in, "notes.docx"), []byte("x"))
	code, _, stderr := call(t, exeDir, "--in", in, "--out", out)
	if code != 1 || stderr != "" {
		t.Fatalf("sans fichier : code %d, stderr %q", code, stderr)
	}
	light, err := os.ReadFile(filepath.Join(out, "a.pdf"))
	if err != nil {
		t.Fatal(err)
	}

	ini := []byte("entree = absent\nsortie = Autre\ntraites = Faits\nerreurs = Rates\nsuivi = ini.csv\nqualite = originale\n")
	put(t, filepath.Join(exeDir, "alchidocs.ini"), ini)
	put(t, filepath.Join(profile(exeDir), "alchidocs.ini"), ini)
	code, stdout, stderr := call(t, exeDir, "--in", in, "--out", out)
	if code != 1 || stderr != "" || strings.Contains(stdout, "Suivi") {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	wantFolder(t, in, "a.jpg", "notes.docx")
	wantFolder(t, exeDir, "PDF", "alchidocs.ini", "entree")
	again, _ := os.ReadFile(filepath.Join(out, "a (2).pdf"))
	if d := len(again) - len(light); d < -200 || d > 200 {
		t.Errorf("qualité : %d octets, attendu environ %d", len(again), len(light))
	}
}

// Le fichier ne donne pas les dossiers qui manquent.
func TestMainIniNeCompletePas(t *testing.T) {
	exeDir, in, out := dirs(t, "a.jpg")
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("entree = entree\nsortie = PDF\n"))
	code, _, stderr := call(t, exeDir, "--in", in)
	if code != 2 || stderr != "Indiquez le dossier de sortie avec --out.\n" {
		t.Errorf("sans --out : code %d, stderr %q", code, stderr)
	}
	code, _, stderr = call(t, exeDir, "--out", out)
	if code != 2 || stderr != "Indiquez les fichiers ou le dossier à convertir avec --in.\n" {
		t.Errorf("sans --in : code %d, stderr %q", code, stderr)
	}
}

// Faux ou énorme, il ne gêne plus la ligne de commande ; au double-clic, un message.
func TestMainIniFauxOuEnorme(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, path string){
		"faux": func(t *testing.T, path string) { put(t, path, []byte("n'importe quoi\n")) },
		"énorme": func(t *testing.T, path string) {
			put(t, path, nil)
			if err := os.Truncate(path, 64<<20); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			exeDir, in, out := dirs(t, "a.jpg")
			prepare(t, filepath.Join(exeDir, "alchidocs.ini"))
			if code, _, stderr := call(t, exeDir, "--in", in, "--out", out); code != 0 || stderr != "" || !exists(filepath.Join(out, "a.pdf")) {
				t.Errorf("code %d, stderr %q", code, stderr)
			}
			if s := double(t, exeDir, true); s.code != 2 || s.kind != Error || !strings.HasPrefix(s.message, "alchidocs.ini") {
				t.Errorf("double-clic : code %d, message %q", s.code, s.message)
			}
		})
	}
}

func TestMainVersion(t *testing.T) {
	code, stdout, stderr := call(t, t.TempDir(), "--version")
	if code != 0 || stdout != "alchidocs dev\n" || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestMainAide(t *testing.T) {
	code, stdout, stderr := call(t, t.TempDir(), "--help")
	if code != 0 || !strings.Contains(stdout, "--out") || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// answer joue la personne devant la fenêtre de lancement. check est celui que
// reçoit la vraie fenêtre.
type answer func(form Form, check func(Form) (string, bool)) (chosen Form, proceed bool, err error)

// fakeDisplay note les appels dans l'ordre, sans ouvrir de fenêtre.
type fakeDisplay struct {
	answer  answer
	calls   []string // « form », « 1/2 », « close », « show »
	form    Form     // ce que montre la fenêtre à l'ouverture
	line    string
	allowed bool
	message string // message final
	kind    Kind
}

func (d *fakeDisplay) ShowForm(initial Form, check func(Form) (string, bool)) (Form, bool, error) {
	d.calls = append(d.calls, "form")
	d.form = initial
	d.line, d.allowed = check(initial)
	return d.answer(initial, check)
}

func (d *fakeDisplay) Progress(done, total int) {
	d.calls = append(d.calls, fmt.Sprintf("%d/%d", done, total))
}

func (d *fakeDisplay) CloseProgress() { d.calls = append(d.calls, "close") }

func (d *fakeDisplay) Show(message string, kind Kind) {
	d.calls = append(d.calls, "show")
	d.message, d.kind = message, kind
}

// session est un lancement en mode double-clic.
type session struct {
	fakeDisplay
	code int
}

// double clique sur « Convertir », avec ou sans regroupement.
func double(t *testing.T, exeDir string, group bool, args ...string) *session {
	t.Helper()
	return answered(t, exeDir, convert(group, nil), args...)
}

// convert change les dossiers, puis clique sur « Convertir » s'il est permis.
func convert(group bool, change func(*Form)) answer {
	return func(f Form, check func(Form) (string, bool)) (Form, bool, error) {
		if change != nil {
			change(&f)
		}
		f.Group = group
		_, ok := check(f)
		return f, ok, nil
	}
}

// closeForm clique sur « Fermer », après avoir changé tous les dossiers.
func closeForm(f Form, _ func(Form) (string, bool)) (Form, bool, error) {
	f.In, f.Out, f.Done, f.Errors = "a", "b", "c", "d"
	return f, false, nil
}

// answered fait de même avec une réponse quelconque.
func answered(t *testing.T, exeDir string, answer answer, args ...string) *session {
	t.Helper()
	s := &session{fakeDisplay: fakeDisplay{answer: answer}}
	var out, errOut bytes.Buffer
	s.code = Main(args, exeDir, profile(exeDir), &out, &errOut, &s.fakeDisplay)
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Errorf("tout doit passer par les fenêtres : stdout %q, stderr %q", out.String(), errOut.String())
	}
	return s
}

// check vérifie une conversion de total fichiers : la fenêtre de lancement, l'avancement, sa
// fermeture, puis le bilan.
func (s *session) check(t *testing.T, code, total int, kind Kind, message string) {
	t.Helper()
	want := []string{"form"}
	for done := range total + 1 {
		want = append(want, fmt.Sprintf("%d/%d", done, total))
	}
	s.checkCalls(t, code, kind, message, append(want, "close", "show")...)
}

func (s *session) checkCalls(t *testing.T, code int, kind Kind, message string, calls ...string) {
	t.Helper()
	if s.code != code || !slices.Equal(s.calls, calls) {
		t.Errorf("code %d, appels %q ; attendu %d, %q", s.code, s.calls, code, calls)
	}
	if s.kind != kind || s.message != message {
		t.Errorf("message %d %q, attendu %d %q", s.kind, s.message, kind, message)
	}
}

// exeFolder pose les photos données dans le dossier de l'exécutable.
func exeFolder(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		photo(t, filepath.Join(dir, n))
	}
	return dir
}

func TestDoubleClicOui(t *testing.T) {
	exeDir := exeFolder(t, "NOTE 1.jpg", "NOTE 1 (2).jpg")
	double(t, exeDir, true).check(t, 0, 2, Info,
		"1 PDF créé dans « PDF » :\n  NOTE 1.pdf   (2 pages : NOTE 1.jpg, NOTE 1 (2).jpg)")
	if !exists(filepath.Join(exeDir, "PDF", "NOTE 1.pdf")) {
		t.Error("PDF absent")
	}
	for _, n := range []string{"NOTE 1.jpg", "NOTE 1 (2).jpg"} {
		if !exists(filepath.Join(exeDir, "Traités", n)) || exists(filepath.Join(exeDir, n)) {
			t.Errorf("%s pas rangé dans Traités", n)
		}
	}
}

func TestDoubleClicNon(t *testing.T) {
	exeDir := exeFolder(t, "NOTE 1.jpg", "NOTE 1 (2).jpg")
	s := double(t, exeDir, false)
	s.check(t, 0, 2, Info, s.message)
	for _, want := range []string{"2 PDF créés", "NOTE 1.pdf   (1 page)", "NOTE 1 (2).pdf   (1 page)"} {
		if !strings.Contains(s.message, want) {
			t.Errorf("%q absent de %q", want, s.message)
		}
	}
	for _, n := range []string{"NOTE 1.pdf", "NOTE 1 (2).pdf"} {
		if !exists(filepath.Join(exeDir, "PDF", n)) {
			t.Errorf("%s absent", n)
		}
	}
}

func TestDoubleClicCodeUn(t *testing.T) {
	exeDir := exeFolder(t, "bon.jpg")
	put(t, filepath.Join(exeDir, "notes.docx"), []byte("x"))
	s := double(t, exeDir, true)
	s.check(t, 1, 2, Warning, s.message)
	if !strings.Contains(s.message, "notes.docx   (format non pris en charge)") ||
		!exists(filepath.Join(exeDir, "Erreurs", "notes.docx")) {
		t.Errorf("bilan %q", s.message)
	}
}

func TestDoubleClicAvecIni(t *testing.T) {
	exeDir, in, _ := dirs(t, "a.jpg")
	put(t, filepath.Join(exeDir, "alchidocs.ini"),
		[]byte("entree = entree\nsortie = Sorties\ntraites = Faits\nerreurs = Rates\n"))
	put(t, filepath.Join(in, "notes.docx"), []byte("x"))
	photo(t, filepath.Join(exeDir, "hors.jpg"))
	s := double(t, exeDir, true)
	s.check(t, 1, 2, Warning, s.message)
	for _, want := range []string{"Sorties/a.pdf", "Faits/a.jpg", "Rates/notes.docx", "hors.jpg"} {
		if !exists(filepath.Join(exeDir, filepath.FromSlash(want))) {
			t.Errorf("%s absent", want)
		}
	}
	if !strings.Contains(s.message, "« Sorties »") {
		t.Errorf("bilan %q", s.message)
	}
}

func TestGlisserDeposer(t *testing.T) {
	exeDir := exeFolder(t, "reste.jpg")
	_, in, _ := dirs(t, "a.jpg", "b.jpg", "autre.jpg")
	s := double(t, exeDir, true, filepath.Join(in, "a.jpg"), filepath.Join(in, "b.jpg"))
	s.check(t, 0, 2, Info, s.message)
	for _, n := range []string{"a", "b"} {
		if !exists(filepath.Join(exeDir, "PDF", n+".pdf")) || !exists(filepath.Join(exeDir, "Traités", n+".jpg")) {
			t.Errorf("%s pas converti", n)
		}
	}
	if !exists(filepath.Join(in, "autre.jpg")) || !exists(filepath.Join(exeDir, "reste.jpg")) {
		t.Error("seuls les fichiers déposés devaient être traités")
	}
}

// Réglages illisibles : le message s'affiche, sans fenêtre de lancement.
func TestDoubleClicErreur(t *testing.T) {
	exeDir := exeFolder(t, "a.jpg")
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("sorti = x\n"))
	double(t, exeDir, true).checkCalls(t, 2, Error, "alchidocs.ini, ligne 1 : clé inconnue « sorti ».", "show")
	wantFolder(t, exeDir, "a.jpg", "alchidocs.ini")
	if data, _ := os.ReadFile(filepath.Join(exeDir, "alchidocs.ini")); string(data) != "sorti = x\n" {
		t.Errorf("réglages modifiés : %q", data)
	}
}

// wantFolder vérifie les noms contenus dans un dossier (triés).
func wantFolder(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("le dossier contient %q, attendu %q", got, want)
	}
}

// La fenêtre montre les dossiers des réglages, en chemins complets.
func TestFormulaireDossiers(t *testing.T) {
	exeDir := exeFolder(t, "a.jpg")
	at := func(name string) string { return filepath.Join(exeDir, name) }
	want := Form{In: exeDir, Out: at("PDF"), Done: at("Traités"), Errors: at("Erreurs"), Group: true}
	if s := answered(t, exeDir, closeForm); s.form != want {
		t.Errorf("sans réglages : %+v, attendu %+v", s.form, want)
	}

	outside := t.TempDir()
	put(t, at("alchidocs.ini"), []byte("entree = "+outside+"\nsortie = Mes PDF\n"))
	want.In, want.Out = outside, at("Mes PDF")
	if s := answered(t, exeDir, closeForm); s.form != want {
		t.Errorf("avec réglages : %+v, attendu %+v", s.form, want)
	}
}

// Ce qui est déposé remplace le dossier d'entrée, sans pouvoir être changé.
func TestFormulaireDepose(t *testing.T) {
	exeDir := t.TempDir()
	_, in, _ := dirs(t, "a.jpg", "b.jpg")
	a, b := filepath.Join(in, "a.jpg"), filepath.Join(in, "b.jpg")
	for _, c := range []struct {
		want string
		args []string
	}{
		{"1 fichier déposé", []string{a}},
		{"2 fichiers déposés", []string{a, b}},
		{in, []string{in}}, // un dossier : son chemin
		{"2 éléments déposés", []string{a, in}},
	} {
		if s := answered(t, exeDir, closeForm, c.args...); s.form.In != c.want || !s.form.Dropped {
			t.Errorf("%q : %+v, attendu %q", c.args, s.form, c.want)
		}
	}
}

// La ligne sous les dossiers, et le droit de cliquer sur « Convertir ».
func TestFormulaireLigne(t *testing.T) {
	root := t.TempDir()
	exeDir, in, empty := filepath.Join(root, "exe"), filepath.Join(root, "NOTE à traiter"), filepath.Join(root, "vide")
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("erreurs = À revoir\n"))
	put(t, filepath.Join(empty, "README.md"), []byte("x")) // ignoré : non compté
	a, b, docx, msg := filepath.Join(in, "a.jpg"), filepath.Join(in, "b.jpg"), filepath.Join(in, "c.docx"), filepath.Join(in, "d.msg")
	photo(t, a)
	photo(t, b)

	check := func(want string, allowed bool, args ...string) {
		t.Helper()
		if strings.Contains(want, "à convertir") {
			want += " Les PDF reçus restent en place."
		}
		if s := answered(t, exeDir, closeForm, args...); s.line != want || s.allowed != allowed {
			t.Errorf("%q, %v ; attendu %q, %v", s.line, s.allowed, want, allowed)
		}
	}
	check("2 fichiers à convertir.", true, in)
	check("1 fichier à convertir.", true, a)
	put(t, docx, []byte("x"))
	check("2 fichiers à convertir. 1 autre fichier ira dans « À revoir ».", true, in)
	put(t, msg, []byte("x"))
	check("1 fichier à convertir. 2 autres fichiers iront dans « À revoir ».", true, a, docx, msg)
	check("Aucun fichier à convertir. 2 autres fichiers iront dans « À revoir ».", true, docx, msg)
	check("Aucun fichier à convertir. 1 autre fichier ira dans « À revoir ».", true, docx)
	check("Aucun fichier à convertir dans « exe ».", false)
	check("Aucun fichier à convertir dans « vide ».", false, empty)
	check("Aucun fichier à convertir.", false, filepath.Join(empty, "README.md"))
	absent := filepath.Join(root, "absent.jpg")
	check("Fichier ou dossier introuvable : "+absent, false, absent)

	// Le dossier d'entrée des réglages n'existe plus : la fenêtre permet d'en
	// choisir un autre.
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("entree = absent\n"))
	check("Fichier ou dossier introuvable : "+filepath.Join(exeDir, "absent"), false)
	wantFolder(t, exeDir, "alchidocs.ini")
}

// La ligne suit les dossiers choisis, avec les refus du moteur.
func TestFormulaireLigneApresChangement(t *testing.T) {
	exeDir := exeFolder(t, "a.jpg")
	_, other, _ := dirs(t, "b.jpg", "c.jpg", "d.jpg")
	answered(t, exeDir, func(f Form, check func(Form) (string, bool)) (Form, bool, error) {
		expect := func(want string, allowed bool) {
			t.Helper()
			if strings.Contains(want, "à convertir") {
				want += " Les PDF reçus restent en place."
			}
			if line, ok := check(f); line != want || ok != allowed {
				t.Errorf("%q, %v ; attendu %q, %v", line, ok, want, allowed)
			}
		}
		expect("1 fichier à convertir.", true)
		f.In = other
		expect("3 fichiers à convertir.", true)
		f.Out = other
		expect("Le dossier de sortie doit être différent du dossier d'entrée.", false)
		f.Out = f.Done
		expect("Le dossier de sortie doit être différent du dossier « Traités ».", false)
		return f, false, nil
	})
}

// À la racine d'un lecteur, le dossier n'a pas de nom : le lecteur est montré.
func TestLigneRacine(t *testing.T) {
	root := filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
	want := "Aucun fichier à convertir. 2 autres fichiers iront dans « " + root + " »."
	if got := countLine("", root, 0, 2); got != want {
		t.Errorf("%q, attendu %q", got, want)
	}
	if got, want := countLine(root, "Erreurs", 0, 0), "Aucun fichier à convertir dans « "+root+" »."; got != want {
		t.Errorf("%q, attendu %q", got, want)
	}
}

// Rien à convertir mais d'autres fichiers : « Convertir » les range.
func TestDoubleClicAutresFichiersSeulement(t *testing.T) {
	exeDir, in := t.TempDir(), t.TempDir()
	put(t, filepath.Join(in, "c.docx"), []byte("x"))
	put(t, filepath.Join(in, "d.msg"), []byte("x"))
	double(t, exeDir, false, in).check(t, 1, 2, Warning,
		"2 fichiers laissés de côté :\n  c.docx   (format non pris en charge)\n  d.msg   (format non pris en charge)")
	wantFolder(t, filepath.Join(exeDir, "Erreurs"), "c.docx", "d.msg")
}

// « Convertir » enregistre les dossiers, puis convertit avec eux.
func TestDoubleClicDossiersChoisis(t *testing.T) {
	exeDir := exeFolder(t, "reste.jpg")
	ini := filepath.Join(exeDir, "alchidocs.ini")
	const given = "# à garder\nqualite = originale\nsortie = PDF\n"
	put(t, ini, []byte(given))
	root, in, _ := dirs(t, "NOTE 1.jpg", "NOTE 1 (2).jpg")
	put(t, filepath.Join(in, "notes.docx"), []byte("x"))
	out, rates := filepath.Join(root, "Mes PDF"), filepath.Join(root, "Ratés")

	s := answered(t, exeDir, convert(true, func(f *Form) {
		f.In, f.Out, f.Done, f.Errors = in, out, filepath.Join(exeDir, "Rangés", "Faits"), rates
	}))
	s.check(t, 1, 3, Warning, s.message)
	if !strings.Contains(s.message, "1 PDF créé dans « Mes PDF »") {
		t.Errorf("bilan %q", s.message)
	}
	wantFolder(t, in)
	wantFolder(t, out, "NOTE 1.pdf")
	wantFolder(t, rates, "notes.docx")
	wantFolder(t, filepath.Join(exeDir, "Rangés", "Faits"), "NOTE 1 (2).jpg", "NOTE 1.jpg")
	wantFolder(t, exeDir, "Rangés", "alchidocs.ini", "reste.jpg")

	want := "entree = " + in + "\r\nsortie = " + out +
		"\r\ntraites = " + filepath.Join("Rangés", "Faits") + "\r\nerreurs = " + rates + "\r\n"
	if got := personal(exeDir); got != want {
		t.Errorf("réglages %q, attendu %q", got, want)
	}
	wantFolder(t, profile(exeDir), "alchidocs.ini")
	if data, _ := os.ReadFile(ini); string(data) != given {
		t.Errorf("fichier du programme modifié : %q", data)
	}
	// Le double-clic suivant les montre à nouveau.
	if again := answered(t, exeDir, closeForm); again.form.In != in || again.form.Out != out || again.form.Errors != rates || !again.form.Group {
		t.Errorf("fenêtre suivante : %+v", again.form)
	}
}

// Ce qui est déposé n'est jamais écrit dans les réglages ; les autres dossiers le sont.
func TestDoubleClicDeposeNonEnregistre(t *testing.T) {
	for name, arg := range map[string]string{"fichier": "a.jpg", "dossier": "."} {
		t.Run(name, func(t *testing.T) {
			exeDir := t.TempDir()
			put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("entree = À faire\n"))
			_, in, _ := dirs(t, "a.jpg")
			s := answered(t, exeDir, convert(true, func(f *Form) { f.Out = filepath.Join(exeDir, "Sortie") }), filepath.Join(in, arg))
			s.check(t, 0, 1, Info, "1 PDF créé dans « Sortie » :\n  a.pdf   (1 page)")
			if got := personal(exeDir); got != "sortie = Sortie\r\n" {
				t.Errorf("réglages %q", got)
			}
		})
	}
}

// Des dossiers inchangés : rien n'est écrit ni créé, ni dans le profil, ni à côté du
// programme.
func TestDoubleClicSansChangement(t *testing.T) {
	exeDir := t.TempDir()
	_, in, _ := dirs(t, "a.jpg")
	s := answered(t, exeDir, convert(true, func(*Form) {}), filepath.Join(in, "a.jpg"))
	s.check(t, 0, 1, Info, "1 PDF créé dans « PDF » :\n  a.pdf   (1 page)")
	if exists(profile(exeDir)) {
		t.Error("le dossier du profil a été créé")
	}
	wantFolder(t, exeDir, "Erreurs", "PDF", "Traités")
}

// Qualité et suivi donnés à côté du programme s'appliquent, même quand la personne a
// ses propres dossiers, et la fenêtre montre le suivi.
func TestDoubleClicReglagesDuProgramme(t *testing.T) {
	exeDir := exeFolder(t, "a.jpg")
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("sortie = Commun\nqualite = originale\nsuivi = Suivi/s.csv\n"))
	put(t, filepath.Join(profile(exeDir), "alchidocs.ini"), []byte("sortie = Perso\n"))
	s := double(t, exeDir, true)
	report := filepath.Join(exeDir, "Suivi", "s.csv")
	if s.form.Report != report || s.form.Out != filepath.Join(exeDir, "Perso") || lines(report) != 2 {
		t.Errorf("fenêtre %+v, %d lignes de suivi", s.form, lines(report))
	}
	if !exists(filepath.Join(exeDir, "Perso", "a.pdf")) || exists(filepath.Join(exeDir, "Commun")) {
		t.Error("le fichier personnel devait l'emporter")
	}
}

// Le dossier du programme est en lecture seule : les réglages sont retenus quand même.
func TestDoubleClicProgrammeEnLectureSeule(t *testing.T) {
	exeDir := t.TempDir()
	ini := filepath.Join(exeDir, "alchidocs.ini")
	put(t, ini, []byte("sortie = PDF\n"))
	for _, path := range []string{ini, exeDir} {
		if err := os.Chmod(path, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(path, 0o755) })
	}
	root, in, out := dirs(t, "a.jpg")
	s := answered(t, exeDir, convert(true, func(f *Form) {
		f.In, f.Out, f.Done, f.Errors = in, out, filepath.Join(root, "Faits"), filepath.Join(root, "Rates")
	}))
	s.check(t, 0, 1, Info, "1 PDF créé dans « PDF » :\n  a.pdf   (1 page)")
	if again := answered(t, exeDir, closeForm); again.form.In != in || again.form.Out != out {
		t.Errorf("fenêtre suivante : %+v", again.form)
	}
	wantFolder(t, exeDir, "alchidocs.ini")
}

// Réglages non enregistrés : la conversion a lieu quand même, le bilan le dit
// d'abord, le code n'en dépend pas.
func TestDoubleClicEnregistrementImpossible(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("ailleurs, ce profil ne se lit pas non plus")
	}
	exeDir := exeFolder(t, "a.jpg")
	put(t, profile(exeDir), []byte("un fichier à la place du dossier"))

	s := answered(t, exeDir, convert(true, func(f *Form) { f.Out = filepath.Join(exeDir, "Sortie") }))
	s.check(t, 0, 1, Info, "Attention : les dossiers choisis n'ont pas pu être enregistrés.\n"+
		"1 PDF créé dans « Sortie » :\n  a.pdf   (1 page)")
	if !exists(filepath.Join(exeDir, "Sortie", "a.pdf")) {
		t.Error("PDF absent")
	}
	wantFolder(t, exeDir, "Erreurs", "Sortie", "Traités")
}

// « Fermer » ne montre plus rien ; une fenêtre refusée donne une erreur. Dans les
// deux cas, rien n'est touché, créé ni enregistré.
func TestDoubleClicFermer(t *testing.T) {
	refused := func(f Form, _ func(Form) (string, bool)) (Form, bool, error) {
		return f, false, errors.New("pas de fenêtre")
	}
	for name, c := range map[string]struct {
		answer  answer
		code    int
		kind    Kind
		message string
		calls   []string
	}{
		"fermé": {closeForm, 0, Info, "", []string{"form"}},
		"sans fenêtre": {refused, 2, Error,
			"La fenêtre n'a pas pu être affichée : rien n'a été fait.", []string{"form", "show"}},
	} {
		t.Run(name, func(t *testing.T) {
			exeDir := exeFolder(t, "a.jpg")
			put(t, filepath.Join(exeDir, "notes.docx"), []byte("texte"))
			before, _ := os.ReadFile(filepath.Join(exeDir, "a.jpg"))

			answered(t, exeDir, c.answer).checkCalls(t, c.code, c.kind, c.message, c.calls...)

			wantFolder(t, exeDir, "a.jpg", "notes.docx")
			after, _ := os.ReadFile(filepath.Join(exeDir, "a.jpg"))
			notes, _ := os.ReadFile(filepath.Join(exeDir, "notes.docx"))
			if !bytes.Equal(before, after) || string(notes) != "texte" {
				t.Error("un fichier a été modifié")
			}
		})
	}
}

// Une erreur de programmation ferme l'avancement et s'affiche.
func TestDoubleClicPanique(t *testing.T) {
	answered(t, exeFolder(t, "a.jpg"), func(Form, func(Form) (string, bool)) (Form, bool, error) { panic("boum") }).checkCalls(t, 2, Error,
		"Erreur inattendue : boum. Aucun fichier n'a été supprimé. Des originaux ont pu être rangés dans « Traités » ou « Erreurs ».", "form", "close", "show")
}

// Un refus découvert après « Convertir » : pas d'avancement, une erreur.
func TestDoubleClicErreurApresConvertir(t *testing.T) {
	exeDir := exeFolder(t, "a.jpg")
	s := answered(t, exeDir, func(f Form, _ func(Form) (string, bool)) (Form, bool, error) {
		put(t, filepath.Join(exeDir, "PDF"), []byte("x")) // un fichier à la place du dossier
		return f, true, nil
	})
	s.checkCalls(t, 2, Error, "Impossible de créer le dossier : "+filepath.Join(exeDir, "PDF"), "form", "close", "show")
}

// madeAndSkipped fabrique un résultat ; les noms vont de 1 à n.
func madeAndSkipped(made, skipped, warnings int) run.Result {
	var r run.Result
	for i := range made {
		r.Made = append(r.Made, run.Made{PDF: fmt.Sprintf("p%d.pdf", i+1), Pages: 1, Sources: []string{"x.jpg"}})
	}
	for i := range skipped {
		r.Skipped = append(r.Skipped, run.Skipped{File: fmt.Sprintf("n%d.docx", i+1), Reason: "raison"})
	}
	for i := range warnings {
		r.Warnings = append(r.Warnings, fmt.Sprintf("avertissement %d.", i+1))
	}
	return r
}

// skippedLines rend les lignes attendues pour les n premiers fichiers.
func skippedLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "\n  n%d.docx   (raison)", i+1)
	}
	return b.String()
}

func TestSummary(t *testing.T) {
	const look = " Regardez le dossier « Erreurs » et le dossier de départ."
	for name, c := range map[string]struct {
		res  run.Result
		want string // vide : le bilan entier
	}{
		"court":     {madeAndSkipped(2, 3, 1), ""},
		"25 lignes": {madeAndSkipped(24, 0, 0), ""},
		"26 lignes": {madeAndSkipped(25, 0, 0), "25 PDF créés dans « PDF »."},
		"beaucoup de PDF": {madeAndSkipped(40, 3, 0),
			"40 PDF créés dans « PDF ».\n3 fichiers laissés de côté :" + skippedLines(3)},
		"avertissements": {madeAndSkipped(40, 1, 2),
			"40 PDF créés dans « PDF ».\nAttention : avertissement 1.\nAttention : avertissement 2.\n1 fichier laissé de côté :" + skippedLines(1)},
		"beaucoup de côté": {madeAndSkipped(0, 80, 0),
			"80 fichiers laissés de côté :" + skippedLines(23) + "\n… et 57 autres fichiers laissés de côté." + look},
		"tout": {madeAndSkipped(1, 80, 2),
			"1 PDF créé dans « PDF ».\nAttention : avertissement 1.\nAttention : avertissement 2.\n80 fichiers laissés de côté :" +
				skippedLines(20) + "\n… et 60 autres fichiers laissés de côté." + look},
		"juste assez de place": {madeAndSkipped(30, 23, 0),
			"30 PDF créés dans « PDF ».\n23 fichiers laissés de côté :" + skippedLines(23)},
	} {
		want := c.want
		if want == "" {
			want = strings.TrimSuffix(run.Bilan(c.res, "PDF"), "\n")
		}
		got := summary(c.res, "PDF", "Erreurs")
		if got != want {
			t.Errorf("%s : %q, attendu %q", name, got, want)
		}
		if n := len(strings.Split(got, "\n")); n > 25 {
			t.Errorf("%s : %d lignes", name, n)
		}
	}
}

// Des dossiers à la racine d'un lecteur, dans le bilan raccourci.
func TestSummaryRacine(t *testing.T) {
	root := filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
	got := summary(madeAndSkipped(30, 80, 0), root, root)
	if !strings.HasPrefix(got, "30 PDF créés dans « "+root+" ».\n") || !strings.HasSuffix(got, " Regardez le dossier « "+root+" » et le dossier de départ.") {
		t.Errorf("%q", got)
	}
}

// warningLines rend les lignes attendues pour les n premiers avertissements.
func warningLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "\nAttention : avertissement %d.", i+1)
	}
	return b.String()
}

// Quel que soit le résultat, le bouton OK reste à l'écran.
func TestSummaryBeaucoupDAvertissements(t *testing.T) {
	const tracking = "\nSuivi ajouté dans « suivi.csv »."
	many := madeAndSkipped(40, 80, 40)
	tracked := madeAndSkipped(40, 80, 40)
	tracked.ReportWritten = filepath.Join("Suivi", "suivi.csv")
	trackedOnly := madeAndSkipped(30, 0, 0)
	trackedOnly.ReportWritten = tracked.ReportWritten
	head := "40 PDF créés dans « PDF »." + warningLines(8) + "\n… et 32 autres avertissements.\n80 fichiers laissés de côté :"

	for name, c := range map[string]struct {
		res             run.Result
		errorsDir, want string
	}{
		"beaucoup de tout": {many, "Erreurs", head + skippedLines(13) +
			"\n… et 67 autres fichiers laissés de côté. Regardez le dossier « Erreurs » et le dossier de départ."},
		"avec suivi, sans dossier Erreurs": {tracked, "", head + skippedLines(12) +
			"\n… et 68 autres fichiers laissés de côté. Regardez le dossier de départ." + tracking},
		"suivi seul":       {trackedOnly, "Erreurs", "30 PDF créés dans « PDF »." + tracking},
		"8 avertissements": {madeAndSkipped(20, 0, 8), "Erreurs", "20 PDF créés dans « PDF »." + warningLines(8)},
		"9 avertissements": {madeAndSkipped(20, 0, 9), "Erreurs", "20 PDF créés dans « PDF »." + warningLines(8) +
			"\n… et 1 autre avertissement."},
	} {
		got := summary(c.res, "PDF", c.errorsDir)
		if got != c.want {
			t.Errorf("%s : %q, attendu %q", name, got, c.want)
		}
		if n := len(strings.Split(got, "\n")); n > 25 {
			t.Errorf("%s : %d lignes", name, n)
		}
	}
}

// Un dossier de documents Word : la fenêtre reste à la taille de l'écran.
func TestDoubleClicLongBilan(t *testing.T) {
	exeDir := t.TempDir()
	for i := range 30 {
		put(t, filepath.Join(exeDir, fmt.Sprintf("n%02d.docx", i)), []byte("x"))
	}
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("erreurs = À revoir\n"))
	s := double(t, exeDir, false)
	s.check(t, 1, 30, Warning, s.message)
	l := strings.Split(s.message, "\n")
	if len(l) != 25 || l[0] != "30 fichiers laissés de côté :" ||
		l[24] != "… et 7 autres fichiers laissés de côté. Regardez le dossier « À revoir » et le dossier de départ." {
		t.Errorf("bilan %q", s.message)
	}
}

func TestModeOf(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "-photo.jpg", []byte("x"))
	put(t, "– photo.jpg", []byte("x"))
	for _, c := range []struct {
		want Mode
		args []string
	}{
		{DoubleClick, nil},
		{DoubleClick, []string{"a.jpg", "mcp"}},
		{DoubleClick, []string{"-photo.jpg"}}, // un vrai fichier
		{DoubleClick, []string{"– photo.jpg"}},
		{CommandLine, []string{"–in", "x", "–out", "y"}}, // tirets longs, recopiés d'un courriel
		{CommandLine, []string{"—watch"}},
		{CommandLine, []string{"-h"}},
		{CommandLine, []string{"-watch", "-in", "x"}},
		{CommandLine, []string{"a.jpg", "-"}},
		{CommandLine, []string{"--help"}},
		{CommandLine, []string{"a.jpg", "--out", "PDF"}},
		{MCP, []string{"mcp"}},
		{MCP, []string{"mcp", "--json"}},
	} {
		if got := ModeOf(c.args); got != c.want {
			t.Errorf("%q : %d, attendu %d", c.args, got, c.want)
		}
	}
}

// Un tiret oublié, ou deux remplacés par un tiret long dans un courriel : une erreur d'usage, jamais une fenêtre que personne ne fermerait sur
// un serveur.
func TestOptionAUnTiret(t *testing.T) {
	for option, args := range map[string][]string{
		"-watch": {"-watch", "x"},
		"-in":    {"-in=x", "-out", "y"},
		"-h":     {"-h"},
		"–in":    {"–in=x", "–out", "y"},
		"—watch": {"—watch", "—in", "x"},
		"—-in":   {"—-in", "x"},
		"–out":   {"--in", "x", "–out", "y"},
	} {
		code, stdout, stderr := call(t, t.TempDir(), args...)
		if want := "Option inconnue : " + option + "\n"; code != 2 || stdout != "" || stderr != want {
			t.Errorf("%q : code %d, sortie %q, erreur %q", args, code, stdout, stderr)
		}
	}
	// Un fichier dont le nom commence ainsi se donne toujours sans --in.
	dir := t.TempDir()
	photo(t, filepath.Join(dir, "– a.jpg"))
	t.Chdir(dir)
	if code, _, stderr := call(t, t.TempDir(), "– a.jpg", "--out", "PDF"); code != 0 || !exists(filepath.Join("PDF", "– a.pdf")) {
		t.Errorf("code %d, erreur %q", code, stderr)
	}
}

// Les fichiers livrés avec le programme restent à côté de lui.
func TestDoubleClicFichiersLivres(t *testing.T) {
	exeDir := exeFolder(t, "a.jpg")
	shipped := []string{"README.md", "LICENSE", "LICENCES-TIERCES.md", "alchidocs.exemple.ini", "alchidocs.exe.sha256",
		"alchidocs-linux-amd64", "alchidocs-linux-amd64.sha256"}
	for _, n := range shipped {
		put(t, filepath.Join(exeDir, n), []byte("x"))
	}
	s := double(t, exeDir, true)
	s.check(t, 0, 1, Info, s.message)
	for _, n := range shipped {
		if !exists(filepath.Join(exeDir, n)) {
			t.Errorf("%s a été déplacé", n)
		}
	}
}

// Sans fenêtres : ni regroupement ni plantage, et tout s'écrit sur stdout.
func TestDoubleClicSansFenetre(t *testing.T) {
	exeDir := exeFolder(t, "NOTE 1.jpg", "NOTE 1 (2).jpg")
	for _, want := range []struct {
		code   int
		stdout string
	}{
		{0, "Conversion en cours…\n2 PDF créés dans « PDF » :\n  NOTE 1.pdf   (1 page)\n  NOTE 1 (2).pdf   (1 page)\n"},
		{0, "Aucun fichier à convertir.\n"},
		{2, "alchidocs.ini, ligne 1 : clé inconnue « sorti ».\n"},
	} {
		var out, errOut bytes.Buffer
		code := Main(nil, exeDir, profile(exeDir), &out, &errOut, nil)
		if code != want.code || out.String() != want.stdout || errOut.Len() != 0 {
			t.Errorf("code %d, stdout %q, stderr %q, attendu %+v", code, out.String(), errOut.String(), want)
		}
		if want.stdout == "Aucun fichier à convertir.\n" {
			if exists(filepath.Join(exeDir, "alchidocs.ini")) || exists(profile(exeDir)) {
				t.Error("les réglages ne devaient pas être enregistrés")
			}
			put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("sorti = x\n"))
		}
	}
}

// fakeMCP remplace le serveur MCP et note les versions et les dossiers reçus.
func fakeMCP(t *testing.T, err error) *[][]string {
	t.Helper()
	var calls [][]string
	old := serveMCP
	serveMCP = func(_ context.Context, version string, roots []string) error {
		calls = append(calls, append([]string{version}, roots...))
		return err
	}
	t.Cleanup(func() { serveMCP = old })
	return &calls
}

func TestMainMCP(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, c := range []struct{ args, want []string }{
		{[]string{"mcp", "--root", a, "--root=" + b}, []string{Version, a, b}},
	} {
		calls := fakeMCP(t, nil)
		code, stdout, stderr := call(t, t.TempDir(), c.args...)
		if code != 0 || stdout != "" || stderr != "" || len(*calls) != 1 || !slices.Equal((*calls)[0], c.want) {
			t.Errorf("%q : code %d, stdout %q, stderr %q, appels %q", c.args, code, stdout, stderr, *calls)
		}
	}
}

func TestMainMCPErreur(t *testing.T) {
	fakeMCP(t, errors.New("tuyau cassé"))
	code, stdout, stderr := call(t, t.TempDir(), "mcp", "--root", t.TempDir())
	if code != 2 || stdout != "" || stderr != "Le serveur MCP s'est arrêté : tuyau cassé\n" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestMainMCPRefus(t *testing.T) {
	calls := fakeMCP(t, nil)
	root := t.TempDir()
	file := filepath.Join(root, "a.jpg")
	photo(t, file)
	t.Chdir(root)
	for want, args := range map[string][]string{
		"Le serveur MCP exige --root <dossier dédié>.":                                    {},
		"La commande mcp n'accepte que l'option --root : x":                               {"x"},
		"La commande mcp n'accepte que l'option --root : --json":                          {"--root", root, "--json"},
		"La commande mcp n'accepte que l'option --root : --help":                          {"--help"},
		"Il manque la valeur de l'option --root.":                                         {"--root"},
		"Il manque la valeur de l'option --root. ":                                        {"--root="},
		"Chemin relatif refusé : « . ». Donnez un chemin complet.":                        {"--root", "."},
		"Le dossier donné avec --root est introuvable : " + filepath.Join(root, "absent"): {"--root", filepath.Join(root, "absent")},
		"Le dossier donné avec --root est introuvable : " + file:                          {"--root", file},
	} {
		code, stdout, stderr := call(t, t.TempDir(), append([]string{"mcp"}, args...)...)
		if code != 2 || stdout != "" || stderr != strings.TrimRight(want, " ")+"\n" {
			t.Errorf("%q : code %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
	if len(*calls) != 0 {
		t.Error("le serveur ne devait pas démarrer")
	}
}

// lines compte les lignes d'un fichier de suivi ; 0 s'il manque.
func lines(path string) int {
	data, _ := os.ReadFile(path)
	return strings.Count(string(data), "\r\n")
}

func TestMainReport(t *testing.T) {
	for name, option := range map[string]func(path string) []string{
		"séparée": func(path string) []string { return []string{"--report", path} },
		"collée":  func(path string) []string { return []string{"--report=" + path} },
	} {
		t.Run(name, func(t *testing.T) {
			root, in, out := dirs(t, "a.jpg")
			path := filepath.Join(root, "suivi.csv")
			code, stdout, stderr := call(t, root, append([]string{"--in", in, "--out", out}, option(path)...)...)
			want := "1 PDF créé dans « PDF » :\n  a.pdf   (1 page)\nSuivi ajouté dans « suivi.csv ».\n"
			if code != 0 || stdout != want || stderr != "" || lines(path) != 2 {
				t.Errorf("code %d, stdout %q, stderr %q, %d lignes", code, stdout, stderr, lines(path))
			}
		})
	}
}

// Comme --out, un chemin relatif part du dossier courant ; le JSON ne change pas.
func TestMainReportRelatifEtJSON(t *testing.T) {
	root, in, out := dirs(t, "a.jpg")
	exeDir := t.TempDir()
	t.Chdir(root)
	code, stdout, stderr := call(t, exeDir, "--in", in, "--out", out, "--report", "suivi.csv", "--json")
	if code != 0 || stderr != "" || lines(filepath.Join(root, "suivi.csv")) != 2 {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
	if strings.Contains(stdout, "suivi") || strings.Contains(stdout, "ReportWritten") {
		t.Errorf("JSON modifié : %s", stdout)
	}
}

func TestMainReportDansLEntree(t *testing.T) {
	root, in, out := dirs(t, "a.jpg")
	code, stdout, stderr := call(t, root, "--in", in, "--out", out, "--report", filepath.Join(in, "suivi.csv"))
	if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "Le fichier de suivi ne peut pas être dans le dossier") || exists(out) {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// Le séparateur final désigne un dossier.
func TestMainReportDossier(t *testing.T) {
	exeDir, in, out := dirs(t, "a.jpg")
	code, stdout, stderr := call(t, exeDir, "--in", in, "--out", out, "--report", filepath.Join(exeDir, "nouveau")+"/")
	if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "Le fichier de suivi ne peut pas être un dossier : ") {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if exists(out) || exists(filepath.Join(exeDir, "nouveau")) {
		t.Error("rien ne devait être créé")
	}
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("suivi = nouveau/\n"))
	if s := answered(t, exeDir, closeForm, in); s.allowed || !strings.HasPrefix(s.line, "Le fichier de suivi ne peut pas être un dossier : ") {
		t.Errorf("double-clic : %q, %v", s.line, s.allowed)
	}
}

func TestMainReportSansValeurEtAide(t *testing.T) {
	code, _, stderr := call(t, t.TempDir(), "--report")
	if code != 2 || stderr != "Il manque la valeur de l'option --report.\n" {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
	if _, stdout, _ := call(t, t.TempDir(), "--help"); !strings.Contains(stdout, "--report <fichier.csv>") {
		t.Errorf("aide : %q", stdout)
	}
}

func TestDoubleClicSuivi(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("chemins de Windows")
	}
	exeDir := exeFolder(t, "a.jpg")
	put(t, filepath.Join(exeDir, "alchidocs.ini"), []byte("suivi = Suivi\\suivi.csv\n"))
	double(t, exeDir, true).check(t, 0, 1, Info,
		"1 PDF créé dans « PDF » :\n  a.pdf   (1 page)\nSuivi ajouté dans « suivi.csv ».")
	if n := lines(filepath.Join(exeDir, "Suivi", "suivi.csv")); n != 2 {
		t.Errorf("%d lignes", n)
	}
}

// Les noms sont nettoyés dans la fenêtre et les messages ; le JSON et le suivi gardent
// les chemins exacts.
func TestNomsHostiles(t *testing.T) {
	const name, clean = "facture\u202egpj.docx", "facture?gpj.docx"
	root, in, out := dirs(t)
	put(t, filepath.Join(in, name), []byte("x"))
	report := filepath.Join(root, "suivi.csv")

	_, stdout, _ := call(t, root, "--in", in, "--out", out, "--report", report, "--json")
	if r := decode(t, stdout); len(r.Skipped) != 1 || r.Skipped[0].File != filepath.Join(in, name) {
		t.Errorf("JSON : %+v", r.Skipped)
	}
	if data, _ := os.ReadFile(report); !strings.Contains(string(data), name) {
		t.Errorf("suivi : %q", data)
	}
	if _, stdout, _ = call(t, root, "--in", in, "--out", out); !strings.Contains(stdout, clean) || strings.Contains(stdout, name) {
		t.Errorf("bilan : %q", stdout)
	}
	if _, _, stderr := call(t, root, "--in", filepath.Join(in, "absent\u202e.jpg"), "--out", out); !strings.HasSuffix(stderr, "absent?.jpg\n") {
		t.Errorf("erreur : %q", stderr)
	}
	if s := double(t, t.TempDir(), true, filepath.Join(in, name)); !strings.Contains(s.message, clean) || strings.Contains(s.message, name) {
		t.Errorf("fenêtre finale : %q", s.message)
	}
	if s := answered(t, t.TempDir(), closeForm, filepath.Join(in, "absent\u202e.jpg")); !strings.HasSuffix(s.line, "absent?.jpg") {
		t.Errorf("fenêtre de lancement : %q", s.line)
	}
	many := madeAndSkipped(0, 80, 0)
	many.Skipped[0].File = name
	if got := summary(many, "PDF", "Erreurs"); !strings.Contains(got, clean) || strings.Contains(got, name) {
		t.Errorf("bilan raccourci : %q", got)
	}
}
