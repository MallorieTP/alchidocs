package run

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"alchidocs/internal/imgload"
	"alchidocs/internal/linktest"
)

// lock garde le fichier ouvert avec le partage donné jusqu'à l'appel de unlock, au
// plus tard à la fin du test.
func lock(t *testing.T, path string, share uint32) (unlock func()) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	unlock = sync.OnceFunc(func() { windows.CloseHandle(h) })
	t.Cleanup(unlock)
	return unlock
}

const lockedReason = "fichier indisponible (ouvert dans un autre programme ?)"

func TestTemporaireTenu(t *testing.T) {
	t.Run("copie", func(t *testing.T) {
		src, dst := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "a")
		write(t, src, []byte("original"))
		old := verify
		t.Cleanup(func() { verify = old })
		verify = func(tmp string, _ []byte) error {
			lock(t, tmp, windows.FILE_SHARE_READ)
			return windows.ERROR_READ_FAULT
		}
		err := copyThenRemove(src, dst, nil)
		if !errors.Is(err, errLeft) || !errors.Is(err, windows.ERROR_READ_FAULT) {
			t.Fatalf("erreur de lecture et copie restante attendues, obtenu %v", err)
		}
		wantNames(t, filepath.Dir(src), "a")
	})
	t.Run("PDF", func(t *testing.T) {
		in, o := dirs(t)
		put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
		old := rename
		t.Cleanup(func() { rename = old })
		rename = func(src, dst string) error {
			if filepath.Dir(dst) == o.Out {
				lock(t, src, windows.FILE_SHARE_READ)
			}
			return old(src, dst)
		}
		res := execute(t, o)
		if !res.ManualReview || len(res.Stuck) != 1 || len(res.Made) != 0 || len(names(t, o.Out)) != 1 ||
			!strings.Contains(strings.Join(res.Warnings, " "), "a.jpg") {
			t.Fatalf("%+v", res)
		}
		wantNames(t, in, "a.jpg")
	})
}

func TestCopieTemporaireBloqueeArreteLeLot(t *testing.T) {
	for _, dest := range []string{"Traités", "Erreurs", "SetAside"} {
		t.Run(dest, func(t *testing.T) {
			in, o := dirs(t)
			forceCopy(t)
			for _, name := range []string{"doc.jpg", "doc (2).jpg", "suite.jpg"} {
				if dest == "Erreurs" {
					write(t, filepath.Join(in, name), []byte("illisible"))
				} else {
					put(t, "petit.jpg", filepath.Join(in, name))
				}
			}
			old := verify
			t.Cleanup(func() { verify = old })
			verify = func(tmp string, digest []byte) error {
				if err := old(tmp, digest); err != nil {
					t.Fatal(err)
				}
				lock(t, tmp, windows.FILE_SHARE_READ)
				return nil
			}
			var res Result
			if dest == "SetAside" {
				var err error
				res, err = SetAside(o, []string{filepath.Join(in, "doc.jpg"), filepath.Join(in, "doc (2).jpg")}, "raison")
				if err != nil {
					t.Fatal(err)
				}
			} else {
				res = execute(t, o)
			}
			dir, kept := o.Errors, res.Stuck
			if dest == "Traités" {
				dir, kept = o.Done, res.Unmoved
			}
			temps, err := filepath.Glob(filepath.Join(dir, tempPattern))
			if err != nil || len(temps) != 1 || !res.ManualReview || res.ExitCode() != 1 {
				t.Fatalf("temporaires %v, %v, %+v", temps, err, res)
			}
			warnings := strings.Join(res.Warnings, " ")
			if !strings.Contains(warnings, filepath.Base(temps[0])) {
				t.Fatalf("copie oubliée : %s", warnings)
			}
			for i, name := range []string{"doc.jpg", "doc (2).jpg"} {
				if len(kept) != 2 || kept[i].Path != filepath.Join(in, name) || !strings.Contains(warnings, name) {
					t.Fatalf("page oubliée : %s, %+v", name, res)
				}
			}
			wantNames(t, in, "doc.jpg", "doc (2).jpg", "suite.jpg")
			wantNames(t, dir, filepath.Base(temps[0]))
		})
	}
}

// Une page ouverte ailleurs, par un programme qui en permet le retrait, est rangée avec son
// document : une page laissée seule ferait un PDF de plus au lancement suivant.
func TestPageOuverteAilleursRangee(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	path := filepath.Join(in, "doc (2).jpg")
	put(t, "petit.jpg", path)
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	res := execute(t, o)
	windows.CloseHandle(h)

	if res.ExitCode() != 0 || res.ManualReview {
		t.Errorf("%+v", res)
	}
	wantNames(t, in)
	wantNames(t, o.Done, "doc.jpg", "doc (2).jpg")
	wantNames(t, o.Out, "doc.pdf")
}

// Le nom désigne un autre fichier entre le relevé et l'ouverture, par un lien ou un second nom :
// cet autre fichier n'est ni retiré, ni copié, ni laissé verrouillé.
func TestAutreFichierAvantLOuverture(t *testing.T) {
	for name, point := range map[string]func(t *testing.T, target, path string){
		"lien": func(t *testing.T, target, path string) { linktest.Symlink(t, target, path) },
		"second nom": func(t *testing.T, target, path string) {
			if err := os.Link(target, path); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			path, other := filepath.Join(src, "a.jpg"), filepath.Join(src, "autre.jpg")
			write(t, path, []byte("original"))
			write(t, other, []byte("autre fichier"))
			old := openSource
			t.Cleanup(func() { openSource = old })
			openSource = func(p string) (*os.File, bool, error) {
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				point(t, other, p)
				return old(p)
			}

			// Windows refuse d'ouvrir certains liens : l'erreur est alors la sienne.
			if err := copyThenRemove(path, filepath.Join(dst, "a.jpg"), nil); err == nil ||
				name == "second nom" && !errors.Is(err, errChanged) {
				t.Errorf("erreur %v", err)
			}

			wantNames(t, dst)
			wantNames(t, src, "a.jpg", "autre.jpg")
			if string(read(t, other)) != "autre fichier" {
				t.Error("l'autre fichier doit rester intact")
			}
			h, err := windows.CreateFile(windows.StringToUTF16Ptr(other), windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE,
				0, nil, windows.OPEN_EXISTING, 0, 0)
			if err != nil {
				t.Fatalf("autre fichier encore tenu : %v", err)
			}
			windows.CloseHandle(h)
		})
	}
}

// Un temporaire déjà retiré par un autre programme ne laisse rien : le lot continue.
func TestTemporaireDejaRetire(t *testing.T) {
	in, o := dirs(t)
	for _, name := range []string{"a.jpg", "b.jpg"} {
		put(t, "petit.jpg", filepath.Join(in, name))
	}
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(src, dst string) error {
		if dst == filepath.Join(o.Out, "a.pdf") {
			if err := os.Remove(src); err != nil {
				t.Fatal(err)
			}
		}
		return old(src, dst)
	}

	if res := execute(t, o); res.ManualReview {
		t.Errorf("%+v", res)
	}
	wantNames(t, in, "a.jpg")
	wantNames(t, o.Out, "b.pdf")
}

// La copie publiée est remplacée par un fichier de même contenu, sans la marque « venu
// d'Internet » : l'original, seul marqué, reste.
func TestCopieRemplaceeSansMarque(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	src, dst := filepath.Join(in, "a.jpg"), filepath.Join(o.Done, "a.jpg")
	other := filepath.Join(t.TempDir(), "a.jpg")
	put(t, "petit.jpg", src)
	put(t, "petit.jpg", other)
	markZone(src, 3)
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(a, b string) error {
		err := old(a, b)
		if err == nil && b == dst {
			err = os.Rename(other, dst)
		}
		return err
	}

	if res := execute(t, o); !res.ManualReview {
		t.Errorf("%+v", res)
	}
	if zoneOf(src) != 3 {
		t.Error("original marqué perdu")
	}
}

// Essayer un lien ne dépend pas du fichier qu'il désigne, même tenu par un programme.
func TestProbeMoveLien(t *testing.T) {
	target, link := filepath.Join(t.TempDir(), "cible.jpg"), filepath.Join(t.TempDir(), "lien.jpg")
	write(t, target, []byte("cible"))
	linktest.Symlink(t, target, link)
	lock(t, target, windows.FILE_SHARE_READ)

	if err := probeMove(link); err != nil {
		t.Errorf("lien : %v", err)
	}
	if err := probeMove(target); !inUse(err) {
		t.Errorf("cible : %v", err)
	}
}

func TestEcriturePendantCopie(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "a")
	write(t, src, []byte("original"))
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	p := windows.StringToUTF16Ptr(src)
	writer := func() (windows.Handle, error) {
		return windows.CreateFile(p, windows.GENERIC_WRITE, share, nil, windows.OPEN_EXISTING, 0, 0)
	}
	// Tenu sans permettre le retrait : aucune copie n'est commencée.
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = copyThenRemove(src, dst, nil)
	windows.CloseHandle(h)
	if !inUse(err) {
		t.Fatalf("fichier tenu attendu, obtenu %v", err)
	}
	wantNames(t, filepath.Dir(dst))
	checked := false
	afterCopy(t, func() {
		checked = true
		h, err := writer()
		if err == nil {
			windows.CloseHandle(h)
		}
		if !inUse(err) {
			t.Errorf("écriture non bloquée : %v", err)
		}
	})
	if err := copyThenRemove(src, dst, nil); err != nil || !checked || string(read(t, dst)) != "original" {
		t.Fatalf("copie non protégée : %v", err)
	}
	wantNames(t, filepath.Dir(src))
}

func TestExecuteFichierVerrouille(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "b.jpg"))
	write(t, filepath.Join(in, "c.pdf"), photoPDF(t))
	lock(t, filepath.Join(in, "a.jpg"), 0) // accès exclusif
	lock(t, filepath.Join(in, "c.pdf"), 0)

	res := execute(t, o)

	wantNames(t, o.Out, "b.pdf")
	wantNames(t, o.Done, "b.jpg")
	wantNames(t, o.Errors)
	wantNames(t, in, "a.jpg", "c.pdf")
	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"a.jpg": lockedReason, "c.pdf": lockedReason}) {
		t.Errorf("Skipped = %q", got)
	}
	// Aucun déplacement n'est tenté : pas d'avertissement.
	if len(res.Warnings) != 0 || res.ExitCode() != 1 {
		t.Errorf("code %d, Warnings = %q", res.ExitCode(), res.Warnings)
	}
}

// Une page tenue par un autre programme : le document reste entier, et le
// lancement suivant le convertit en entier.
func TestExecutePageVerrouilleePuisLibre(t *testing.T) {
	in, o := reportDirs(t)
	first, second := filepath.Join(in, "v.jpg"), filepath.Join(in, "v (2).jpg")
	put(t, "petit.jpg", first)
	put(t, "scan.png", second)
	before := [2][32]byte{sum(t, first), sum(t, second)}
	unlock := lock(t, second, 0)
	convertibles, autres, err := Preview(o)
	if convertibles != 2 || autres != 0 || err != nil {
		t.Errorf("Preview = %d, %d, %v", convertibles, autres, err)
	}

	res := execute(t, o)

	const left = "document laissé en place : v (2).jpg est indisponible"
	want := []Skipped{{File: first, Reason: left}, {File: second, Reason: lockedReason}}
	if !reflect.DeepEqual(res.Skipped, want) || len(res.Made) != 0 || len(res.Warnings) != 0 || res.ExitCode() != 1 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
	wantNames(t, in, "v.jpg", "v (2).jpg")
	wantNames(t, o.Out)
	wantNames(t, o.Done)
	wantNames(t, o.Errors)
	const date = "2026-12-22 14:05:09"
	if got := rows(t, o.Report)[1:]; !reflect.DeepEqual(got, [][]string{
		{date, "non_converti", first, "", "", left},
		{date, "non_converti", second, "", "", lockedReason},
	}) {
		t.Errorf("suivi : %q", got)
	}
	data, err := json.Marshal(res)
	if err != nil || !strings.Contains(string(data), `"reason":"`+left+`"`) || !strings.Contains(string(data), `"reason":"`+lockedReason+`"`) {
		t.Errorf("JSON : %s, %v", data, err)
	}

	unlock()
	res = execute(t, o)

	if len(res.Made) != 1 || res.Made[0].Pages != 2 || res.ExitCode() != 0 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
	wantNames(t, o.Out, "v.pdf")
	if n := pageCount(t, filepath.Join(o.Out, "v.pdf")); n != 2 {
		t.Errorf("%d pages, attendu 2", n)
	}
	wantNames(t, in)
	wantNames(t, o.Done, "v.jpg", "v (2).jpg")
	if after := [2][32]byte{sum(t, filepath.Join(o.Done, "v.jpg")), sum(t, filepath.Join(o.Done, "v (2).jpg"))}; after != before {
		t.Error("un original a changé")
	}
}

// Une page abîmée ne fait pas partir le document tant qu'une autre est
// indisponible, quel que soit leur ordre ; deux pages indisponibles gardent
// chacune leur raison.
func TestExecutePagesAbimeeEtVerrouillee(t *testing.T) {
	for name, c := range map[string]struct{ broken, locked string }{
		"abîmée d'abord":      {"v.jpg", "v (2).jpg"},
		"verrouillée d'abord": {"v (2).jpg", "v.jpg"},
	} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			put(t, "casse.jpg", filepath.Join(in, c.broken))
			for _, n := range []string{c.locked, "v (3).jpg"} {
				put(t, "petit.jpg", filepath.Join(in, n))
				lock(t, filepath.Join(in, n), 0)
			}

			res := execute(t, o)

			want := map[string]string{
				c.broken:    "document laissé en place : " + c.locked + " est indisponible",
				c.locked:    lockedReason,
				"v (3).jpg": lockedReason,
			}
			if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Warnings) != 0 || res.ExitCode() != 1 {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
			wantNames(t, in, "v.jpg", "v (2).jpg", "v (3).jpg")
			wantNames(t, o.Errors)
			wantNames(t, o.Out)
		})
	}
}

// Un fichier encore en cours de copie peut être à la fois tenu et trop lourd.
func TestExecuteFichierLourdVerrouille(t *testing.T) {
	old := maxFileSize
	maxFileSize = 10
	t.Cleanup(func() { maxFileSize = old })
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	lock(t, filepath.Join(in, "a.jpg"), 0)

	res := execute(t, o)

	if got := reasons(res)["a.jpg"]; got != lockedReason || len(res.Warnings) != 0 {
		t.Errorf("%+v", res)
	}
	wantNames(t, in, "a.jpg")
}

// Trop lourd en tout, un document dont une page est tenue ailleurs reste en place aussi,
// même quand rien ne serait rangé.
func TestExecuteDocumentLourdVerrouille(t *testing.T) {
	old := imgload.DocumentCap
	imgload.DocumentCap = 10
	t.Cleanup(func() { imgload.DocumentCap = old })
	for _, kept := range []string{"rien", "traités", "traités et erreurs"} {
		in, o := dirs(t)
		if kept != "rien" {
			o.Done = "" // aucun essai avant la lecture
		}
		if kept == "traités et erreurs" {
			o.Errors = "" // ni après
		}
		put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
		put(t, "petit.jpg", filepath.Join(in, "a (2).jpg"))
		unlock := lock(t, filepath.Join(in, "a.jpg"), 0)

		res := execute(t, o)

		if got := reasons(res)["a.jpg"]; got != lockedReason || len(res.Skipped) != 2 || len(res.Warnings) != 0 {
			t.Errorf("%+v", res)
		}
		wantNames(t, in, "a.jpg", "a (2).jpg")
		unlock()
	}
}

// Une page ouverte ailleurs se lit, mais ne peut pas être rangée : le document
// reste entier, quel que soit l'état de l'autre page, et le lancement suivant le
// traite en entier.
func TestExecutePageOuverteAilleurs(t *testing.T) {
	for name, c := range map[string]struct {
		fixture, other string // l'autre page
		data           []byte // si fixture est vide
		made           int    // PDF du second lancement
	}{
		"autre page bonne":      {"scan.png", "v (2).png", nil, 1},
		"autre page abîmée":     {"casse.jpg", "v (2).jpg", nil, 0},
		"autre page, PDF abîmé": {"", "v (2).pdf", []byte("%PDF-1.7\nabîmé"), 0}, // connu à la fabrication seulement
	} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			first := filepath.Join(in, "v.jpg")
			put(t, "petit.jpg", first)
			if c.fixture != "" {
				put(t, c.fixture, filepath.Join(in, c.other))
			} else {
				write(t, filepath.Join(in, c.other), c.data)
			}
			before := [2][32]byte{sum(t, first), sum(t, filepath.Join(in, c.other))}
			unlock := lock(t, first, windows.FILE_SHARE_READ)
			if convertibles, autres, err := Preview(o); convertibles != 2 || autres != 0 || err != nil {
				t.Errorf("Preview = %d, %d, %v", convertibles, autres, err)
			}

			res := execute(t, o)

			want := map[string]string{"v.jpg": lockedReason, c.other: "document laissé en place : v.jpg est indisponible"}
			if got := reasons(res); !reflect.DeepEqual(got, want) || len(res.Made) != 0 || len(res.Warnings) != 0 || res.ExitCode() != 1 {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
			wantNames(t, in, "v.jpg", c.other)
			for _, dir := range []string{o.Out, o.Done, o.Errors} {
				wantNames(t, dir)
			}

			unlock()
			res = execute(t, o)

			wantNames(t, in)
			if len(res.Made) != c.made || len(res.Warnings) != 0 || res.ExitCode() != 1-c.made {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
			tidied, empty := o.Errors, o.Done
			if c.made == 1 {
				tidied, empty = o.Done, o.Errors
				wantNames(t, o.Out, "v.pdf")
				if n := pageCount(t, filepath.Join(o.Out, "v.pdf")); n != 2 {
					t.Errorf("%d pages, attendu 2", n)
				}
			} else {
				wantNames(t, o.Out)
			}
			wantNames(t, tidied, "v.jpg", c.other)
			wantNames(t, empty)
			if after := [2][32]byte{sum(t, filepath.Join(tidied, "v.jpg")), sum(t, filepath.Join(tidied, c.other))}; after != before {
				t.Error("un original a changé")
			}
		})
	}
}

// Tenu dès le début : rien n'est lu. Libéré pendant les lectures, un fichier qui
// n'a pas changé n'empêche rien ; pris pendant les lectures, il est vu ensuite.
func TestExecuteEssaiAvantEtApresLecture(t *testing.T) {
	in, o := dirs(t)
	path := filepath.Join(in, "v.jpg")
	put(t, "petit.jpg", path)
	put(t, "petit.jpg", filepath.Join(in, "v (2).jpg"))
	held := map[string]string{"v.jpg": lockedReason, "v (2).jpg": "document laissé en place : v.jpg est indisponible"}
	unlock := lock(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
	files := afterRead(t, "", nil)

	res := execute(t, o)

	if got := reasons(res); len(*files) != 0 || !reflect.DeepEqual(got, held) || res.ExitCode() != 1 {
		t.Errorf("lus : %q ; code %d, %+v", *files, res.ExitCode(), res)
	}

	unlock()
	afterRead(t, "v (2).jpg", func() { unlock = lock(t, path, windows.FILE_SHARE_READ) })
	res = execute(t, o)

	if got := reasons(res); len(*files) != 2 || !reflect.DeepEqual(got, held) || res.ExitCode() != 1 {
		t.Errorf("lus : %q ; code %d, %+v", *files, res.ExitCode(), res)
	}
	wantNames(t, in, "v.jpg", "v (2).jpg")
	wantNames(t, o.Out)

	unlock()
	if res = execute(t, o); len(res.Made) != 1 || res.ExitCode() != 0 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
}

// L'essai ne vaut que pour un fichier qui serait déplacé : sans le dossier qui le
// recevrait, une page ouverte ailleurs est traitée comme une autre.
func TestExecutePageOuverteAilleursSansRangement(t *testing.T) {
	for name, c := range map[string]struct {
		done, errors bool
		fixture      string
		code         int
	}{
		"aucun dossier":                {false, false, "petit.jpg", 0},
		"Erreurs seul, document bon":   {false, true, "petit.jpg", 0},
		"Traités seul, document abîmé": {true, false, "casse.jpg", 1},
	} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			if !c.done {
				o.Done = ""
			}
			if !c.errors {
				o.Errors = ""
			}
			put(t, "petit.jpg", filepath.Join(in, "v.jpg"))
			put(t, c.fixture, filepath.Join(in, "v (2).jpg"))
			lock(t, filepath.Join(in, "v.jpg"), windows.FILE_SHARE_READ)

			res := execute(t, o)

			if len(res.Made) != 1-c.code || res.ExitCode() != c.code || len(res.Warnings) != 0 {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
			if c.code == 1 && reasons(res)["v (2).jpg"] != unreadable {
				t.Errorf("Skipped = %q", reasons(res))
			}
			wantNames(t, in, "v.jpg", "v (2).jpg")
		})
	}
}

// forceProbe remplace l'essai de déplacement par ce résultat.
func forceProbe(t *testing.T, err error) {
	t.Helper()
	old := probe
	probe = func(string) error { return err }
	t.Cleanup(func() { probe = old })
}

// Un fichier occupé bloque la conversion. Un refus de droits bloque seulement
// le rangement. Les autres erreurs de l'essai laissent tenter le déplacement.
func TestExecuteResultatDeLEssai(t *testing.T) {
	for err, blocked := range map[error]bool{
		windows.ERROR_SHARING_VIOLATION: true,
		windows.ERROR_LOCK_VIOLATION:    true,
		windows.ERROR_ACCESS_DENIED:     false,
		windows.ERROR_FILE_NOT_FOUND:    false,
	} {
		t.Run(err.Error(), func(t *testing.T) {
			forceProbe(t, err)
			in, o := dirs(t)
			put(t, "petit.jpg", filepath.Join(in, "v.jpg"))
			put(t, "scan.png", filepath.Join(in, "v (2).png"))

			res := execute(t, o)

			if blocked {
				if len(res.Made) != 0 || reasons(res)["v.jpg"] != lockedReason || res.ExitCode() != 1 {
					t.Errorf("code %d, %+v", res.ExitCode(), res)
				}
				wantNames(t, in, "v.jpg", "v (2).png")
			} else if err == windows.ERROR_ACCESS_DENIED {
				if len(res.Made) != 1 || res.Made[0].Pages != 2 || len(res.Warnings) != 1 ||
					len(res.Unmoved) != 2 || res.ExitCode() != 1 || res.ManualReview {
					t.Errorf("code %d, %+v", res.ExitCode(), res)
				}
				wantNames(t, in, "v.jpg", "v (2).png")
				wantNames(t, o.Done)
				wantNames(t, o.Out, "v.pdf")
			} else if len(res.Made) != 1 || res.Made[0].Pages != 2 || res.ExitCode() != 0 {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
		})
	}
}

// Un vrai dossier dont on n'a pas le droit de retirer les fichiers : le PDF est
// fait, les originaux restent, un avertissement le dit.
func TestExecuteSansDroitDeDeplacer(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "v.jpg"))
	put(t, "scan.png", filepath.Join(in, "v (2).png"))
	first, second := filepath.Join(in, "v.jpg"), filepath.Join(in, "v (2).png")
	before := [2][32]byte{sum(t, first), sum(t, second)}
	denyMove(t, first, second)

	res := execute(t, o)

	want := []string{"PDF créé, mais v.jpg n'a pas pu être rangé."}
	if len(res.Made) != 1 || res.Made[0].Pages != 2 || len(res.Skipped) != 0 || !reflect.DeepEqual(res.Warnings, want) || res.ExitCode() != 1 {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
	wantNames(t, o.Out, "v.pdf")
	wantNames(t, in, "v.jpg", "v (2).png")
	wantNames(t, o.Done) // ni copie, ni fichier temporaire
	if after := [2][32]byte{sum(t, first), sum(t, second)}; after != before {
		t.Error("un original a changé")
	}
}

// countCopies compte les copies faites jusqu'au bout, relues.
func countCopies(t *testing.T) *int {
	t.Helper()
	n, old := 0, verify
	verify = func(path string, want []byte) error { n++; return old(path, want) }
	t.Cleanup(func() { verify = old })
	return &n
}

// Un original qui ne pourra pas être retiré n'est pas copié pour rien : il peut peser
// plusieurs gigaoctets, et la surveillance y revient à chaque regard.
func TestMoveIntoSansCopieInutile(t *testing.T) {
	for name, block := range map[string]func(t *testing.T, path string){
		"ouvert ailleurs": func(t *testing.T, path string) { lock(t, path, windows.FILE_SHARE_READ) },
		"sans le droit":   func(t *testing.T, path string) { denyMove(t, path) },
	} {
		t.Run(name, func(t *testing.T) {
			copies := countCopies(t)
			src, dst := t.TempDir(), t.TempDir()
			path := filepath.Join(src, "film.mp4")
			write(t, path, []byte("film"))
			block(t, path)

			if err := moveInto(path, dst, nil); err == nil {
				t.Error("erreur attendue")
			}

			if *copies != 0 {
				t.Errorf("%d copie faite pour rien", *copies)
			}
			wantNames(t, src, "film.mp4")
			wantNames(t, dst)
		})
	}
}

// Un format inconnu ouvert ailleurs reste en place, comme un document, sans être copié ; il
// part dans « Erreurs » dès qu'il est libre.
func TestExecuteFormatInconnuOuvertAilleurs(t *testing.T) {
	copies := countCopies(t)
	in, o := dirs(t)
	path := filepath.Join(in, "film.mp4")
	write(t, path, []byte("film"))
	unlock := lock(t, path, windows.FILE_SHARE_READ)

	res := execute(t, o)

	if got := reasons(res); got["film.mp4"] != lockedReason || len(res.Warnings) != 0 || len(res.Stuck) != 0 || *copies != 0 {
		t.Errorf("%d copies, %+v", *copies, res)
	}
	wantNames(t, in, "film.mp4")
	wantNames(t, o.Errors)

	unlock()
	if got := reasons(execute(t, o)); got["film.mp4"] != unsupported {
		t.Errorf("libre : %q", got)
	}
	wantNames(t, o.Errors, "film.mp4")
}

// Sans le droit de le retirer, un fichier refusé reste aussi, et le résultat le dit à part.
func TestExecuteRefuseSansDroitDeDeplacer(t *testing.T) {
	copies := countCopies(t)
	in, o := dirs(t)
	put(t, "casse.jpg", filepath.Join(in, "a.jpg"))
	write(t, filepath.Join(in, "film.mp4"), []byte("film"))
	denyMove(t, filepath.Join(in, "a.jpg"), filepath.Join(in, "film.mp4"))

	res := execute(t, o)

	want := map[string]string{"a.jpg": unreadable, "film.mp4": unsupported}
	if !reflect.DeepEqual(reasons(res), want) || len(res.Warnings) != 2 || len(res.Unmoved) != 0 || *copies != 0 {
		t.Errorf("%d copies, %+v", *copies, res)
	}
	if len(res.Stuck) != 2 || filepath.Base(res.Stuck[0].Path) != "film.mp4" || res.Stuck[0].Info.Size() != 4 {
		t.Errorf("Stuck = %+v", res.Stuck)
	}
	wantNames(t, in, "a.jpg", "film.mp4")
	wantNames(t, o.Errors)
}

// « Erreurs » est sur un autre disque, et l'on peut y déposer sans rien y renommer : la copie
// y reste, sous son nom provisoire. L'arrêt signale l'original et la copie à vérifier.
func TestExecuteErreursDepotSeul(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	write(t, filepath.Join(in, "film.mp4"), []byte("film"))
	mkdir(t, o.Errors)
	const everyone = "*S-1-1-0"
	if out, err := exec.Command("icacls", o.Errors, "/deny", everyone+":(OI)(CI)(DE,DC)").CombinedOutput(); err != nil {
		t.Skipf("%v : %s", err, out)
	}
	t.Cleanup(func() { exec.Command("icacls", o.Errors, "/remove:d", everyone, "/T").Run() })

	res := execute(t, o)

	files := names(t, o.Errors)
	if !res.ManualReview || len(res.Stuck) != 1 || len(res.Warnings) != 2 || len(files) != 1 ||
		!strings.Contains(res.Warnings[0], "film.mp4") || !strings.Contains(res.Warnings[1], files[0]) {
		t.Errorf("%+v", res)
	}
	wantNames(t, in, "film.mp4")
}

// denyMove retire jusqu'à la fin du test le droit de déplacer ces fichiers d'un
// même dossier d'essai ; le test est sauté si le poste ne le permet pas.
func denyMove(t *testing.T, files ...string) {
	t.Helper()
	if _, err := exec.LookPath("icacls"); err != nil {
		t.Skip("icacls est introuvable sur ce poste.")
	}
	const everyone = "*S-1-1-0"
	paths := append([]string{filepath.Dir(files[0])}, files...)
	t.Cleanup(func() { // avant l'effacement du dossier d'essai
		for _, p := range paths {
			if out, err := exec.Command("icacls", p, "/remove:d", everyone).CombinedOutput(); err != nil {
				t.Errorf("droits non rétablis sur %s : %v, %s", p, err, out)
			}
		}
	})
	for _, p := range paths {
		if out, err := exec.Command("icacls", p, "/deny", everyone+":(DE,DC)").CombinedOutput(); err != nil {
			t.Skipf("Le refus n'a pas pu être posé sur ce poste : %v, %s", err, out)
		}
	}
	for _, f := range files {
		if err := probeMove(f); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Skipf("Le refus est sans effet sur ce poste : %v", err)
		}
	}
}

// Go enlève l'attribut « lecture seule » pour retirer un fichier : si le retrait
// est refusé quand même, l'original doit le retrouver.
func TestMoveIntoLectureSeuleRetraitRefuse(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	put(t, "petit.jpg", path)
	setAttributes(t, path, readOnlyHidden)
	before := sum(t, path)
	denyMove(t, path)

	if err := moveInto(path, dst, nil); err == nil {
		t.Error("erreur attendue")
	}

	if got := attributes(t, path) & readOnlyHidden; got != readOnlyHidden || sum(t, path) != before {
		t.Errorf("attributs de l'original %#x, attendu %#x", got, readOnlyHidden)
	}
	wantNames(t, src, "scan.jpg")
	wantNames(t, dst)
}

// L'essai ne change ni le contenu, ni la date, ni les attributs.
func TestProbeMoveNeToucheARien(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jpg")
	put(t, "petit.jpg", path)
	old := time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	setAttributes(t, path, readOnlyHidden)
	before, attrs := sum(t, path), attributes(t, path)

	if err := probeMove(path); err != nil {
		t.Errorf("un fichier libre en lecture seule peut être rangé : %v", err)
	}

	info, err := os.Stat(path)
	if err != nil || !info.ModTime().Equal(old) || attributes(t, path) != attrs || sum(t, path) != before {
		t.Errorf("fichier modifié (%v)", err)
	}
	if err := probeMove(path + ".absent"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("fichier absent : %v", err)
	}
	wantNames(t, filepath.Dir(path), "a.jpg")
}

// Le fichier est pris par un autre programme après l'essai : le PDF est gardé,
// l'original reste en place et aucune copie n'est commencée.
func TestExecuteRangementImpossible(t *testing.T) {
	forceProbe(t, nil)
	in, o := dirs(t)
	path := filepath.Join(in, "a.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)
	lock(t, path, windows.FILE_SHARE_READ)

	res := execute(t, o)

	wantNames(t, o.Out, "a.pdf")
	wantNames(t, o.Done)
	wantNames(t, in, "a.jpg")
	if sum(t, path) != before {
		t.Error("a.jpg a été modifié")
	}
	if want := []string{"PDF créé, mais a.jpg n'a pas pu être rangé."}; !reflect.DeepEqual(res.Warnings, want) {
		t.Errorf("Warnings = %q, attendu %q", res.Warnings, want)
	}
	if res.ExitCode() != 1 || len(res.Made) != 1 || res.ManualReview || len(res.Unmoved) != 1 || res.Unmoved[0].Path != path {
		t.Errorf("code %d, %+v", res.ExitCode(), res)
	}
}

// volume rend le numéro de série du volume où se trouve vraiment ce dossier, même
// atteint par une jonction.
func volume(t *testing.T, dir string) uint32 {
	t.Helper()
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		t.Fatal(err)
	}
	return info.VolumeSerialNumber
}

// otherVolume crée un dossier d'essai sur le disque donné par ALCHIDOCS_ESSAI_AUTRE_DISQUE,
// effacé à la fin. Sans cette variable, l'essai est sauté : il n'écrit sur aucun autre
// disque sans y être invité.
func otherVolume(t *testing.T) string {
	t.Helper()
	parent := os.Getenv("ALCHIDOCS_ESSAI_AUTRE_DISQUE")
	if parent == "" {
		t.Skip("écrit sur un autre disque : donnez-y un dossier dans ALCHIDOCS_ESSAI_AUTRE_DISQUE pour lancer cet essai")
	}
	if volume(t, parent) == volume(t, t.TempDir()) {
		t.Fatalf("%s est sur le même disque que le dossier temporaire", parent)
	}
	dir, err := os.MkdirTemp(parent, "alchidocs-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// Entre deux disques, le renommage doit échouer : seule la copie vérifiée a le
// droit de retirer un original.
func TestMoveIntoVraiSecondDisque(t *testing.T) {
	other := otherVolume(t)
	t.Logf("essai entre %s et %s", filepath.VolumeName(t.TempDir()), other)
	path := filepath.Join(t.TempDir(), "scan.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)
	dst := filepath.Join(other, "scan.jpg")

	if err := moveNoReplace(path, dst); !errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) {
		t.Fatalf("moveNoReplace entre deux disques : %v, attendu un échec", err)
	}
	if sum(t, path) != before {
		t.Error("l'original a changé")
	}
	wantNames(t, other)

	if err := moveInto(path, other, nil); err != nil {
		t.Fatal(err)
	}
	wantNames(t, other, "scan.jpg")
	if sum(t, dst) != before {
		t.Error("la copie diffère de l'original")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("l'original est toujours là (%v)", err)
	}
}

const readOnlyHidden = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN

func setAttributes(t *testing.T, path string, attrs uint32) {
	t.Helper()
	if err := windows.SetFileAttributes(windows.StringToUTF16Ptr(path), attrs); err != nil {
		t.Fatal(err)
	}
}

func attributes(t *testing.T, path string) uint32 {
	t.Helper()
	attrs, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(path))
	if err != nil {
		t.Fatal(err)
	}
	return attrs
}

// La copie sur un autre disque garde la date et les attributs, et l'original en
// lecture seule est bien retiré.
func TestMoveIntoAttributs(t *testing.T) {
	for name, target := range map[string]func(*testing.T) string{
		"copie forcée":  func(t *testing.T) string { forceCopy(t); return t.TempDir() },
		"second disque": otherVolume,
	} {
		t.Run(name, func(t *testing.T) {
			dst := target(t)
			path := filepath.Join(t.TempDir(), "scan.jpg")
			put(t, "petit.jpg", path)
			before := sum(t, path)
			old := time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
			setAttributes(t, path, readOnlyHidden)

			if err := moveInto(path, dst, nil); err != nil {
				t.Fatal(err)
			}

			moved := filepath.Join(dst, "scan.jpg")
			if got := attributes(t, moved) & readOnlyHidden; got != readOnlyHidden {
				t.Errorf("attributs %#x, attendu %#x", got, readOnlyHidden)
			}
			if info, err := os.Stat(moved); err != nil || !info.ModTime().Equal(old) || sum(t, moved) != before {
				t.Errorf("date ou contenu changé (%v)", err)
			}
			wantNames(t, filepath.Dir(path))
		})
	}
}

// Le retrait échoue : la copie, déjà en lecture seule, est conservée.
func TestMoveIntoAttributsRetraitImpossible(t *testing.T) {
	useNames(t)
	forceCopy(t)
	old := remove
	remove = func(string) error { return errors.New("refusé") }
	t.Cleanup(func() { remove = old })
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "scan.jpg")
	put(t, "petit.jpg", path)
	setAttributes(t, path, readOnlyHidden)

	if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) {
		t.Error("erreur attendue")
	}

	wantNames(t, dst, "scan.jpg")
	if got := attributes(t, path) & readOnlyHidden; got != readOnlyHidden {
		t.Errorf("attributs de l'original %#x", got)
	}
}

// Après un retrait en échec, aucune écriture d’attribut ne doit viser un nom
// dont l’identité est incertaine. Les attributs laissés par le système restent.
func TestMoveIntoAutresAttributsIntacts(t *testing.T) {
	useNames(t)
	const others = windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_TEMPORARY
	for name, c := range map[string]struct{ before, after, want uint32 }{ // after : laissé par le retrait
		"lecture seule enlevée":   {others | windows.FILE_ATTRIBUTE_READONLY, others, others},
		"jamais en lecture seule": {others, others, others},
		"changé entre-temps":      {others, windows.FILE_ATTRIBUTE_ARCHIVE, windows.FILE_ATTRIBUTE_ARCHIVE},
	} {
		t.Run(name, func(t *testing.T) {
			forceCopy(t)
			src, dst := t.TempDir(), t.TempDir()
			path := filepath.Join(src, "scan.jpg")
			put(t, "petit.jpg", path)
			setAttributes(t, path, c.before)
			old := remove
			remove = func(p string) error {
				setAttributes(t, p, c.after)
				return errors.New("refusé")
			}
			t.Cleanup(func() { remove = old })

			if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) {
				t.Error("erreur attendue")
			}

			if got := attributes(t, path); got != c.want {
				t.Errorf("attributs %#x, attendu %#x", got, c.want)
			}
			wantNames(t, dst, "scan.jpg")
		})
	}
}

// Fichier de suivi ouvert dans un tableur : lisible, mais fermé à l'écriture.
func TestSuiviVerrouille(t *testing.T) {
	for name, share := range map[string]uint32{"exclusif": 0, "lecture partagée": windows.FILE_SHARE_READ} {
		t.Run(name, func(t *testing.T) {
			in, o := reportDirs(t)
			put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
			write(t, o.Report, []byte(head))
			lock(t, o.Report, share)

			res := execute(t, o)

			want := []string{"Le fichier de suivi suivi.csv n'a pas pu être écrit (est-il ouvert dans un autre programme ?)."}
			if !reflect.DeepEqual(res.Warnings, want) || res.ExitCode() != 1 || res.ReportWritten != "" {
				t.Errorf("code %d, %+v", res.ExitCode(), res)
			}
			wantNames(t, o.Out, "a.pdf")
			wantNames(t, o.Done, "a.jpg")
			if share != 0 {
				wantFile(t, o.Report, head)
			}
		})
	}
}
