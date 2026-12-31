//go:build !windows

package run

import (
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"

	"alchidocs/internal/linktest"
)

// redirect fait de link un autre nom du dossier target.
func redirect(t *testing.T, target, link string) {
	t.Helper()
	linktest.Symlink(t, target, link)
}

// Un tube nommé ou un lien vers /dev/zero ne bloque rien et ne prend pas la mémoire :
// les autres documents sont convertis.
func TestExecuteFichiersSpeciaux(t *testing.T) {
	guard := time.AfterFunc(60*time.Second, func() { panic("conversion bloquée") })
	defer guard.Stop()
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "0.jpg"))
	if err := syscall.Mkfifo(filepath.Join(in, "a.jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	linktest.Symlink(t, "/dev/zero", filepath.Join(in, "b.pdf"))
	put(t, "petit.jpg", filepath.Join(in, "c.jpg"))

	res := execute(t, o)

	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"a.jpg": specialReason, "b.pdf": specialReason}) {
		t.Errorf("Skipped = %+v", res.Skipped)
	}
	wantNames(t, o.Out, "0.pdf", "c.pdf")
	wantNames(t, in, "a.jpg", "b.pdf")
}

// Un tube à la place du fichier de suivi ne bloque pas la fin du lancement.
func TestSuiviTube(t *testing.T) {
	guard := time.AfterFunc(60*time.Second, func() { panic("suivi bloqué") })
	defer guard.Stop()
	in, o := reportDirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	mkdir(t, filepath.Dir(o.Report))
	if err := syscall.Mkfifo(o.Report, 0o644); err != nil {
		t.Fatal(err)
	}
	if res := execute(t, o); len(res.Made) != 1 || len(res.Warnings) != 1 {
		t.Errorf("Result = %+v", res)
	}
}
