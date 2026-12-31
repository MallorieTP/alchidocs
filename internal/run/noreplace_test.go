package run

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Ces replis ne servent que hors de Windows, mais se vérifient partout.

// noLink simule un partage sans liens physiques.
func noLink(t *testing.T, err error) {
	t.Helper()
	old := link
	link = func(src, dst string) error { return &os.LinkError{Op: "link", Old: src, New: dst, Err: err} }
	t.Cleanup(func() { link = old })
}

func TestRemplacementApresLien(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, src, []byte("ancien"))
	change := twinOf(t, src, "récent")
	old := link
	t.Cleanup(func() { link = old })
	link = func(a, b string) error {
		if err := old(a, b); err != nil {
			return err
		}
		change()
		return nil
	}
	if err := moveByLink(src, dst); !errors.Is(err, errMoveResidual) {
		t.Fatalf("déplacement incomplet attendu, obtenu %v", err)
	}
	if string(read(t, src)) != "récent" || string(read(t, dst)) != "ancien" {
		t.Fatal("version perdue")
	}
}

func TestMoveByLink(t *testing.T) {
	for name, linked := range map[string]bool{"avec liens": true} {
		t.Run(name, func(t *testing.T) {
			if !linked {
				noLink(t, syscall.EPERM)
			}
			dir := t.TempDir()
			a, b, c := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")
			write(t, a, []byte("a"))
			write(t, b, []byte("b"))
			if err := moveByLink(a, b); !errors.Is(err, fs.ErrExist) {
				t.Errorf("erreur %v, attendu « existe déjà »", err)
			}
			if string(read(t, a)) != "a" || string(read(t, b)) != "b" {
				t.Error("un fichier a été modifié")
			}
			if err := moveByLink(a, c); err != nil {
				t.Error(err)
			}
			wantNames(t, dir, "b", "c")
			if string(read(t, c)) != "a" {
				t.Error("contenu perdu")
			}
			if err := moveByLink(a, filepath.Join(dir, "d")); err == nil {
				t.Error("original absent : erreur attendue")
			}
			wantNames(t, dir, "b", "c")
			if string(read(t, b)) != "b" || string(read(t, c)) != "a" {
				t.Error("un fichier a été modifié")
			}
		})
	}
}

// Un autre disque : aucun nom n'est réservé, la copie vérifiée prend le relais.
func TestMoveByLinkAutreDisque(t *testing.T) {
	noLink(t, syscall.EXDEV)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), []byte("a"))
	if err := moveByLink(filepath.Join(dir, "a"), filepath.Join(dir, "b")); !errors.Is(err, syscall.EXDEV) {
		t.Errorf("erreur %v", err)
	}
	wantNames(t, dir, "a")
}

// Après Link, une erreur de retrait ne donne jamais le droit de nettoyer
// une destination ni de déclarer la réussite, même si src a disparu.
func TestMoveByLinkErreurs(t *testing.T) {
	cut := errors.New("réseau coupé")
	for _, done := range []bool{false, true} {
		t.Run(map[bool]string{true: "fait", false: "refusé"}[done], func(t *testing.T) {
			dir := t.TempDir()
			a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
			write(t, a, []byte("original"))
			old := unlink
			t.Cleanup(func() { unlink = old })
			calls := 0
			unlink = func(p string) error {
				calls++
				if p != a {
					t.Fatal("second unlink")
				}
				if done {
					if err := old(p); err != nil {
						t.Fatal(err)
					}
				}
				return cut
			}
			err := moveByLink(a, b)
			var residue *moveResidual
			if !errors.As(err, &residue) || residue.src != a || residue.dst != b || !errors.Is(err, errMoveResidual) || calls != 1 {
				t.Fatalf("unexpected %v", err)
			}
			if done {
				wantNames(t, dir, "b")
			} else {
				wantNames(t, dir, "a", "b")
				if string(read(t, a)) != "original" {
					t.Fatal("modified source")
				}
			}
			if string(read(t, b)) != "original" {
				t.Fatal("modified destination")
			}
		})
	}
}

// Si le lien ne relie plus les deux noms, aucun retrait n'est permis.
// Les primitives sont simulées, aucune donnée réelle n'est utilisée.
func TestMoveByLinkResidualNoSecondUnlink(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, []byte("original"))
	write(t, b, []byte("autre"))
	oldLink, oldUnlink := link, unlink
	t.Cleanup(func() { link, unlink = oldLink, oldUnlink })
	link = func(src, dst string) error { return nil } // simulation d'une destination désormais non prouvée
	calls := 0
	unlink = func(p string) error {
		calls++
		if p != a {
			t.Fatal("unexpected destination unlink")
		}
		return syscall.EEXIST
	}
	err := moveByLink(a, b)
	if !errors.Is(err, errMoveResidual) || errors.Is(err, fs.ErrExist) || calls != 0 {
		t.Fatalf("unexpected %v", err)
	}
	if string(read(t, a)) != "original" || string(read(t, b)) != "autre" {
		t.Fatal("modified content")
	}
}

// Aucun repli par copie ou nouvelle destination après le résultat indéterminé.
func TestMoveIntoResidualNoRetry(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	a := filepath.Join(src, "a")
	write(t, a, []byte("original"))
	b := filepath.Join(dst, "a")
	oldRename, oldProbe := rename, probe
	t.Cleanup(func() { rename, probe = oldRename, oldProbe })
	calls := 0
	rename = func(s, d string) error {
		calls++
		if s != a || d != b {
			t.Fatal("unexpected path")
		}
		write(t, d, []byte("residue"))
		return &moveResidual{src: s, dst: d}
	}
	probe = func(string) error { t.Fatal("unexpected retry"); return nil }
	if err := moveInto(a, dst, nil); !errors.Is(err, errMoveResidual) || calls != 1 {
		t.Fatalf("unexpected %v", err)
	}
	wantNames(t, src, "a")
	wantNames(t, dst, "a")
	if string(read(t, a)) != "original" || string(read(t, b)) != "residue" {
		t.Fatal("changed content")
	}
}

// Aucune primitive exclusive: refus sans modifier source ni destination.
func TestMoveByLinkSansPrimitiveSure(t *testing.T) {
	for _, cause := range []error{syscall.EOPNOTSUPP, syscall.EPERM, syscall.ENOSYS} {
		t.Run(cause.Error(), func(t *testing.T) {
			noLink(t, cause)
			dir := t.TempDir()
			a, b, c := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")
			write(t, a, []byte("original"))
			write(t, b, []byte("concurrent"))
			for _, dst := range []string{b, c} {
				if err := moveByLink(a, dst); !errors.Is(err, errNoSafeMove) || !errors.Is(err, cause) {
					t.Fatalf("unexpected %v", err)
				}
			}
			wantNames(t, dir, "a", "b")
			if string(read(t, a)) != "original" || string(read(t, b)) != "concurrent" {
				t.Fatal("modified content")
			}
		})
	}
}

// Une destination créée par un autre auteur avant le lien reste intacte.
func TestMoveByLinkConcurrentDestination(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, []byte("original"))
	old := link
	t.Cleanup(func() { link = old })
	link = func(src, dst string) error { write(t, dst, []byte("concurrent")); return old(src, dst) }
	if err := moveByLink(a, b); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("unexpected %v", err)
	}
	wantNames(t, dir, "a", "b")
	if string(read(t, a)) != "original" || string(read(t, b)) != "concurrent" {
		t.Fatal("modified content")
	}
}

// Le moteur refuse la publication et ne tente pas de copie/déplacement dangereux.
func TestExecutePartageSansLiens(t *testing.T) {
	noLink(t, syscall.EOPNOTSUPP)
	old := rename
	rename = moveByLink
	t.Cleanup(func() { rename = old })
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	before := read(t, filepath.Join(in, "a.jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))
	write(t, filepath.Join(o.Out, "a.pdf"), []byte("ancien"))
	write(t, filepath.Join(o.Errors, "notes.docx"), []byte("ancien"))
	res := execute(t, o)
	if len(res.Made) != 0 || res.ExitCode() == 0 {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, o.Out, "a.pdf")
	wantNames(t, o.Done)
	wantNames(t, o.Errors, "notes.docx")
	wantNames(t, in, "a.jpg", "notes.docx")
	if string(read(t, filepath.Join(o.Out, "a.pdf"))) != "ancien" || string(read(t, filepath.Join(o.Errors, "notes.docx"))) != "ancien" {
		t.Fatal("modified destination")
	}
	if string(read(t, filepath.Join(in, "notes.docx"))) != "x" || !bytes.Equal(before, read(t, filepath.Join(in, "a.jpg"))) {
		t.Fatal("modified source")
	}
}

// Le moteur n'annonce pas un PDF définitif et n'efface aucun des deux noms.
func TestExecuteResidualPublish(t *testing.T) {
	in, o := dirs(t)
	a := filepath.Join(in, "a.jpg")
	put(t, "petit.jpg", a)
	before := read(t, a)
	old := rename
	t.Cleanup(func() { rename = old })
	var residue *moveResidual
	calls := 0
	rename = func(s, d string) error {
		calls++
		if err := os.Link(s, d); err != nil {
			t.Fatal(err)
		}
		residue = &moveResidual{src: s, dst: d}
		return residue
	}
	res := execute(t, o)
	if residue == nil || calls != 1 || len(res.Made) != 0 || len(res.Stuck) != 1 || res.Stuck[0].Path != a || res.ExitCode() == 0 || !res.ManualReview {
		t.Fatalf("unexpected result %+v", res)
	}
	if !strings.Contains(strings.Join(res.Warnings, " "), residue.Error()) {
		t.Fatal("missing residual warning")
	}
	if !bytes.Equal(read(t, residue.src), read(t, residue.dst)) || !bytes.Equal(before, read(t, a)) {
		t.Fatal("changed content")
	}
	wantNames(t, in, "a.jpg")
	wantNames(t, o.Done)
	wantNames(t, o.Errors)
}

// EXDEV peut copier vers un temporaire; le renommage indéterminé conserve
// l'original, la copie temporaire vérifiée et le nom final.
func TestCopyThenRemoveResidual(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	a, b := filepath.Join(src, "a"), filepath.Join(dst, "a")
	write(t, a, []byte("original"))
	old := rename
	t.Cleanup(func() { rename = old })
	var residue *moveResidual
	rename = func(s, d string) error {
		if err := os.Link(s, d); err != nil {
			t.Fatal(err)
		}
		residue = &moveResidual{src: s, dst: d}
		return residue
	}
	err := copyThenRemove(a, b, nil)
	if residue == nil || !errors.Is(err, errMoveResidual) {
		t.Fatalf("unexpected %v", err)
	}
	for _, path := range []string{a, b, residue.src} {
		if string(read(t, path)) != "original" {
			t.Fatal("changed content")
		}
	}
}

// Rangements après conversion et rejet : le résultat signale les deux noms
// et marque l'original inchangé pour éviter une nouvelle tentative automatique.
func TestExecuteResidualArchive(t *testing.T) {
	for _, valid := range []bool{true, false} {
		t.Run(map[bool]string{true: "converted", false: "rejected"}[valid], func(t *testing.T) {
			in, o := dirs(t)
			name := "notes.docx"
			if valid {
				name = "a.jpg"
			}
			a := filepath.Join(in, name)
			put(t, "petit.jpg", a)
			before := read(t, a)
			old := rename
			t.Cleanup(func() { rename = old })
			var residue *moveResidual
			rename = func(s, d string) error {
				if s != a {
					return old(s, d)
				}
				if err := os.Link(s, d); err != nil {
					t.Fatal(err)
				}
				residue = &moveResidual{src: s, dst: d}
				return residue
			}
			res := execute(t, o)
			if residue == nil || res.ExitCode() == 0 || !res.ManualReview || !strings.Contains(strings.Join(res.Warnings, " "), residue.Error()) {
				t.Fatalf("unexpected %+v", res)
			}
			if valid && (len(res.Made) != 1 || len(res.Unmoved) != 1) || !valid && (len(res.Made) != 0 || len(res.Stuck) != 1) {
				t.Fatalf("unexpected %+v", res)
			}
			for _, path := range []string{a, residue.dst} {
				if !bytes.Equal(before, read(t, path)) {
					t.Fatal("changed content")
				}
			}
		})
	}
}

// Le lot ne traite pas de fichier suivant après un déplacement ambigu.
func TestResidualStopsRemainingBatch(t *testing.T) {
	in, o := dirs(t)
	a, b := filepath.Join(in, "a.jpg"), filepath.Join(in, "b.jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	old := rename
	t.Cleanup(func() { rename = old })
	calls := 0
	rename = func(s, d string) error {
		calls++
		if err := os.Link(s, d); err != nil {
			t.Fatal(err)
		}
		return &moveResidual{src: s, dst: d}
	}
	res := execute(t, o)
	if !res.ManualReview || calls != 1 || len(res.Made) != 0 {
		t.Fatalf("unexpected %+v", res)
	}
	wantNames(t, in, "a.jpg", "b.jpg")
}

// Une erreur de retrait EXDEV ne doit ni effacer le nom final, ni choisir
// un autre nom. Le moteur de renommage est simulé jusqu'à la vraie copie.
func TestEXDEVResidualRetraitNoRollback(t *testing.T) {
	useNames(t)
	forceCopy(t)
	src, dst := t.TempDir(), t.TempDir()
	a, b := filepath.Join(src, "a"), filepath.Join(dst, "a")
	write(t, a, []byte("original"))
	old := remove
	t.Cleanup(func() { remove = old })
	calls := 0
	remove = func(p string) error {
		calls++
		if p != a {
			t.Fatal("unexpected remove")
		}
		write(t, b, []byte("nom à examiner"))
		return syscall.EEXIST
	}
	err := moveInto(a, dst, nil)
	var residue *moveResidual
	if !errors.As(err, &residue) || residue.src != a || residue.dst != b || errors.Is(err, fs.ErrExist) || calls != 1 {
		t.Fatalf("unexpected %v", err)
	}
	wantNames(t, src, "a")
	wantNames(t, dst, "a")
	if string(read(t, a)) != "original" || string(read(t, b)) != "nom à examiner" {
		t.Fatal("changed content")
	}
}
