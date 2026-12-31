package run

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Skip écarte les mêmes fichiers dans l'aperçu et dans la conversion : ni
// convertis, ni déplacés, ni cités. Il ne voit pas les fichiers ignorés.
func TestSkip(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "b.jpg"))
	write(t, filepath.Join(in, "notes.docx"), []byte("x"))
	write(t, filepath.Join(in, "autre.docx"), []byte("x"))
	write(t, filepath.Join(in, ".alchidocs-surveillance"), []byte("x"))
	mkdir(t, filepath.Join(in, "sous-dossier"))

	var asked []string
	o.Skip = func(path string, info fs.FileInfo) bool {
		if want, err := os.Stat(path); err != nil || info.Size() != want.Size() || !info.ModTime().Equal(want.ModTime()) {
			t.Errorf("%s : %v", path, info)
		}
		name := filepath.Base(path)
		asked = append(asked, name)
		return name == "a.jpg" || name == "notes.docx"
	}
	convertibles, autres, err := Preview(o)
	if err != nil || convertibles != 1 || autres != 1 {
		t.Errorf("Preview = %d, %d, %v ; attendu 1, 1", convertibles, autres, err)
	}
	all := []string{"a.jpg", "autre.docx", "b.jpg", "notes.docx"}
	if !reflect.DeepEqual(asked, all) {
		t.Errorf("Preview a demandé %q, attendu %q", asked, all)
	}

	asked = nil
	res := execute(t, o)

	if !reflect.DeepEqual(asked, all) {
		t.Errorf("Execute a demandé %q, attendu %q", asked, all)
	}
	if len(res.Made) != 1 || !reflect.DeepEqual(reasons(res), map[string]string{"autre.docx": unsupported}) || len(res.Warnings) != 0 {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, in, "a.jpg", "notes.docx", ".alchidocs-surveillance", "sous-dossier")

	o.Skip = nil // rien n'est caché
	if res = execute(t, o); len(res.Made) != 1 || len(res.Skipped) != 1 {
		t.Errorf("sans Skip : %+v", res)
	}
}

// Noted évite de répéter une ligne ; sans nouvelle ligne, le fichier de suivi
// n'est pas touché.
func TestNoted(t *testing.T) {
	in, o := reportDirs(t)
	o.Errors = ""
	write(t, filepath.Join(in, "vu.docx"), []byte("x"))
	o.Noted = func(s Skipped) bool { return filepath.Base(s.File) == "vu.docx" && s.Reason == unsupported }

	if res := execute(t, o); len(res.Skipped) != 1 || res.ReportWritten != "" {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, filepath.Dir(o.Report))

	write(t, filepath.Join(in, "nouveau.docx"), []byte("x"))
	if res := execute(t, o); len(res.Skipped) != 2 || res.ReportWritten != o.Report {
		t.Errorf("Result = %+v", res)
	}
	if got := rows(t, o.Report); len(got) != 2 || filepath.Base(got[1][2]) != "nouveau.docx" {
		t.Errorf("lignes = %q", got)
	}
}

// Un original converti mais resté en place est rendu avec ce qu'il était quand il
// a été lu.
func TestUnmoved(t *testing.T) {
	useNames(t)
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "a (2).jpg"))
	stays := filepath.Join(in, "a (2).jpg")
	want, err := os.Stat(stays)
	if err != nil {
		t.Fatal(err)
	}
	old, oldRemove := rename, remove
	rename = func(src, dst string) error {
		if src == stays {
			return fs.ErrPermission
		}
		return old(src, dst)
	}
	remove = func(string) error { return fs.ErrPermission }
	t.Cleanup(func() { rename, remove = old, oldRemove })

	res := execute(t, o)

	if len(res.Made) != 1 || len(res.Warnings) != 2 || !res.ManualReview || len(res.Unmoved) != 1 || res.Unmoved[0].Path != stays ||
		res.Unmoved[0].Info.Size() != want.Size() || !res.Unmoved[0].Info.ModTime().Equal(want.ModTime()) {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, in, "a (2).jpg")
	wantNames(t, o.Done, "a.jpg", "a (2).jpg")
}

// Un fichier refusé n'est retenu que si ses propres droits empêchent de le ranger : si c'est
// « Erreurs » qui est protégé ou coupé, il sera rangé plus tard.
func TestStuck(t *testing.T) {
	for name, c := range map[string]struct {
		failure, probed error
		want            int
	}{
		"fichier protégé":     {fs.ErrPermission, fs.ErrPermission, 1},
		"« Erreurs » protégé": {fs.ErrPermission, nil, 0},
		"« Erreurs » coupé":   {errors.New("réseau coupé"), nil, 0},
	} {
		in, o := dirs(t)
		path := filepath.Join(in, "notes.docx")
		write(t, path, []byte("x"))
		old, oldVerify, oldProbe := rename, verify, probe
		rename = func(string, string) error { return c.failure }
		verify = func(string, []byte) error { return c.failure } // la copie échoue aussi
		probe = func(string) error { return c.probed }
		res := execute(t, o)
		rename, verify, probe = old, oldVerify, oldProbe
		if len(res.Stuck) != c.want || len(res.Skipped) != 1 || len(res.Warnings) != 1 {
			t.Errorf("%s : %+v", name, res)
		} else if c.want == 1 && (res.Stuck[0].Path != path || res.Stuck[0].Info.Size() != 1) {
			t.Errorf("Stuck = %+v", res.Stuck)
		}
		wantNames(t, in, "notes.docx")
	}
}

// Le journal est refusé aux mêmes endroits que le fichier de suivi.
func TestJournalRefus(t *testing.T) {
	for name, c := range map[string]struct {
		log  func(in string, o Options) string
		want string
	}{
		"entrée":   {func(in string, _ Options) string { return filepath.Join(in, "j.txt") }, "Le journal ne peut pas être dans le dossier des fichiers à convertir : "},
		"traités":  {func(_ string, o Options) string { return filepath.Join(o.Done, "j.txt") }, "Le journal ne peut pas être dans le dossier « Traités » : "},
		"erreurs":  {func(_ string, o Options) string { return filepath.Join(o.Errors, "j.txt") }, "Le journal ne peut pas être dans le dossier « Erreurs » : "},
		"dossier":  {func(in string, _ Options) string { return filepath.Dir(in) }, "Le journal ne peut pas être un dossier : "},
		"réservé":  {func(in string, _ Options) string { return filepath.Join(filepath.Dir(in), "nul") }, "Le journal ne peut pas porter le nom réservé nul."},
		"le suivi": {func(_ string, o Options) string { return o.Report }, "Le journal et le fichier de suivi doivent être deux fichiers différents : "},
	} {
		t.Run(name, func(t *testing.T) {
			in, o := reportDirs(t)
			o.Log = c.log(in, o)
			if _, err := Execute(context.Background(), o); err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Errorf("erreur %v, attendu %q", err, c.want)
			}
			wantNames(t, filepath.Dir(in), "entree")
		})
	}
}
