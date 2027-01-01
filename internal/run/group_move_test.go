package run

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRangementEntier(t *testing.T) {
	pages := []string{"Dossier.jpg", "Dossier (2).jpg", "Dossier (3).jpg"}
	for _, fail := range pages {
		for _, kind := range []string{"contrôle", "déplacement", "refus"} {
			t.Run(kind+"/"+fail, func(t *testing.T) {
				in, o := dirs(t)
				for _, name := range pages {
					put(t, "petit.jpg", filepath.Join(in, name))
				}
				dest := o.Done
				if kind == "refus" {
					dest = o.Errors
					write(t, filepath.Join(in, pages[1]), []byte("illisible"))
				}
				old, check := rename, probe
				t.Cleanup(func() { rename, probe = old, check })
				blocked := filepath.Join(in, fail)
				probe = func(path string) error {
					if kind == "contrôle" && path == blocked {
						return os.ErrPermission
					}
					return check(path)
				}
				rename = func(src, dst string) error {
					if filepath.Dir(src) == in && kind == "contrôle" {
						t.Fatal("Une page a bougé avant la fin des contrôles.")
					}
					if src == blocked {
						return errNoSafeMove
					}
					return old(src, dst)
				}
				res := execute(t, o)
				wantNames(t, in, slices.Clone(pages)...)
				wantNames(t, dest)
				if res.ManualReview || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], fail) {
					t.Fatalf("Avertissements inattendus %v", res.Warnings)
				}
				if kind == "refus" {
					if len(res.Skipped) != 3 || len(res.Made) != 0 {
						t.Fatal("Le refus ne couvre pas le groupe.")
					}
				} else if len(res.Made) != 1 || pageCount(t, res.Made[0].PDF) != 3 || len(res.Unmoved) != 3 {
					t.Fatal("Le PDF ou le bilan est incomplet.")
				}
			})
		}
	}
}

func TestRangementEntierRetourImpossible(t *testing.T) {
	in, o := dirs(t)
	a, b := filepath.Join(in, "Plan.jpg"), filepath.Join(in, "Plan (2).jpg")
	for _, path := range []string{a, b, filepath.Join(in, "Zoo.jpg")} {
		put(t, "petit.jpg", path)
	}
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(src, dst string) error {
		if src == b {
			write(t, a, []byte("nouveau"))
			return errNoSafeMove
		}
		return old(src, dst)
	}
	res := execute(t, o)
	if !res.ManualReview || len(res.Made) != 1 || string(read(t, a)) != "nouveau" {
		t.Fatal("Le conflit au retour doit arrêter le lot sans remplacement.")
	}
	for _, p := range []string{a, b, filepath.Join(o.Done, "Plan.jpg")} {
		if !strings.Contains(strings.Join(res.Warnings, " "), p) {
			t.Errorf("Emplacement absent pour %s.", filepath.Base(p))
		}
	}
}

func TestRangementEntierPageModifiee(t *testing.T) {
	in, o := dirs(t)
	a, b := filepath.Join(in, "Plan.jpg"), filepath.Join(in, "Plan (2).jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(src, dst string) error {
		err := old(src, dst)
		if filepath.Dir(dst) == o.Out {
			write(t, b, []byte("nouveau"))
		}
		return err
	}
	res := execute(t, o)
	wantNames(t, in, "Plan.jpg", "Plan (2).jpg")
	wantNames(t, o.Done)
	if len(res.Made) != 1 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "Plan (2).jpg") {
		t.Fatal("La page modifiée doit être signalée.")
	}
}

// Un disque peut arrondir la date de la copie. Si la page revient, la
// surveillance doit retenir sa date de retour, sinon elle refait le même PDF.
func TestRangementRetourDateArrondie(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	a, b := filepath.Join(in, "Plan.jpg"), filepath.Join(in, "Plan (2).jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(src, dst string) error {
		if src == b {
			return errNoSafeMove
		}
		if err := old(src, dst); err != nil {
			return err
		}
		if filepath.Dir(dst) == o.Done {
			return os.Chtimes(dst, time.Time{}, time.Unix(1000000000, 0))
		}
		return nil
	}
	res := execute(t, o)
	wantNames(t, in, "Plan.jpg", "Plan (2).jpg")
	wantNames(t, o.Done)
	if len(res.Made) != 1 || res.ManualReview || len(res.Unmoved) != 2 {
		t.Fatal("Les deux pages doivent être revenues.")
	}
	for _, u := range res.Unmoved {
		if changed(u.Path, u.Info) {
			t.Errorf("La surveillance croirait que %s a changé.", filepath.Base(u.Path))
		}
	}
}

func TestRepriseGroupeChangeApresLaListe(t *testing.T) {
	in, o := dirs(t)
	a, b := filepath.Join(in, "Classe.jpg"), filepath.Join(in, "Classe (2).jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	o.Skip = func(path string, _ os.FileInfo) bool {
		if path == b {
			write(t, a, []byte("nouvelle page"))
		}
		return false
	}
	res, err := SetAside(o, []string{a, b}, "rangement interrompu")
	if err != nil {
		t.Fatal(err)
	}
	wantNames(t, in, "Classe.jpg", "Classe (2).jpg")
	wantNames(t, o.Errors)
	if reasons(res)["Classe.jpg"] != changing || string(read(t, a)) != "nouvelle page" {
		t.Fatal("Le remplacement doit être signalé et la nouvelle page conservée.")
	}
}

func TestRepriseGroupeRemplaceAMemeDate(t *testing.T) {
	in, o := dirs(t)
	a, b := filepath.Join(in, "Plan.jpg"), filepath.Join(in, "Plan (2).jpg")
	write(t, a, []byte("original"))
	write(t, b, []byte("suite"))
	replace := twinOf(t, a, "révisé")
	o.Skip = func(path string, _ os.FileInfo) bool {
		if path == b {
			replace()
		}
		return false
	}
	res, err := SetAside(o, []string{a, b}, "rangement interrompu")
	if err != nil {
		t.Fatal(err)
	}
	wantNames(t, in, "Plan.jpg", "Plan (2).jpg")
	wantNames(t, o.Errors)
	if reasons(res)["Plan.jpg"] != changing || string(read(t, a)) != "révisé" {
		t.Fatal("La page remplacée doit rester en place avec le groupe.")
	}
}
