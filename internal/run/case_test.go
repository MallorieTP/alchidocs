package run

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
)

// setCase choisit si les majuscules distinguent deux fichiers.
func setCase(t *testing.T, sensitive bool) {
	t.Helper()
	old := caseSensitive
	caseSensitive = sensitive
	t.Cleanup(func() { caseSensitive = old })
}

func TestSameName(t *testing.T) {
	for _, c := range []struct {
		sensitive bool
		a, b      string
		same      bool
	}{
		{false, "/x/A.jpg", "/x/a.JPG", true},
		{false, "/x/É.jpg", "/x/é.jpg", true},
		{false, "/x/a.jpg", "/x/b.jpg", false},
		{true, "/x/A.jpg", "/x/a.jpg", false},
		{true, "/x/a.jpg", "/x/a.jpg", true},
	} {
		if got := pathKey(c.a, c.sensitive) == pathKey(c.b, c.sensitive); got != c.same {
			t.Errorf("%+v : %v", c, got)
		}
	}
}

// Deux noms qui ne diffèrent que par la casse : un seul fichier sous Windows, deux
// ailleurs. Désignés un à un, ils se trouvent tous deux sous Windows aussi. Le premier cas
// ne se joue que là : c'est le disque qui dit si les deux noms sont un même fichier.
func TestListeCasse(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "A.jpg"))
	upper := filepath.Join(filepath.Dir(in), "ENTREE")
	put(t, "petit.jpg", filepath.Join(upper, "b.jpg"))
	o.In = []string{filepath.Join(in, "a.jpg"), filepath.Join(in, "A.jpg"), filepath.Join(in, "a.jpg"), filepath.Join(upper, "b.jpg")}
	for sensitive, want := range map[bool]string{
		false: in + "[a.jpg b.jpg]",
		true:  in + "[a.jpg A.jpg]" + upper + "[b.jpg]",
	} {
		if !sensitive && runtime.GOOS != "windows" {
			continue
		}
		setCase(t, sensitive)
		again := o
		folders, _, err := list(&again)
		got := ""
		for _, f := range folders {
			got += fmt.Sprint(f.dir, f.names)
		}
		if err != nil || got != want {
			t.Errorf("majuscules distinguées %v : %v, %v ; attendu %v", sensitive, got, err, want)
		}
	}
}
