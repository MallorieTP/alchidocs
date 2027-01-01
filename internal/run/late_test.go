package run

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"alchidocs/internal/linktest"
	"alchidocs/internal/plainfile"
)

func TestIdentiteApresRenommage(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "a")
	write(t, src, []byte("original"))
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(tmp, path string) error {
		write(t, path, read(t, tmp)) // autre identité, date arrondie
		if err := os.Chtimes(path, time.Time{}, time.Now().Truncate(2*time.Second)); err != nil {
			t.Fatal(err)
		}
		return os.Remove(tmp)
	}
	if err := copyThenRemove(src, dst, nil); err != nil {
		t.Fatal(err)
	}
	wantNames(t, filepath.Dir(src))
	if string(read(t, dst)) != "original" {
		t.Fatal("contenu perdu")
	}
}

func TestPageChangeePendantLeRangement(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	second := filepath.Join(in, "doc (2).jpg")
	put(t, "petit.jpg", filepath.Join(in, "doc.jpg"))
	put(t, "petit.jpg", second)
	next := strings.Repeat("x", len(read(t, second)))
	afterCopy(t, sync.OnceFunc(twinOf(t, second, next)))
	res := execute(t, o)
	if len(res.Made) != 1 || len(res.Skipped) != 1 || res.Skipped[0].File != second ||
		res.Skipped[0].Reason != changing || len(res.Unmoved) != 2 || res.ManualReview ||
		len(res.Warnings) != 1 || pageCount(t, res.Made[0].PDF) != 2 {
		t.Fatalf("%+v", res)
	}
	wantNames(t, in, "doc.jpg", "doc (2).jpg")
	wantNames(t, o.Done)
	wantNames(t, o.Errors)
	if sum(t, filepath.Join(in, "doc.jpg")) != sum(t, filepath.Join("..", "..", "testdata", "petit.jpg")) {
		t.Fatal("La première page a changé.")
	}
	if string(read(t, second)) != next {
		t.Fatal("nouvelle version perdue")
	}
}

func TestPageIllisibleRemplaceePendantLeRangement(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	second := filepath.Join(in, "doc (2).jpg")
	photo := read(t, filepath.Join("..", "..", "testdata", "petit.jpg"))
	write(t, filepath.Join(in, "doc.jpg"), []byte("illisible"))
	write(t, second, make([]byte, len(photo)))
	afterCopy(t, sync.OnceFunc(twinOf(t, second, string(photo))))
	res := execute(t, o)
	if len(res.Skipped) != 2 || res.Skipped[1].File != second || res.Skipped[1].Reason != changing ||
		len(res.Stuck) != 0 || res.ManualReview {
		t.Fatalf("%+v", res)
	}
	wantNames(t, in, "doc.jpg", "doc (2).jpg")
	wantNames(t, o.Errors)
	wantNames(t, o.Done)
	if len(res.Made) != 0 || len(res.Warnings) != 1 || string(read(t, filepath.Join(in, "doc.jpg"))) != "illisible" {
		t.Fatal("Le refus doit laisser les deux pages intactes.")
	}
	if !bytes.Equal(read(t, second), photo) {
		t.Fatal("nouvelle photo perdue")
	}
}

func TestPagesApresDeplacementIncomplet(t *testing.T) {
	in, o := dirs(t)
	for _, name := range []string{"doc.jpg", "doc (2).jpg", "doc (3).jpg"} {
		put(t, "petit.jpg", filepath.Join(in, name))
	}
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(src, dst string) error {
		if filepath.Base(src) == "doc (2).jpg" {
			return &moveResidual{src: src, dst: dst}
		}
		return old(src, dst)
	}
	ended := false
	o.End = func() { ended = true }
	res := execute(t, o)
	if !res.ManualReview || !ended || len(res.Made) != 1 || len(res.Unmoved) != 2 {
		t.Fatalf("fin=%v, %+v", ended, res)
	}
	for i, name := range []string{"doc (2).jpg", "doc (3).jpg"} {
		if res.Unmoved[i].Path != filepath.Join(in, name) || res.Unmoved[i].Info == nil ||
			!strings.Contains(strings.Join(res.Warnings, " "), name) {
			t.Errorf("page oubliée : %s", name)
		}
	}
	wantNames(t, in, "doc (2).jpg", "doc (3).jpg")
	wantNames(t, o.Done, "doc.jpg")
}

// afterCopy appelle change une fois la copie vérifiée, avant le retrait de l'original.
func afterCopy(t *testing.T, change func()) {
	t.Helper()
	old := verify
	verify = func(copied string, want []byte) error {
		err := old(copied, want)
		change()
		return err
	}
	t.Cleanup(func() { verify = old })
}

// Entre deux disques, un original complété pendant qu'on le copie n'est pas retiré :
// sa nouvelle version n'existe nulle part ailleurs.
func TestOriginalCompletePendantLaCopie(t *testing.T) {
	useNames(t)
	for name, file := range map[string]string{"converti": "a.jpg", "non pris en charge": "notes.docx"} {
		t.Run(name, func(t *testing.T) {
			forceCopy(t)
			in, o := dirs(t)
			path := filepath.Join(in, file)
			put(t, "petit.jpg", path)
			before := sum(t, path)
			afterCopy(t, func() { write(t, path, []byte("la suite")) })

			res := execute(t, o)

			dir, empty, kept := o.Done, o.Errors, res.Unmoved
			if file != "a.jpg" {
				dir, empty, kept = o.Errors, o.Done, res.Stuck
			}
			if !res.ManualReview || len(res.Warnings) != 2 || res.ExitCode() != 1 || len(kept) != 1 || kept[0].Path != path {
				t.Errorf("%+v", res)
			}
			if sum(t, filepath.Join(dir, file)) != before {
				t.Error("première version perdue")
			}
			if string(read(t, path)) != "la suite" {
				t.Error("nouvelle version perdue")
			}
			wantNames(t, dir, file)
			wantNames(t, empty)
		})
	}
}

// Même taille et même date, mais un autre contenu : la date ne prouve rien. Les deux restent.
func TestOriginalRemplaceSansChangerDeDate(t *testing.T) {
	useNames(t)
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "a.jpg")
	write(t, path, []byte("original"))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	afterCopy(t, func() {
		write(t, path, []byte("nouveau!"))
		if err := os.Chtimes(path, time.Time{}, info.ModTime()); err != nil {
			t.Fatal(err)
		}
	})

	if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) {
		t.Error("erreur attendue")
	}

	wantNames(t, src, "a.jpg")
	wantNames(t, dst, "a.jpg")
	if string(read(t, path)) != "nouveau!" || string(read(t, filepath.Join(dst, "a.jpg"))) != "original" {
		t.Error("les deux contenus doivent rester")
	}
}

// L'original ne se lit plus après la copie : les deux restent, un avertissement le dit, et la
// surveillance n'en fera pas une copie de plus.
func TestOriginalIllisibleApresLaCopie(t *testing.T) {
	useNames(t)
	for name, c := range map[string]struct{ file, dir string }{"converti": {"a.jpg", "Done"}, "non pris en charge": {"notes.docx", "Errors"}} {
		t.Run(name, func(t *testing.T) {
			forceCopy(t)
			in, o := dirs(t)
			path := filepath.Join(in, c.file)
			put(t, "petit.jpg", path)
			before := sum(t, path)
			old := verifySource
			verifySource = func(p string, _ []byte) error {
				return &os.PathError{Op: "read", Path: p, Err: syscall.EIO}
			}
			t.Cleanup(func() { verifySource = old })

			res := execute(t, o)

			dir, kept := o.Done, res.Unmoved
			if c.dir == "Errors" {
				dir, kept = o.Errors, res.Stuck
			}
			wantNames(t, dir, c.file)
			if sum(t, path) != before || sum(t, filepath.Join(dir, c.file)) != before {
				t.Error("l'original et la copie doivent rester intacts")
			}
			if len(kept) != 1 || kept[0].Path != path || !res.ManualReview || len(res.Warnings) != 2 || res.ExitCode() != 1 {
				t.Errorf("%+v", res)
			}
		})
	}
}

// Même un verrou temporaire impose de vérifier les deux noms.
func TestOriginalTenuApresLaCopie(t *testing.T) {
	useNames(t)
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "a.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)
	old := verifySource
	verifySource = func(string, []byte) error { return syscall.Errno(32) }
	t.Cleanup(func() { verifySource = old })

	if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) || inUse(err) {
		t.Errorf("erreur %v", err)
	}
	wantNames(t, src, "a.jpg")
	wantNames(t, dst, "a.jpg")
	if sum(t, path) != before || sum(t, filepath.Join(dst, "a.jpg")) != before {
		t.Error("les deux exemplaires doivent rester intacts")
	}
}

// duringReread appelle change pendant la relecture de l'original, qui rend ensuite err (nil :
// la vraie relecture).
func duringReread(t *testing.T, change func(), err error) {
	t.Helper()
	old := verifySource
	verifySource = func(p string, want []byte) error {
		change()
		if err != nil {
			return err
		}
		return old(p, want)
	}
	t.Cleanup(func() { verifySource = old })
}

// twinOf prépare un autre fichier de même taille et de même date, et rend ce qui le met à la
// place de path.
func twinOf(t *testing.T, path, content string) func() {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "neuf")
	write(t, other, []byte(content))
	if err := os.Chtimes(other, time.Time{}, info.ModTime()); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Rename(other, path); err != nil {
			t.Error(err)
		}
	}
}

// Un remplacement pendant la relecture impose une vérification manuelle.
func TestOriginalRemplacePendantLaRelecture(t *testing.T) {
	useNames(t)
	forceCopy(t)
	in, o := dirs(t)
	path := filepath.Join(in, "a.jpg")
	put(t, "petit.jpg", path)
	before := sum(t, path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := make([]byte, info.Size())
	duringReread(t, twinOf(t, path, string(replacement)), nil)

	res := execute(t, o)

	if len(res.Skipped) != 0 || !res.ManualReview || len(res.Unmoved) != 1 || res.Unmoved[0].Path != path || len(res.Warnings) != 2 || res.ExitCode() != 1 {
		t.Errorf("%+v", res)
	}
	wantNames(t, in, "a.jpg")
	wantNames(t, o.Done, "a.jpg")
	if !bytes.Equal(read(t, path), replacement) || sum(t, filepath.Join(o.Done, "a.jpg")) != before {
		t.Error("les deux versions doivent rester intactes")
	}
}

// Rien de ce qui existe encore n'est effacé, et un bon exemplaire reste tant qu'il y en a un.
func TestDernierBonExemplaireGarde(t *testing.T) {
	useNames(t)
	const good = "original"
	for name, c := range map[string]struct {
		setup    func(t *testing.T, path, copied string)
		src, dst string // contenus attendus ; vide : absent
	}{
		"original disparu": {func(t *testing.T, path, copied string) {
			duringReread(t, func() { os.Remove(path) }, nil)
			remove = func(string) error { t.Error("rien n'était à retirer"); return nil }
		}, "", good},
		"original tronqué, encore lisible": {func(t *testing.T, path, copied string) {
			duringReread(t, func() { write(t, path, []byte("orig")) }, nil)
		}, "orig", good},
		"original tronqué puis illisible": {func(t *testing.T, path, copied string) {
			duringReread(t, func() { write(t, path, []byte("orig")) }, syscall.EIO)
		}, "orig", good},
		"original de même contenu mais de date différente": {func(t *testing.T, path, copied string) {
			duringReread(t, func() {
				if err := os.Chtimes(path, time.Time{}, time.Unix(1000000000, 0)); err != nil {
					t.Fatal(err)
				}
			}, nil)
		}, good, good},
		"original relu, puis remplacé à l'identique sauf le contenu": {func(t *testing.T, path, copied string) {
			twin := twinOf(t, path, "nouveau!")
			old := verifySource
			verifySource = func(p string, want []byte) error { defer twin(); return old(p, want) } // conforme
			t.Cleanup(func() { verifySource = old })
		}, "nouveau!", good},
		"original remplacé à l'identique, puis tenu": {func(t *testing.T, path, copied string) {
			duringReread(t, twinOf(t, path, "nouveau!"), syscall.Errno(32))
		}, "nouveau!", good},
		"retrait en erreur, remplacé à l'identique": {func(t *testing.T, path, copied string) {
			twin := twinOf(t, path, "nouveau!")
			remove = func(string) error { twin(); return syscall.EIO }
		}, "nouveau!", good},
		"retrait en erreur, un autre fichier à sa place": {func(t *testing.T, path, copied string) {
			remove = func(p string) error {
				if err := os.Remove(p); err != nil {
					t.Error(err)
				}
				write(t, p, []byte("un autre fichier"))
				return syscall.EIO
			}
		}, "un autre fichier", good},
		"original parti, copie tronquée": {func(t *testing.T, path, copied string) {
			duringReread(t, func() { os.Remove(path); write(t, copied, []byte("or")) }, nil)
		}, "", "or"},
		"copie prise pendant la relecture": {func(t *testing.T, path, copied string) {
			duringReread(t, func() {
				if err := os.Remove(copied); err != nil {
					t.Error(err)
				}
			}, nil)
		}, good, ""},
		"original tenu, un autre fichier à la place de la copie": {func(t *testing.T, path, copied string) {
			duringReread(t, func() { twinOf(t, copied, "nouveau!")() }, syscall.Errno(32))
		}, good, "nouveau!"},
		"copie tronquée pendant la relecture": {func(t *testing.T, path, copied string) {
			duringReread(t, func() { write(t, copied, []byte("or")) }, nil)
		}, good, "or"},
		"copie réécrite sans changer de taille ni de date": {func(t *testing.T, path, copied string) {
			duringReread(t, func() {
				info, err := os.Stat(copied)
				if err != nil {
					t.Fatal(err)
				}
				write(t, copied, []byte("nouveau!"))
				if err := os.Chtimes(copied, time.Time{}, info.ModTime()); err != nil {
					t.Fatal(err)
				}
			}, nil)
		}, good, "nouveau!"},
		"copie remplacée à contenu et date identiques": {func(t *testing.T, path, copied string) {
			duringReread(t, func() { twinOf(t, copied, good)() }, nil)
		}, good, good},
	} {
		t.Run(name, func(t *testing.T) {
			forceCopy(t)
			old := remove
			t.Cleanup(func() { remove = old })
			src, dst := t.TempDir(), t.TempDir()
			path, copied := filepath.Join(src, "a.jpg"), filepath.Join(dst, "a.jpg")
			write(t, path, []byte(good))
			c.setup(t, path, copied)

			err := moveInto(path, dst, nil)
			var residual *moveResidual
			if !errors.Is(err, errMoveResidual) || !errors.As(err, &residual) || residual.src != path || residual.dst != copied {
				t.Errorf("erreur %v", err)
			}

			for p, want := range map[string]string{path: c.src, copied: c.dst} {
				got, err := os.ReadFile(p)
				if want == "" && !errors.Is(err, os.ErrNotExist) || string(got) != want {
					t.Errorf("%s contient %q (%v), attendu %q", p, got, err, want)
				}
			}
		})
	}
}

func TestOriginalRemplaceParUnLien(t *testing.T) {
	useNames(t)
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	path, copied := filepath.Join(src, "a.jpg"), filepath.Join(dst, "a.jpg")
	write(t, path, []byte("original"))
	duringReread(t, func() {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		linktest.Symlink(t, copied, path)
	}, nil)

	if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) {
		t.Errorf("erreur %v", err)
	}
	if !plainfile.IsLink(path) || string(read(t, copied)) != "original" {
		t.Error("le lien et la copie doivent rester intacts")
	}
}

// Une relance explicite conserve la première copie.
func TestOriginalDouteuxPuisLisible(t *testing.T) {
	useNames(t)
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "a.jpg")
	write(t, path, []byte("original"))
	old := verifySource
	verifySource = func(string, []byte) error { return syscall.EIO }
	t.Cleanup(func() { verifySource = old })
	if err := moveInto(path, dst, nil); !errors.Is(err, errMoveResidual) {
		t.Fatalf("erreur %v", err)
	}
	wantNames(t, dst, "a.jpg")
	verifySource = old
	if err := moveInto(path, dst, nil); err != nil {
		t.Fatal(err)
	}
	wantNames(t, src)
	got := names(t, dst)
	if len(got) != 2 {
		t.Errorf("le dossier contient %q", got)
	}
	for _, name := range got {
		if string(read(t, filepath.Join(dst, name))) != "original" {
			t.Errorf("copie altérée : %s", name)
		}
	}
}

// Les métadonnées restent accessibles, mais la lecture du contenu échoue.
func TestOriginalIllisibleApresCopie(t *testing.T) {
	useNames(t)
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "a.jpg")
	copyPath := filepath.Join(dst, "a.jpg")
	write(t, path, []byte("original"))

	old := verifySource
	t.Cleanup(func() { verifySource = old })
	verifySource = func(name string, want []byte) error {
		if name != path || string(read(t, copyPath)) != "original" {
			t.Fatal("relecture attendue sur la source après publication de la copie")
		}
		return &os.PathError{Op: "read", Path: name, Err: syscall.EIO}
	}

	err := moveInto(path, dst, nil)
	var residual *moveResidual
	if !errors.As(err, &residual) || residual.src != path || residual.dst != copyPath {
		t.Errorf("déplacement incomplet attendu pour les deux chemins, obtenu %v", err)
	}
	if string(read(t, path)) != "original" || string(read(t, copyPath)) != "original" {
		t.Error("les deux exemplaires doivent rester intacts")
	}
}

// Quelqu'un d'autre a pris l'original entre-temps : la copie reste.
func TestOriginalPartiPendantLaCopie(t *testing.T) {
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "a.jpg")
	put(t, "petit.jpg", path)
	var removed bool
	afterCopy(t, func() { removed = os.Remove(path) == nil })
	err := moveInto(path, dst, nil)
	if removed && !errors.Is(err, errMoveResidual) || !removed && err != nil {
		t.Errorf("removed %v: %v", removed, err)
	}
	wantNames(t, dst, "a.jpg")
}

// Sans original, le déplacement par lien ne laisse aucune réservation.
func TestOriginalAbsentSansReservation(t *testing.T) {
	dir := t.TempDir()
	if err := moveByLink(filepath.Join(dir, "absent"), filepath.Join(dir, "b")); err == nil {
		t.Error("erreur attendue")
	}
	wantNames(t, dir)
}
