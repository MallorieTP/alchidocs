package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"alchidocs/internal/imgload"
	"alchidocs/internal/pdfout"
)

// dirs crée un dossier d'entrée et rend des options complètes.
func dirs(t *testing.T) (in string, o Options) {
	t.Helper()
	root := t.TempDir()
	in = filepath.Join(root, "entree")
	mkdir(t, in)
	return in, Options{
		In:     []string{in},
		Out:    filepath.Join(root, "PDF"),
		Done:   filepath.Join(root, "Traités"),
		Errors: filepath.Join(root, "Erreurs"),
		Group:  true,
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// put copie un fichier d'essai de testdata sous le nom voulu.
func put(t *testing.T, fixture, dst string) {
	t.Helper()
	write(t, dst, read(t, filepath.Join("..", "..", "testdata", fixture)))
}

func sum(t *testing.T, path string) [32]byte {
	t.Helper()
	return sha256.Sum256(read(t, path))
}

// names rend les noms contenus dans un dossier, triés ; vide s'il n'existe pas.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	list := []string{}
	for _, e := range entries {
		list = append(list, e.Name())
	}
	slices.Sort(list)
	return list
}

func wantNames(t *testing.T, dir string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := names(t, dir); !slices.Equal(got, want) {
		t.Errorf("%s contient %q, attendu %q", filepath.Base(dir), got, want)
	}
}

func execute(t *testing.T, o Options) Result {
	t.Helper()
	res, err := Execute(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func pageCount(t *testing.T, path string) int {
	t.Helper()
	n, err := api.PageCount(context.Background(), bytes.NewReader(read(t, path)), nil)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// reasons associe le nom de chaque fichier laissé de côté à sa raison.
func reasons(res Result) map[string]string {
	m := map[string]string{}
	for _, s := range res.Skipped {
		m[filepath.Base(s.File)] = s.Reason
	}
	return m
}

func TestExecuteCasNominal(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "NOTE 4512.jpg"))
	put(t, "scan.png", filepath.Join(in, "NOTE 4512 (2).jpg"))
	put(t, "scan.png", filepath.Join(in, "BL 778.png"))
	all := []string{"NOTE 4512.jpg", "NOTE 4512 (2).jpg", "BL 778.png"}
	before := map[string][32]byte{}
	for _, n := range all {
		before[n] = sum(t, filepath.Join(in, n))
	}

	res := execute(t, o)

	want := []Made{
		{PDF: filepath.Join(o.Out, "BL 778.pdf"), Pages: 1, Sources: []string{filepath.Join(in, "BL 778.png")}},
		{PDF: filepath.Join(o.Out, "NOTE 4512.pdf"), Pages: 2, Sources: []string{filepath.Join(in, "NOTE 4512.jpg"), filepath.Join(in, "NOTE 4512 (2).jpg")}},
	}
	if !reflect.DeepEqual(res.Made, want) {
		t.Errorf("Made = %+v, attendu %+v", res.Made, want)
	}
	wantNames(t, o.Out, "NOTE 4512.pdf", "BL 778.pdf")
	if n := pageCount(t, filepath.Join(o.Out, "NOTE 4512.pdf")); n != 2 {
		t.Errorf("NOTE 4512.pdf : %d pages, attendu 2", n)
	}
	wantNames(t, o.Done, all...)
	for _, n := range all {
		if sum(t, filepath.Join(o.Done, n)) != before[n] {
			t.Errorf("%s a été modifié", n)
		}
	}
	wantNames(t, in)
	wantNames(t, o.Errors)
	if res.ExitCode() != 0 || len(res.Skipped) != 0 || len(res.Warnings) != 0 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
}

func TestExecuteSansRegroupement(t *testing.T) {
	in, o := dirs(t)
	o.Group = false
	put(t, "petit.jpg", filepath.Join(in, "NOTE 4512.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "NOTE 4512 (2).jpg"))

	res := execute(t, o)

	wantNames(t, o.Out, "NOTE 4512.pdf", "NOTE 4512 (2).pdf")
	for _, m := range res.Made {
		if m.Pages != 1 || len(m.Sources) != 1 {
			t.Errorf("Made = %+v, attendu 1 page", m)
		}
	}
}

func TestExecuteRienNEstEcrase(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "scan.jpg"))
	newSum := sum(t, filepath.Join(in, "scan.jpg"))
	write(t, filepath.Join(o.Out, "scan.pdf"), []byte("ancien PDF"))
	write(t, filepath.Join(o.Done, "scan.jpg"), []byte("ancienne photo"))

	res := execute(t, o)

	wantNames(t, o.Out, "scan.pdf", "scan (2).pdf")
	if got := string(read(t, filepath.Join(o.Out, "scan.pdf"))); got != "ancien PDF" {
		t.Errorf("scan.pdf a été écrasé : %q", got)
	}
	if len(res.Made) != 1 || res.Made[0].PDF != filepath.Join(o.Out, "scan (2).pdf") {
		t.Errorf("Made = %+v", res.Made)
	}
	if got := string(read(t, filepath.Join(o.Done, "scan.jpg"))); got != "ancienne photo" {
		t.Errorf("Traités/scan.jpg a été écrasé : %q", got)
	}
	done := names(t, o.Done)
	dated := regexp.MustCompile(`^scan \(\d{4}-\d{2}-\d{2} \d{2}h\d{2}m\d{2}\)\.jpg$`)
	if len(done) != 2 || !dated.MatchString(done[0]) {
		t.Fatalf("Traités contient %q", done)
	}
	if sum(t, filepath.Join(o.Done, done[0])) != newSum {
		t.Error("la photo rangée a changé")
	}
	wantNames(t, in)
}

func TestMoveIntoNomDatePris(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	dated := regexp.MustCompile(`^scan \(\d{4}-\d{2}-\d{2} \d{2}h\d{2}m\d{2}\)( \(\d\))?\.jpg$`)
	for i := range 4 {
		write(t, filepath.Join(src, "scan.jpg"), []byte{byte(i)})
		if err := moveInto(filepath.Join(src, "scan.jpg"), dst, nil); err != nil {
			t.Fatal(err)
		}
	}
	got := names(t, dst)
	if len(got) != 4 {
		t.Fatalf("%q : 4 fichiers attendus", got)
	}
	seen := map[byte]bool{}
	for _, n := range got {
		if n != "scan.jpg" && !dated.MatchString(n) {
			t.Errorf("nom inattendu %q", n)
		}
		seen[read(t, filepath.Join(dst, n))[0]] = true
	}
	if len(seen) != 4 {
		t.Errorf("contenus perdus : %v", seen)
	}
}

func TestMoveNoReplace(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, []byte("a"))
	write(t, b, []byte("b"))
	if err := moveNoReplace(a, b); !errors.Is(err, os.ErrExist) {
		t.Errorf("erreur %v, attendu « existe déjà »", err)
	}
	if string(read(t, a)) != "a" || string(read(t, b)) != "b" {
		t.Error("un fichier a été modifié")
	}
}

// Simule un partage sans retrait par descripteur pour les essais par nom.
func useNames(t *testing.T) {
	t.Helper()
	old := openSource
	openSource = openByName
	t.Cleanup(func() { openSource = old })
}

// forceCopy simule un rangement sur un autre disque : on ne renomme qu'à
// l'intérieur d'un même dossier.
func forceCopy(t *testing.T) {
	t.Helper()
	old := rename
	rename = func(src, dst string) error {
		if filepath.Dir(src) != filepath.Dir(dst) {
			return syscall.EXDEV
		}
		return old(src, dst)
	}
	t.Cleanup(func() { rename = old })
}

func TestMoveIntoAutreDisque(t *testing.T) {
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dst, "scan.jpg"), []byte("ancienne photo"))

	if err := moveInto(path, dst, nil); err != nil {
		t.Fatal(err)
	}

	wantNames(t, src)
	got := names(t, dst)
	if len(got) != 2 || string(read(t, filepath.Join(dst, "scan.jpg"))) != "ancienne photo" {
		t.Fatalf("Traités contient %q", got)
	}
	moved := filepath.Join(dst, got[0])
	if sum(t, moved) != before {
		t.Error("la copie diffère de l'original")
	}
	if after, err := os.Stat(moved); err != nil || !after.ModTime().Equal(info.ModTime()) {
		t.Errorf("date de la photo non conservée (%v)", err)
	}
}

// La copie ne prend le nom de l'original qu'une fois vérifiée : un arrêt brutal
// ne laisse jamais un fichier tronqué sous ce nom.
func TestMoveIntoCopieSousNomTemporaire(t *testing.T) {
	forceCopy(t)
	old := verify
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	put(t, "petit.jpg", path)
	var during []string
	verify = func(copied string, want []byte) error {
		during = names(t, dst)
		wantNames(t, src, "scan.jpg")
		return old(copied, want)
	}
	t.Cleanup(func() { verify = old })

	if err := moveInto(path, dst, nil); err != nil {
		t.Fatal(err)
	}

	if len(during) != 1 || !regexp.MustCompile(`^\.alchidocs-.*\.tmp$`).MatchString(during[0]) || !ignored(during[0], "x.exe") {
		t.Errorf("pendant la copie, le dossier contient %q", during)
	}
	wantNames(t, src)
	wantNames(t, dst, "scan.jpg")
}

func TestMoveIntoCopieDifferente(t *testing.T) {
	forceCopy(t)
	old := verify
	verify = func(copied string, want []byte) error {
		write(t, copied, []byte("disque défaillant"))
		return old(copied, want)
	}
	t.Cleanup(func() { verify = old })
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)

	if err := moveInto(path, dst, nil); err == nil {
		t.Error("erreur attendue")
	}

	wantNames(t, src, "scan.jpg")
	wantNames(t, dst)
	if sum(t, path) != before {
		t.Error("l'original a changé")
	}
}

// Le nom est pris pendant la copie : rien n'est écrasé, un autre nom est choisi.
func TestMoveIntoNomPrisPendantLaCopie(t *testing.T) {
	forceCopy(t)
	old := verify
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	verify = func(copied string, want []byte) error {
		write(t, filepath.Join(dst, "scan.jpg"), []byte("arrivé entre-temps"))
		return old(copied, want)
	}
	t.Cleanup(func() { verify = old })
	put(t, "petit.jpg", path)
	before := sum(t, path)

	if err := moveInto(path, dst, nil); err != nil {
		t.Fatal(err)
	}

	wantNames(t, src)
	got := names(t, dst)
	if len(got) != 2 || string(read(t, filepath.Join(dst, "scan.jpg"))) != "arrivé entre-temps" {
		t.Fatalf("le dossier contient %q", got)
	}
	if sum(t, filepath.Join(dst, got[0])) != before {
		t.Error("la copie diffère de l'original")
	}
}

// On ne peut plus dire si l'original est encore là : la copie est gardée.
func TestMoveIntoOriginalIntrouvable(t *testing.T) {
	useNames(t)
	forceCopy(t)
	oldRemove := remove
	cut := errors.New("réseau coupé")
	remove = func(path string) error { os.Remove(path); return cut }
	t.Cleanup(func() { remove = oldRemove })
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)

	if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) {
		t.Errorf("erreur %v, attendu %v", err, errMoveResidual)
	}

	wantNames(t, dst, "scan.jpg")
	if sum(t, filepath.Join(dst, "scan.jpg")) != before {
		t.Error("la copie diffère de l'original")
	}
}

// Le retrait échoue et l'original est bien là : la copie n'est pas effacée.
func TestMoveIntoRetraitImpossible(t *testing.T) {
	useNames(t)
	forceCopy(t)
	old := remove
	remove = func(string) error { return errors.New("refusé") }
	t.Cleanup(func() { remove = old })
	src, dst := t.TempDir(), t.TempDir()
	put(t, "petit.jpg", filepath.Join(src, "scan.jpg"))

	if err := moveInto(filepath.Join(src, "scan.jpg"), dst, nil); !errors.Is(err, errMoveResidual) {
		t.Error("erreur attendue")
	}

	wantNames(t, src, "scan.jpg")
	wantNames(t, dst, "scan.jpg")
	if sum(t, filepath.Join(src, "scan.jpg")) != sum(t, filepath.Join(dst, "scan.jpg")) {
		t.Fatal("contents changed")
	}
}

func TestExecuteGroupeIncomplet(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	put(t, "casse.jpg", filepath.Join(in, "doc (2).jpg"))

	res := execute(t, o)

	wantNames(t, o.Out)
	wantNames(t, o.Errors, "doc.jpg", "doc (2).jpg")
	wantNames(t, o.Done)
	wantNames(t, in)
	want := map[string]string{
		"doc (2).jpg": "fichier illisible",
		"doc.jpg":     "groupe incomplet : doc (2).jpg est illisible",
	}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q, attendu %q", got, want)
	}
	if res.Skipped[0].File != filepath.Join(in, "doc.jpg") {
		t.Errorf("File = %q, attendu le chemin d'origine", res.Skipped[0].File)
	}
	if len(res.Made) != 0 || res.ExitCode() != 1 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
}

// Un fichier disparu après la liste (Progress est appelé entre les deux) : le
// reste du document ne bouge pas.
func TestExecuteFichierDisparu(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "doc (2).jpg"))
	o.Progress = func(done, _ int) {
		if done == 0 {
			os.Remove(filepath.Join(in, "doc.jpg"))
		}
	}

	res := execute(t, o)

	want := map[string]string{
		"doc.jpg":     "fichier indisponible (ouvert dans un autre programme ?)",
		"doc (2).jpg": "document laissé en place : doc.jpg est indisponible",
	}
	if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Warnings) != 0 || res.ExitCode() != 1 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
	wantNames(t, in, "doc (2).jpg")
	wantNames(t, o.Out)
	wantNames(t, o.Errors)
}

// Pas assez de mémoire pour une image : elle et son document restent en place,
// les autres fichiers sont convertis ; plus tard, tout passe.
func TestExecuteMemoireInsuffisante(t *testing.T) {
	old := imgload.AvailableMemory
	t.Cleanup(func() { imgload.AvailableMemory = old })
	imgload.AvailableMemory = func() uint64 { return 100 << 20 }
	in, o := dirs(t)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 3000, 3000))); err != nil {
		t.Fatal(err)
	}
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	write(t, filepath.Join(in, "doc (2).png"), buf.Bytes())
	write(t, filepath.Join(in, "plan.png"), buf.Bytes())
	put(t, "petit.jpg", filepath.Join(in, "z.jpg"))

	res := execute(t, o)

	const reason = "mémoire insuffisante pour cette image (fermez d'autres programmes, puis réessayez)"
	want := map[string]string{
		"doc.jpg":     "document laissé en place : doc (2).png est indisponible",
		"doc (2).png": reason,
		"plan.png":    reason,
	}
	if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Warnings) != 0 || res.ExitCode() != 1 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
	wantNames(t, in, "doc.jpg", "doc (2).png", "plan.png")
	wantNames(t, o.Errors)
	wantNames(t, o.Out, "z.pdf")

	imgload.AvailableMemory = func() uint64 { return 1 << 40 }
	if res = execute(t, o); res.ExitCode() != 0 {
		t.Errorf("%+v", res)
	}
	wantNames(t, o.Out, "z.pdf", "doc.pdf", "plan.pdf")
	wantNames(t, in)
}

const changingReason = "fichier en cours de modification (réessayez quand il est terminé)"

// afterRead appelle change juste après la lecture du dernier fichier, avant le
// contrôle final, une seule fois. Il rend les noms des fichiers lus.
func afterRead(t *testing.T, last string, change func()) (read *[]string) {
	t.Helper()
	old, list := loadFile, []string{}
	loadFile = func(path string, q imgload.Quality) (pdfout.Source, error) {
		src, err := old(path, q)
		list = append(list, filepath.Base(path))
		if filepath.Base(path) == last && change != nil {
			change()
			change = nil
		}
		return src, err
	}
	t.Cleanup(func() { loadFile = old })
	return &list
}

// Un fichier change entre sa lecture et le contrôle final : ni PDF incomplet, ni
// bon document dans « Erreurs », avec ou sans dossiers de rangement. Le lancement
// suivant traite le document entier.
func TestExecuteFichierQuiChange(t *testing.T) {
	photo := read(t, filepath.Join("..", "..", "testdata", "petit.jpg"))
	three := read(t, filepath.Join("..", "..", "testdata", "trois-pages.tiff"))
	order := binary.ByteOrder(binary.LittleEndian)
	if three[0] == 'M' {
		order = binary.BigEndian
	}
	// Le même TIFF, sa chaîne de pages coupée après la première.
	one := bytes.Clone(three)
	table := order.Uint32(one[4:])
	order.PutUint32(one[table+2+12*uint32(order.Uint16(one[table:])):], 0)
	date := time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)

	for name, c := range map[string]struct {
		file          string // l'autre page est « v (2).jpg »
		before, after []byte
		pages         int // du PDF du second lancement
	}{
		"numérisation qui continue": {"v.tif", one, three, 4},
		"copie à moitié faite":      {"v.jpg", photo[:len(photo)/2], photo, 2},
		"même taille, autre date":   {"v.jpg", photo, photo, 2},
		"disparu":                   {"v.jpg", photo, nil, 1},
	} {
		for _, tidy := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, rangement %v", name, tidy), func(t *testing.T) {
				in, o := dirs(t)
				if !tidy {
					o.Done, o.Errors = "", ""
				}
				path := filepath.Join(in, c.file)
				write(t, path, c.before)
				if err := os.Chtimes(path, date, date); err != nil {
					t.Fatal(err)
				}
				put(t, "petit.jpg", filepath.Join(in, "v (2).jpg"))
				afterRead(t, "v (2).jpg", func() {
					if c.after == nil {
						os.Remove(path)
						return
					}
					write(t, path, c.after)
				})

				res := execute(t, o)

				want := map[string]string{c.file: changingReason, "v (2).jpg": "document laissé en place : " + c.file + " est indisponible"}
				if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Made) != 0 || len(res.Warnings) != 0 || res.ExitCode() != 1 {
					t.Errorf("code %d, %+v", res.ExitCode(), res)
				}
				left := []string{"v (2).jpg"}
				if c.after != nil {
					left = append(left, c.file)
				}
				wantNames(t, in, left...)
				wantNames(t, o.Out)
				if tidy {
					wantNames(t, o.Done)
					wantNames(t, o.Errors)
				}

				if res = execute(t, o); len(res.Made) != 1 || res.Made[0].Pages != c.pages || res.ExitCode() != 0 {
					t.Errorf("second lancement : code %d, %+v", res.ExitCode(), res)
				}
			})
		}
	}
}

// Le fichier change pendant la fabrication du PDF : le PDF n'est pas publié.
func TestExecuteFichierQuiChangePendantLaFabrication(t *testing.T) {
	for name, fail := range map[string]bool{"PDF fait": false, "fabrication impossible": true} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			put(t, "petit.jpg", filepath.Join(in, "v.jpg"))
			old := build
			build = func(ctx context.Context, s []pdfout.Source, w io.Writer) (int, error) {
				put(t, "photo.jpg", filepath.Join(in, "v.jpg"))
				if fail {
					return 0, errors.New("refusé")
				}
				return old(ctx, s, w)
			}
			t.Cleanup(func() { build = old })

			res := execute(t, o)

			if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"v.jpg": changingReason}) || len(res.Made) != 0 || res.ExitCode() != 1 {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
			wantNames(t, in, "v.jpg")
			wantNames(t, o.Out) // ni PDF ni fichier temporaire
			wantNames(t, o.Errors)
		})
	}
}

func TestExecutePDFAbimeDansUnGroupe(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	write(t, filepath.Join(in, "doc (2).pdf"), []byte("%PDF-1.7\nabîmé"))

	res := execute(t, o)

	wantNames(t, o.Out) // pas même un fichier temporaire
	wantNames(t, o.Errors, "doc.jpg", "doc (2).pdf")
	want := map[string]string{
		"doc (2).pdf": "fichier illisible",
		"doc.jpg":     "groupe incomplet : doc (2).pdf est illisible",
	}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q, attendu %q", got, want)
	}
}

// hugePNG rend un en-tête PNG de 100 000 × 100 000 pixels : rien n'est décodé.
func hugePNG() []byte { return headerPNG(100_000, 100_000, 8) }

// headerPNG rend le seul en-tête d'un PNG en couleurs : le décoder échouerait.
func headerPNG(w, h uint32, bits byte) []byte {
	ihdr := binary.BigEndian.AppendUint32([]byte("IHDR"), w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, bits, 2, 0, 0, 0)
	data := append(binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13), ihdr...)
	return binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(ihdr))
}

func TestExecuteImageTropGrande(t *testing.T) {
	in, o := dirs(t)
	write(t, filepath.Join(in, "plan.png"), hugePNG())
	write(t, filepath.Join(in, "vide.pdf"), nil)

	res := execute(t, o)

	want := map[string]string{"plan.png": "image trop grande", "vide.pdf": "fichier illisible"}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q, attendu %q", got, want)
	}
	wantNames(t, o.Out)
}

// Au-delà du plafond de mémoire, le fichier est en cause : il va dans « Erreurs ». En
// 8 bits, la plus grande image acceptée passe ce contrôle.
func TestExecuteImageAuDelaDuPlafond(t *testing.T) {
	old := imgload.AvailableMemory
	imgload.AvailableMemory = func() uint64 { return math.MaxUint64 }
	t.Cleanup(func() { imgload.AvailableMemory = old })
	in, o := dirs(t)
	write(t, filepath.Join(in, "seize.png"), headerPNG(15_000, 10_000, 16))
	write(t, filepath.Join(in, "huit.png"), headerPNG(20_000, 10_000, 8))

	res := execute(t, o)

	want := map[string]string{
		"seize.png": "image trop grande pour la mémoire permise (4 Go)",
		"huit.png":  "fichier illisible", // il n'y a pas de données
	}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q, attendu %q", got, want)
	}
	wantNames(t, o.Errors, "huit.png", "seize.png")
	wantNames(t, in)
}

// Les pages d'un TIFF, réunies, pèsent plus que ce qu'un document a le droit de prendre.
func TestExecuteTIFFTropLourd(t *testing.T) {
	old := imgload.DocumentCap
	imgload.DocumentCap = 5000 // les trois pages encodées en pèsent 8000
	t.Cleanup(func() { imgload.DocumentCap = old })
	in, o := dirs(t)
	put(t, "trois-pages.tiff", filepath.Join(in, "scan.tiff"))

	res := execute(t, o)

	want := map[string]string{"scan.tiff": "document trop lourd pour la mémoire permise (plus de 512 Mo en tout)"}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q, attendu %q", got, want)
	}
	wantNames(t, o.Errors, "scan.tiff")
	wantNames(t, o.Out)
}

// Le poids permis vaut pour tout le document : les fichiers réunis, puis ce qu'il en reste
// en mémoire. Au-delà, tout le document va dans « Erreurs » ; les autres sont convertis.
func TestExecuteDocumentTropLourd(t *testing.T) {
	const reason = "document trop lourd pour la mémoire permise (plus de 512 Mo en tout)"
	photo := int64(len(read(t, filepath.Join("..", "..", "testdata", "petit.jpg"))))
	webp := int64(len(read(t, filepath.Join("..", "..", "testdata", "image.webp")))) // réencodée, elle pèse plus
	old := imgload.DocumentCap
	t.Cleanup(func() { imgload.DocumentCap = old })
	for name, c := range map[string]struct {
		cap   int64
		files map[string]string // nom : fichier d'essai
		made  int               // pages du document, 0 : refusé
		read  int               // fichiers lus
	}{
		"au plafond":             {2 * photo, map[string]string{"doc.jpg": "petit.jpg", "doc (2).jpg": "petit.jpg"}, 2, 2},
		"un octet de trop":       {2*photo - 1, map[string]string{"doc.jpg": "petit.jpg", "doc (2).jpg": "petit.jpg"}, 0, 0},
		"avec une page abîmée":   {2*photo - 1, map[string]string{"doc.jpg": "casse.jpg", "doc (2).jpg": "petit.jpg", "doc (3).jpg": "petit.jpg"}, 0, 0},
		"plus lourd une fois lu": {photo + webp, map[string]string{"doc.jpg": "petit.jpg", "doc (2).webp": "image.webp", "doc (3).jpg": "vide.jpg"}, 0, 2},
	} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			put(t, "petit.jpg", filepath.Join(in, "autre.jpg"))
			var all []string
			for file, fixture := range c.files {
				all = append(all, file)
				put(t, fixture, filepath.Join(in, file))
			}
			imgload.DocumentCap = c.cap
			files := afterRead(t, "", nil)

			res := execute(t, o)

			if len(*files) != c.read+1 || len(res.Warnings) != 0 {
				t.Errorf("lus : %q ; Result = %+v", *files, res)
			}
			if c.made > 0 {
				if len(res.Made) != 2 || res.Made[1].Pages != c.made || len(res.Skipped) != 0 {
					t.Errorf("Result = %+v", res)
				}
				return
			}
			want := map[string]string{}
			for _, file := range all {
				want[file] = reason
			}
			if got := reasons(res); !reflect.DeepEqual(got, want) {
				t.Errorf("Skipped = %q, attendu %q", got, want)
			}
			wantNames(t, o.Errors, all...)
			wantNames(t, o.Out, "autre.pdf")
			wantNames(t, in)
		})
	}
}

// Une image valide de 156 mégapixels, sans réduction.
func TestExecuteGrandeImageQualiteOriginale(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	old := imgload.AvailableMemory
	imgload.AvailableMemory = func() uint64 { return math.MaxUint64 } // l'estimation en demande 2,5 Go, elle en prend bien moins
	t.Cleanup(func() { imgload.AvailableMemory = old })
	in, o := dirs(t)
	o.Quality = imgload.Original
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, image.NewGray(image.Rect(0, 0, 12_500, 12_500))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(in, "plan.png"), buf.Bytes())

	res := execute(t, o)

	wantNames(t, o.Out, "plan.pdf")
	if res.ExitCode() != 0 {
		t.Errorf("Result = %+v", res)
	}
}

// Refusée par pdfcpu pour sa taille, l'image n'est pas « illisible ».
func TestCulpritsImageTropGrande(t *testing.T) {
	old := build
	build = func(context.Context, []pdfout.Source, io.Writer) (int, error) {
		return 0, fmt.Errorf("mise en page : %w", pdfout.ErrTooBig)
	}
	t.Cleanup(func() { build = old })
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "plan.jpg"))

	res := execute(t, o)

	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"plan.jpg": "image trop grande"}) {
		t.Errorf("Skipped = %q", got)
	}
	wantNames(t, o.Errors, "plan.jpg")
}

func TestExecuteFichierTropVolumineux(t *testing.T) {
	info, err := os.Stat(filepath.Join("..", "..", "testdata", "petit.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	old := maxFileSize
	maxFileSize = info.Size()
	t.Cleanup(func() { maxFileSize = old })
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "juste.jpg"))
	write(t, filepath.Join(in, "gros.pdf"), make([]byte, info.Size()+1))
	write(t, filepath.Join(in, "gros.jpg.png"), make([]byte, info.Size()+1))

	res := execute(t, o)

	const reason = "fichier trop volumineux (plus de 512 Mo)"
	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"gros.pdf": reason, "gros.jpg.png": reason}) {
		t.Errorf("Skipped = %q", got)
	}
	wantNames(t, o.Errors, "gros.pdf", "gros.jpg.png")
	wantNames(t, o.Out, "juste.pdf")
	if old != 512<<20 {
		t.Errorf("limite de %d octets", old)
	}
}

// Une image d'une variété non prise en charge le dit ; « .jfif » est un JPEG.
func TestExecuteVarieteNonPriseEnCharge(t *testing.T) {
	bmp := make([]byte, 54+2*8*8)
	copy(bmp, "BM")
	bmp[10], bmp[14], bmp[18], bmp[22], bmp[26], bmp[28] = 54, 40, 8, 8, 1, 16 // 16 bits par point
	in, o := dirs(t)
	write(t, filepath.Join(in, "plan.bmp"), bmp)
	put(t, "petit.jpg", filepath.Join(in, "photo.jfif"))

	res := execute(t, o)

	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"plan.bmp": "format non pris en charge"}) {
		t.Errorf("Skipped = %q", got)
	}
	wantNames(t, o.Out, "photo.pdf")
	wantNames(t, o.Errors, "plan.bmp")
}

// Des fichiers lisibles seuls, que pdfcpu refuse de réunir.
func TestExecutePDFImpossibleAReunir(t *testing.T) {
	recu := photoPDF(t)
	conf := model.NewAESConfiguration("", "secret", 256) // s'ouvre sans mot de passe
	var protected bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(recu), &protected, conf); err != nil {
		t.Fatal(err)
	}
	v20 := bytes.Replace(recu, []byte("%PDF-1.7"), []byte("%PDF-2.0"), 1)
	if bytes.Equal(v20, recu) {
		t.Fatalf("en-tête inattendu : %q", recu[:8])
	}
	for name, pdf := range map[string][]byte{"protégé": protected.Bytes(), "version 2.0": v20} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			write(t, filepath.Join(in, "seul.pdf"), pdf)
			put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
			write(t, filepath.Join(in, "doc (2).pdf"), pdf)

			res := execute(t, o)

			const reason = "PDF impossible à réunir (protégé ou version 2.0)"
			if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"doc.jpg": reason, "doc (2).pdf": reason}) {
				t.Errorf("Skipped = %q", got)
			}
			wantNames(t, o.Out, "seul.pdf")
			wantNames(t, o.Errors, "doc.jpg", "doc (2).pdf")
			if res.ExitCode() != 1 {
				t.Errorf("code %d", res.ExitCode())
			}
		})
	}
}

// Bons chacun de leur côté, ni protégés ni en version 2.0 : la raison ne doit pas le dire.
func TestExecuteReunionRateeSansRaisonConnue(t *testing.T) {
	old := build
	build = func(_ context.Context, sources []pdfout.Source, _ io.Writer) (int, error) {
		if len(sources) > 1 {
			return 0, errors.New("objet absent")
		}
		return 1, nil
	}
	t.Cleanup(func() { build = old })
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	write(t, filepath.Join(in, "doc (2).pdf"), photoPDF(t))

	res := execute(t, o)

	const reason = "PDF abîmé (une page ne peut pas être reprise)"
	want := map[string]string{"doc (2).pdf": reason, "doc.jpg": "groupe incomplet : doc (2).pdf : " + reason}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q", got)
	}
}

// Un PDF que pdfcpu sait lire, mais dont il perdrait un champ de formulaire en le réunissant :
// tout le document est refusé, et lui seul est mis en cause.
func TestExecutePDFQuiPerdrait(t *testing.T) {
	const field = "<</Type/Annot/Subtype/Widget/FT/Tx/T(n)/V(Dupont)/DA(/Helv 12 Tf 0 g)/Rect[50 50 250 80]>>"
	pdf := []byte("%PDF-1.4\n1 0 obj\n<</Type/Catalog/Pages 2 0 R/AcroForm<</Fields[]>>>>\nendobj\n" +
		"2 0 obj\n<</Type/Pages/Kids[3 0 R]/Count 1>>\nendobj\n" +
		"3 0 obj\n<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Annots[4 0 R]>>\nendobj\n4 0 obj\n" + field + "\nendobj\n" +
		"trailer\n<</Size 5/Root 1 0 R>>\nstartxref\n0\n%%EOF\n")
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	write(t, filepath.Join(in, "doc (2).pdf"), photoPDF(t))
	write(t, filepath.Join(in, "doc (3).pdf"), pdf)

	res := execute(t, o)

	const reason = "PDF abîmé (une page ne peut pas être reprise)"
	const other = "groupe incomplet : doc (3).pdf : " + reason
	want := map[string]string{"doc (3).pdf": reason, "doc (2).pdf": other, "doc.jpg": other}
	if got := reasons(res); !reflect.DeepEqual(got, want) || res.ExitCode() != 1 {
		t.Errorf("code %d, Skipped = %q, attendu %q", res.ExitCode(), got, want)
	}
	wantNames(t, o.Out)
	wantNames(t, o.Errors, "doc.jpg", "doc (2).pdf", "doc (3).pdf")
	if !bytes.Equal(read(t, filepath.Join(o.Errors, "doc (3).pdf")), pdf) {
		t.Error("l'original a changé")
	}
}

// Deux formulaires dans un même document : ils sont mis en cause tous les deux, et tout reste
// intact.
func TestExecuteDeuxFormulaires(t *testing.T) {
	form := []byte("%PDF-1.4\n1 0 obj\n<</Type/Catalog/Pages 2 0 R/AcroForm<</DA(/He 9 Tf)/Fields[4 0 R]>>>>\nendobj\n" +
		"2 0 obj\n<</Type/Pages/Kids[3 0 R]/Count 1>>\nendobj\n" +
		"3 0 obj\n<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Annots[4 0 R]>>\nendobj\n" +
		"4 0 obj\n<</Type/Annot/Subtype/Widget/FT/Tx/T(n)/V(Dupont)/Rect[50 50 250 80]>>\nendobj\n" +
		"trailer\n<</Size 5/Root 1 0 R>>\nstartxref\n0\n%%EOF\n")
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "seul.jpg"))
	write(t, filepath.Join(in, "seul (2).pdf"), form)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	write(t, filepath.Join(in, "doc (2).pdf"), form)
	write(t, filepath.Join(in, "doc (3).pdf"), form)

	res := execute(t, o)

	const reason = "deux formulaires PDF ne peuvent pas être réunis"
	want := map[string]string{"doc (2).pdf": reason, "doc (3).pdf": reason, "doc.jpg": "groupe incomplet : doc (2).pdf : " + reason}
	if got := reasons(res); !reflect.DeepEqual(got, want) || res.ExitCode() != 1 {
		t.Errorf("code %d, Skipped = %q, attendu %q", res.ExitCode(), got, want)
	}
	wantNames(t, o.Out, "seul.pdf")
	wantNames(t, o.Errors, "doc.jpg", "doc (2).pdf", "doc (3).pdf")
	if !bytes.Equal(read(t, filepath.Join(o.Errors, "doc (3).pdf")), form) {
		t.Error("l'original a changé")
	}
}

// Un PDF dont une page est illisible : réuni, il donnerait une page blanche à sa place.
// Tout le document va dans « Erreurs », intact ; seul, le PDF est recopié tel quel.
func TestExecutePDFAbimeAReunir(t *testing.T) {
	const page = "<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]>>"
	pdf := []byte("%PDF-1.4\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n" +
		"2 0 obj\n<</Type/Pages/Kids[3 0 R 4 0 R]/Count 2>>\nendobj\n" +
		"3 0 obj\n" + page + "\nendobj\n4 0 obj\n" + strings.Replace(page, "Page/", "Page(((/", 1) + "\nendobj\n" +
		"trailer\n<</Size 5/Root 1 0 R>>\nstartxref\n0\n%%EOF\n")
	in, o := dirs(t)
	write(t, filepath.Join(in, "seul.pdf"), pdf)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	write(t, filepath.Join(in, "doc (2).pdf"), pdf)

	res := execute(t, o)

	const reason = "PDF abîmé (une page ne peut pas être reprise)"
	want := map[string]string{"doc (2).pdf": reason, "doc.jpg": "groupe incomplet : doc (2).pdf : " + reason}
	if got := reasons(res); !reflect.DeepEqual(got, want) || res.ExitCode() != 1 {
		t.Errorf("code %d, Skipped = %q, attendu %q", res.ExitCode(), got, want)
	}
	wantNames(t, o.Out, "seul.pdf")
	wantNames(t, o.Errors, "doc.jpg", "doc (2).pdf")
	for path, kept := range map[string][]byte{
		filepath.Join(o.Out, "seul.pdf"):       pdf,
		filepath.Join(o.Errors, "doc (2).pdf"): pdf,
		filepath.Join(o.Errors, "doc.jpg"):     read(t, filepath.Join("..", "..", "testdata", "petit.jpg")),
	} {
		if !bytes.Equal(read(t, path), kept) {
			t.Errorf("%s a changé", path)
		}
	}
}

// photoPDF rend un PDF d'une page.
func photoPDF(t *testing.T) []byte {
	t.Helper()
	pages, err := imgload.Load(read(t, filepath.Join("..", "..", "testdata", "petit.jpg")), imgload.Light)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := pdfout.Build(context.Background(), []pdfout.Source{{Pages: pages}}, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Un PDF qui demande un mot de passe pour s'ouvrir n'est pas « illisible ».
func TestExecutePDFMotDePasse(t *testing.T) {
	var protected bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(photoPDF(t)), &protected, model.NewAESConfiguration("ouvrir", "secret", 256)); err != nil {
		t.Fatal(err)
	}
	in, o := dirs(t)
	write(t, filepath.Join(in, "seul.pdf"), protected.Bytes())
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	write(t, filepath.Join(in, "doc (2).pdf"), protected.Bytes())

	res := execute(t, o)

	want := map[string]string{
		"seul.pdf":    "PDF protégé par mot de passe",
		"doc (2).pdf": "PDF protégé par mot de passe",
		"doc.jpg":     "groupe incomplet : doc (2).pdf est protégé par mot de passe",
	}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q", got)
	}
	wantNames(t, o.Out)
	wantNames(t, o.Errors, "seul.pdf", "doc.jpg", "doc (2).pdf")
}

// Dans un groupe, la raison donnée aux autres pages est celle de la page en cause.
func TestExecuteGroupeRaisonDeLaPage(t *testing.T) {
	old := maxFileSize
	maxFileSize = 1 << 20
	t.Cleanup(func() { maxFileSize = old })
	// 501 tables vides qui se suivent.
	long := []byte{'I', 'I', 42, 0, 8, 0, 0, 0}
	for i := range 501 {
		next := uint32(8 + 6*(i+1))
		if i == 500 {
			next = 0
		}
		long = binary.LittleEndian.AppendUint32(append(long, 0, 0), next)
	}
	// 101 débuts de balayage de plus, avant la fin.
	photo := read(t, filepath.Join("..", "..", "testdata", "petit.jpg"))
	scans := append(photo[:len(photo)-2], bytes.Repeat([]byte{0xFF, 0xDA, 0, 8, 1, 1, 0, 0, 63, 0}, 101)...)
	for reason, c := range map[string]struct {
		ext  string
		data []byte
	}{
		"image trop grande":                                   {".png", hugePNG()},
		"fichier trop volumineux (plus de 512 Mo)":            {".jpg", make([]byte, 1<<20+1)},
		"TIFF de plus de 500 pages":                           {".tif", long},
		"format non pris en charge (BigTIFF)":                 {".tif", []byte{'I', 'I', 43, 0, 8, 0, 0, 0}},
		"image trop complexe (JPEG de plus de 100 balayages)": {".jpg", append(scans, 0xFF, 0xD9)},
	} {
		t.Run(reason, func(t *testing.T) {
			in, o := dirs(t)
			put(t, "petit.jpg", filepath.Join(in, "x.jpg"))
			bad := "x (2)" + c.ext
			write(t, filepath.Join(in, bad), c.data)

			res := execute(t, o)

			if got, want := reasons(res), map[string]string{bad: reason, "x.jpg": "groupe incomplet : " + bad + " : " + reason}; !reflect.DeepEqual(got, want) {
				t.Errorf("Skipped = %q, attendu %q", got, want)
			}
			wantNames(t, o.Errors, "x.jpg", bad)
		})
	}
}

func TestExecuteFormatInconnu(t *testing.T) {
	in, o := dirs(t)
	write(t, filepath.Join(in, "notes.docx"), []byte("texte"))

	res := execute(t, o)

	want := []Skipped{{File: filepath.Join(in, "notes.docx"), Reason: "format non pris en charge"}}
	if !reflect.DeepEqual(res.Skipped, want) {
		t.Errorf("Skipped = %+v", res.Skipped)
	}
	wantNames(t, o.Errors, "notes.docx")
	wantNames(t, in)
	if res.ExitCode() != 1 {
		t.Errorf("code %d, attendu 1", res.ExitCode())
	}
}

func TestIgnored(t *testing.T) {
	for _, n := range []string{"Alchidocs.exe", "alchidocs.ini", "DESKTOP.INI", "thumbs.db", "~$brouillon.jpg", ".cache.jpg",
		"readme.md", "LICENSE", "Licences-tierces.md", "alchidocs.exemple.ini", "Alchidocs.exe.sha256",
		"alchidocs-linux-amd64", "Alchidocs-linux-amd64.sha256"} {
		if !ignored(n, "alchidocs.exe") {
			t.Errorf("%q devrait être ignoré", n)
		}
	}
	for _, n := range []string{"photo.jpg", "autre.exe", "notes.ini", "a~$.jpg", "LICENSE.txt", "autre.exe.sha256"} {
		if ignored(n, "alchidocs.exe") {
			t.Errorf("%q ne devrait pas être ignoré", n)
		}
	}
}

func TestExecuteFichiersIgnoresEnSilence(t *testing.T) {
	in, o := dirs(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ignoredNames := []string{
		"alchidocs.ini", "alchidocs.exe", "toutenpdf.ini", "ToutEnPDF.exe",
		"toutenpdf.exemple.ini", "toutenpdf.exe.sha256", "toutenpdf-linux-amd64", "toutenpdf-linux-amd64.sha256",
		".toutenpdf-surveillance", ".toutenpdf-arret", ".toutenpdf-en-cours-12345678", ".toutenpdf-a.tmp", ".toutenpdf-b.tenu.tmp",
		".alchidocs-surveillance", ".alchidocs-arret", ".alchidocs-en-cours-12345678", ".alchidocs-a.tmp", ".alchidocs-b.tenu.tmp",
		"desktop.ini", "Thumbs.db", "~$brouillon.jpg", ".cache.jpg", filepath.Base(exe)}
	for _, n := range ignoredNames {
		put(t, "petit.jpg", filepath.Join(in, n))
	}
	put(t, "petit.jpg", filepath.Join(in, "sous-dossier.jpg", "photo.jpg"))

	res := execute(t, o)

	if len(res.Made)+len(res.Skipped)+len(res.Warnings) != 0 {
		t.Errorf("Result = %+v, attendu vide", res)
	}
	wantNames(t, in, append(ignoredNames, "sous-dossier.jpg")...)
	wantNames(t, filepath.Join(in, "sous-dossier.jpg"), "photo.jpg")
	wantNames(t, o.Out)
	wantNames(t, o.Done)
	wantNames(t, o.Errors)
}

// Désigné par la personne, un fichier au nom réservé n'est pas passé sous silence.
func TestExecuteNomReserveDesigne(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "~$b.jpg"))
	reserved := filepath.Join(in, "~$b.jpg")
	o.In = []string{reserved, filepath.Join(in, "a.jpg"), reserved}

	res := execute(t, o)

	want := []Skipped{{File: reserved, Reason: "fichier ignoré (nom réservé)"}}
	if !reflect.DeepEqual(res.Skipped, want) || len(res.Made) != 1 || res.ExitCode() != 1 {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, in, "~$b.jpg") // ni converti ni déplacé
	wantNames(t, o.Errors)
}

func TestExecuteSansDoneNiErrors(t *testing.T) {
	in, o := dirs(t)
	o.Done, o.Errors = "", ""
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "casse.jpg", filepath.Join(in, "b.jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("texte"))

	res := execute(t, o)

	wantNames(t, o.Out, "a.pdf")
	wantNames(t, in, "a.jpg", "b.jpg", "notes.docx")
	if len(res.Skipped) != 2 || len(res.Warnings) != 0 {
		t.Errorf("Result = %+v", res)
	}
}

func TestExecuteRefus(t *testing.T) {
	const same = "Le dossier de sortie doit être différent du dossier d'entrée."
	file := func(in string, o *Options) { o.In = []string{filepath.Join(in, "a.jpg")} }
	cases := map[string]struct {
		change func(in string, o *Options)
		want   string
	}{
		"sortie": {func(in string, o *Options) { o.Out = in }, same},
		"sortie, casse": {func(in string, o *Options) {
			o.Out = filepath.Join(filepath.Dir(in), "ENTREE") + string(filepath.Separator) + "."
		}, same},
		"traités": {func(in string, o *Options) { o.Done = in }, "Le dossier « Traités » doit être différent du dossier d'entrée."},
		"erreurs": {func(in string, o *Options) { o.Errors = in }, "Le dossier « Erreurs » doit être différent du dossier d'entrée."},
		"fichier dans la sortie": {func(in string, o *Options) { file(in, o); o.Out = in },
			"Le fichier à convertir est dans le dossier de sortie : sortez-le de ce dossier avant de le convertir."},
		"fichier dans Traités": {func(in string, o *Options) { file(in, o); o.Done = in },
			"Le fichier à convertir est dans le dossier « Traités » : sortez-le de ce dossier avant de le convertir."},
		"fichier dans Erreurs": {func(in string, o *Options) { file(in, o); o.Errors = in },
			"Le fichier à convertir est dans le dossier « Erreurs » : sortez-le de ce dossier avant de le convertir."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			c.change(in, &o)
			_, err := Execute(context.Background(), o)
			if err == nil || err.Error() != c.want {
				t.Errorf("erreur %v, attendu %q", err, c.want)
			}
			wantNames(t, in, "a.jpg")
			wantNames(t, filepath.Dir(in), "entree") // rien n'a été créé
		})
	}

	const outIsDone = "Le dossier de sortie doit être différent du dossier « Traités »."
	const outIsErrors = "Le dossier de sortie doit être différent du dossier « Erreurs »."
	for want, change := range map[string]func(o *Options){
		outIsDone:   func(o *Options) { o.Done = strings.ToUpper(o.Out) },
		outIsErrors: func(o *Options) { o.Errors = filepath.Join(o.Out, "x", "..") },
	} {
		t.Run(want, func(t *testing.T) {
			in, o := dirs(t)
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			change(&o)
			_, err := Execute(context.Background(), o)
			if err == nil || err.Error() != want {
				t.Errorf("erreur %v, attendu %q", err, want)
			}
			wantNames(t, in, "a.jpg")
			wantNames(t, filepath.Dir(in), "entree")
		})
	}

	// Windows écrirait dans un appareil, pas dans un fichier.
	for _, name := range []string{"nul", "CON", "Prn.csv", "aux.suivi.csv", "com1", "LPT9.csv", "nul .csv"} {
		t.Run("suivi "+name, func(t *testing.T) {
			in, o := dirs(t)
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			for _, path := range []string{name, filepath.Join(filepath.Dir(in), name)} {
				o.Report = path
				_, err := Execute(context.Background(), o)
				if want := "Le fichier de suivi ne peut pas porter le nom réservé " + name + "."; err == nil || err.Error() != want {
					t.Errorf("%s : erreur %v, attendu %q", path, err, want)
				}
			}
			wantNames(t, filepath.Dir(in), "entree")
		})
	}

	t.Run("dossier absent", func(t *testing.T) {
		in, o := dirs(t)
		missing := filepath.Join(in, "absent")
		o.In = []string{missing}
		_, err := Execute(context.Background(), o)
		if want := "Fichier ou dossier introuvable : " + missing; err == nil || err.Error() != want {
			t.Errorf("erreur %v, attendu %q", err, want)
		}
		wantNames(t, filepath.Dir(in), "entree")
	})
}

// Un seul dossier pour les originaux convertis et les autres : permis.
func TestExecuteDoneEgalErrors(t *testing.T) {
	in, o := dirs(t)
	o.Errors = o.Done
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))
	execute(t, o)
	wantNames(t, o.Done, "a.jpg", "notes.docx")
}

// L'aperçu ne touche à rien, et annonce ce qu'Execute fait ensuite.
func TestPreview(t *testing.T) {
	in, o := dirs(t)
	o.Report = filepath.Join(filepath.Dir(in), "Suivi", "suivi.csv")
	put(t, "petit.jpg", filepath.Join(in, "NOTE 1.jpg"))
	put(t, "scan.png", filepath.Join(in, "NOTE 1 (2).png"))
	put(t, "casse.jpg", filepath.Join(in, "casse.jpg"))
	write(t, filepath.Join(in, "recu.PDF"), photoPDF(t))
	for _, n := range []string{"notes.docx", "sans extension", "README.md", "~$notes.docx"} {
		write(t, filepath.Join(in, n), []byte("x"))
	}
	put(t, "petit.jpg", filepath.Join(in, "sous-dossier", "a.jpg"))
	before := names(t, in)

	convertibles, autres, err := Preview(o)

	if err != nil || convertibles != 4 || autres != 2 {
		t.Errorf("Preview = %d, %d, %v ; attendu 4, 2", convertibles, autres, err)
	}
	wantNames(t, in, before...)
	wantNames(t, filepath.Dir(in), "entree") // rien n'a été créé

	res := execute(t, o)
	converted, unsupportedFiles := 0, 0
	for _, m := range res.Made {
		converted += len(m.Sources)
	}
	for _, s := range res.Skipped {
		if s.Reason == "format non pris en charge" {
			unsupportedFiles++
		} else {
			converted++
		}
	}
	if converted != convertibles || unsupportedFiles != autres {
		t.Errorf("Execute : %d et %d, aperçu %d et %d", converted, unsupportedFiles, convertibles, autres)
	}
}

// Les refus de l'aperçu sont ceux d'Execute.
func TestPreviewRefus(t *testing.T) {
	in, o := dirs(t)
	o.Errors = in
	_, _, err := Preview(o)
	if _, want := Execute(context.Background(), o); err == nil || err.Error() != want.Error() {
		t.Errorf("Preview : %v, Execute : %v", err, want)
	}
	wantNames(t, filepath.Dir(in), "entree")
}

// recorder note les appels à Progress.
func recorder(o *Options) *[][2]int {
	calls := &[][2]int{}
	o.Progress = func(done, total int) { *calls = append(*calls, [2]int{done, total}) }
	return calls
}

// Un appel au début, puis un par original : converti, d'un groupe incomplet,
// d'un format inconnu, ou dont le PDF n'a pas pu être écrit.
func TestExecuteProgression(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "NOTE 1.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "NOTE 1 (2).jpg"))
	put(t, "petit.jpg", filepath.Join(in, "BL.jpg"))
	put(t, "casse.jpg", filepath.Join(in, "BL (2).jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))
	write(t, filepath.Join(in, "README.md"), []byte("x")) // ignoré : non compté
	convertibles, autres, err := Preview(o)
	if err != nil {
		t.Fatal(err)
	}
	total := convertibles + autres
	calls := recorder(&o)

	execute(t, o)

	var want [][2]int
	for done := range total + 1 {
		want = append(want, [2]int{done, total})
	}
	if total != 5 || !slices.Equal(*calls, want) {
		t.Errorf("Progress : %v, attendu %v", *calls, want)
	}
}

func TestExecuteProgressionPDFNonEcrit(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	calls := recorder(&o)
	old := build
	build = func(_ context.Context, _ []pdfout.Source, w io.Writer) (int, error) {
		w.(*trackWriter).err = errors.New("disque plein")
		return 0, errors.New("disque plein")
	}
	t.Cleanup(func() { build = old })

	res := execute(t, o)

	if r := reasons(res)["a.jpg"]; r != notWritten || !slices.Equal(*calls, [][2]int{{0, 1}, {1, 1}}) {
		t.Errorf("raison %q, Progress : %v", r, *calls)
	}
}

// Rien à faire, ou un refus : aucun appel, donc aucune fenêtre.
func TestExecuteProgressionSansAppel(t *testing.T) {
	in, o := dirs(t)
	calls := recorder(&o)
	execute(t, o)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	o.Errors = in
	if _, err := Execute(context.Background(), o); err == nil {
		t.Error("refus attendu")
	}
	if len(*calls) != 0 {
		t.Errorf("Progress : %v, attendu aucun appel", *calls)
	}
}

// Un fichier que l'interruption a laissé en place n'est pas compté.
func TestExecuteProgressionInterrompue(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "b.jpg"))
	ctx, cancel := context.WithCancel(context.Background())
	var calls [][2]int
	o.Progress = func(done, total int) {
		calls = append(calls, [2]int{done, total})
		if done == 1 {
			cancel()
		}
	}
	if _, err := Execute(ctx, o); !errors.Is(err, ErrInterrupted) {
		t.Errorf("erreur %v", err)
	}
	if want := [][2]int{{0, 2}, {1, 2}}; !slices.Equal(calls, want) {
		t.Errorf("Progress : %v, attendu %v", calls, want)
	}
}

func TestExecuteDossierVide(t *testing.T) {
	_, o := dirs(t)
	res := execute(t, o)
	// Des listes vides et non nulles : le JSON donne [] et pas null.
	want := Result{Made: []Made{}, Skipped: []Skipped{}, Warnings: []string{}}
	if !reflect.DeepEqual(res, want) || res.ExitCode() != 0 {
		t.Errorf("Result = %#v", res)
	}
}

func TestExecuteNomsAccentues(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "Lettre n°12 – été.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "L'avoir d'Hélène.jpg"))

	execute(t, o)

	wantNames(t, o.Out, "Lettre n°12 – été.pdf", "L'avoir d'Hélène.pdf")
	wantNames(t, o.Done, "Lettre n°12 – été.jpg", "L'avoir d'Hélène.jpg")
}

func TestExecutePDFRecu(t *testing.T) {
	in, o := dirs(t)
	recu := photoPDF(t)
	write(t, filepath.Join(in, "bon.pdf"), recu)

	res := execute(t, o)

	if !bytes.Equal(read(t, filepath.Join(o.Out, "bon.pdf")), recu) {
		t.Error("le PDF reçu n'a pas été recopié tel quel")
	}
	wantNames(t, o.Done, "bon.pdf")
	wantNames(t, in)
	if len(res.Made) != 1 || res.Made[0].Pages != 1 {
		t.Errorf("Made = %+v", res.Made)
	}
}

func TestExecuteFichiersDeDeuxDossiers(t *testing.T) {
	in, o := dirs(t)
	other := filepath.Join(filepath.Dir(in), "autre")
	a, b := filepath.Join(in, "NOTE.jpg"), filepath.Join(other, "NOTE (2).jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	o.In = []string{a, b, a} // le doublon ne compte qu'une fois

	res := execute(t, o)

	// Deux dossiers différents : jamais réunis.
	wantNames(t, o.Out, "NOTE.pdf", "NOTE (2).pdf")
	wantNames(t, o.Done, "NOTE.jpg", "NOTE (2).jpg")
	if len(res.Made) != 2 || res.ExitCode() != 0 {
		t.Fatalf("Result = %+v", res)
	}
}

func TestExecuteInterrompu(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := Execute(ctx, o)

	if err == nil || err.Error() != "Conversion interrompue." {
		t.Errorf("erreur %v", err)
	}
	wantNames(t, in, "a.jpg", "notes.docx")
	wantNames(t, filepath.Dir(in), "entree") // rien n'a été créé
}

// Disque plein, sortie protégée, antivirus : le PDF ne prend pas son nom final.
func TestExecutePDFNonEcrit(t *testing.T) {
	in, o := dirs(t)
	old := rename
	rename = func(string, string) error { return errors.New("écriture refusée") }
	t.Cleanup(func() { rename = old })
	all := []string{"doc.jpg", "doc (2).jpg"}
	before := map[string][32]byte{}
	for _, n := range all {
		put(t, "petit.jpg", filepath.Join(in, n))
		before[n] = sum(t, filepath.Join(in, n))
	}

	res := execute(t, o)

	wantNames(t, o.Out) // ni PDF ni fichier temporaire
	wantNames(t, o.Errors)
	wantNames(t, o.Done)
	wantNames(t, in, all...)
	for _, n := range all {
		if sum(t, filepath.Join(in, n)) != before[n] {
			t.Errorf("%s a été modifié", n)
		}
	}
	want := []Skipped{
		{File: filepath.Join(in, "doc.jpg"), Reason: "PDF non écrit"},
		{File: filepath.Join(in, "doc (2).jpg"), Reason: "PDF non écrit"},
	}
	if !reflect.DeepEqual(res.Skipped, want) {
		t.Errorf("Skipped = %+v, attendu %+v", res.Skipped, want)
	}
	if len(res.Warnings) != 1 || len(res.Made) != 0 || res.ExitCode() != 1 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
}

// Sur un partage réseau, le retrait peut échouer alors qu'il a eu lieu : la
// copie est alors le seul exemplaire.
func TestMoveIntoRetraitEnErreurMaisFait(t *testing.T) {
	useNames(t)
	forceCopy(t)
	old := remove
	remove = func(path string) error {
		if err := os.Remove(path); err != nil {
			return err
		}
		return errors.New("réseau coupé")
	}
	t.Cleanup(func() { remove = old })
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)

	if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) {
		t.Fatal(err)
	}

	wantNames(t, src)
	wantNames(t, dst, "scan.jpg")
	if sum(t, filepath.Join(dst, "scan.jpg")) != before {
		t.Error("la copie diffère de l'original")
	}
}

// Un PDF ou un TIFF refusé pour ses plafonds a sa propre raison, et va dans « Erreurs ».
func TestExecutePlafonds(t *testing.T) {
	in, o := dirs(t)
	write(t, filepath.Join(in, "a.pdf"), []byte("%PDF-1.5\n9 0 obj<</Type/XRef/Size 1000000/W[1 2 1]>>stream\nendstream endobj\nstartxref\n9\n%%EOF\n"))
	le := binary.LittleEndian
	tif := []byte{'I', 'I', 42, 0, 8, 0, 0, 0}
	for i := range 11 { // 11 pages de 196 millions de pixels
		tif = le.AppendUint16(tif, 2)
		for _, tag := range []uint16{256, 257} {
			tif = le.AppendUint32(le.AppendUint32(le.AppendUint16(le.AppendUint16(tif, tag), 4), 1), 14_000)
		}
		next := uint32(len(tif) + 4)
		if i == 10 {
			next = 0
		}
		tif = le.AppendUint32(tif, next)
	}
	write(t, filepath.Join(in, "b.tif"), tif)

	res := execute(t, o)

	want := map[string]string{"a.pdf": "PDF trop volumineux (trop d'objets)", "b.tif": "TIFF trop grand (plus de 2 milliards de pixels au total)"}
	if got := reasons(res); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %q, attendu %q", got, want)
	}
	wantNames(t, o.Errors, "a.pdf", "b.tif")
}

// Un nom si long que la date n'y tient plus : l'original est rangé quand même, sous un
// nom raccourci. Sinon, chaque lancement en referait un PDF.
func TestExecuteNomTropLong(t *testing.T) {
	in, o := dirs(t)
	name := strings.Repeat("x", 241) + ".jpg"
	put(t, "petit.jpg", filepath.Join(in, name))
	write(t, filepath.Join(o.Done, name), []byte("déjà là"))
	for i := range 2 {
		if res := execute(t, o); len(res.Made) != 1-i || len(res.Warnings) != 0 {
			t.Errorf("lancement %d : %+v", i+1, res)
		}
	}
	wantNames(t, in)
	if got := names(t, o.Out); len(got) != 1 {
		t.Errorf("PDF : %q", got)
	}
	kept := names(t, o.Done)
	if len(kept) != 2 || !regexp.MustCompile(`^x{200,} \(\d{4}-\d\d-\d\d \d\dh\d\dm\d\d\)\.jpg$`).MatchString(kept[0]) && !regexp.MustCompile(`^x{200,} \(\d{4}-\d\d-\d\d \d\dh\d\dm\d\d\)\.jpg$`).MatchString(kept[1]) {
		t.Errorf("Traités : %q", kept)
	}
	if string(read(t, filepath.Join(o.Done, name))) != "déjà là" {
		t.Error("l'ancien fichier a été touché")
	}
}

// Un nom si long que « (2) » n'y tient plus : le PDF sort quand même, sous un nom raccourci.
// Sinon, il serait refusé à chaque lancement.
func TestExecutePDFNomTropLong(t *testing.T) {
	in, o := dirs(t)
	o.Done = ""
	name := strings.Repeat("x", 251)
	put(t, "petit.jpg", filepath.Join(in, name+".jpg"))
	write(t, filepath.Join(o.Out, name+".pdf"), []byte("déjà là"))
	for i := range 2 {
		if res := execute(t, o); len(res.Made) != 1 || res.ExitCode() != 0 {
			t.Errorf("lancement %d : %+v", i+1, res)
		}
	}
	wantNames(t, o.Out, name+".pdf", name[:247]+" (2).pdf", name[:247]+" (3).pdf")
	if string(read(t, filepath.Join(o.Out, name+".pdf"))) != "déjà là" {
		t.Error("l'ancien PDF a été touché")
	}
}

// Une espace avant l'extension : le PDF ne s'appelle pas « .pdf », un nom que le programme
// et Linux tiennent pour caché.
func TestExecuteNomVide(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, " .jpg"))
	if res := execute(t, o); res.ExitCode() != 0 {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, o.Out, "sans nom.pdf")
	wantNames(t, o.Done, " .jpg")
}

func TestFitName(t *testing.T) {
	// Des octets hors UTF-8 (Linux) ne sont pas remplacés.
	for stem, want := range map[string]string{"M\xfcller": "M\xfcller (2).pdf", strings.Repeat("\xfc", 255): strings.Repeat("\xfc", 247) + " (2).pdf"} {
		if got := fitName(stem, " (2).pdf"); got != want {
			t.Errorf("%q donne %q", stem, got)
		}
	}
	end := " (2026-12-22 15h04m05).jpg"
	for _, stem := range []string{"court", strings.Repeat("x", 250), strings.Repeat("é", 120), strings.Repeat("🚚", 63)} {
		got := fitName(stem, end)
		kept := strings.TrimSuffix(got, end)
		if nameSize(got) > 255 || !strings.HasPrefix(stem, kept) || kept == "" || nameSize(stem+end) <= 255 && kept != stem {
			t.Errorf("%q donne %q", stem, got)
		}
	}
}

// Un document dont le PDF porterait le nom d'un appareil de Windows reste en place ;
// sans regroupement, « CON (2) » est un nom comme un autre.
func TestExecuteNomDAppareil(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "CON (2).jpg"))
	put(t, "petit.jpg", filepath.Join(in, "Lpt1_p2.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	const reason = "fichier ignoré (nom réservé)"
	res := execute(t, o)
	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"CON (2).jpg": reason, "Lpt1_p2.jpg": reason}) {
		t.Errorf("Skipped = %q", got)
	}
	wantNames(t, o.Out, "a.pdf")
	wantNames(t, in, "CON (2).jpg", "Lpt1_p2.jpg")
	if n, m, err := Preview(o); n != 0 || m != 0 || err != nil {
		t.Errorf("Preview = %d, %d, %v", n, m, err)
	}
	o.Group = false
	execute(t, o)
	wantNames(t, o.Out, "a.pdf", "CON (2).pdf", "Lpt1_p2.pdf")
}
