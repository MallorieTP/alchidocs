package run

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Ready décide par document, une fois les pages réunies ; un document qui n'est pas
// prêt n'est ni lu, ni déplacé, ni cité.
func TestReady(t *testing.T) {
	in, o := reportDirs(t)
	for _, n := range []string{"a.jpg", "a (2).jpg", "b.jpg", "b_2.jpg"} {
		put(t, "petit.jpg", filepath.Join(in, n))
	}
	write(t, filepath.Join(in, "oui.docx"), []byte("x"))
	write(t, filepath.Join(in, "non.docx"), []byte("x"))
	read := afterRead(t, "", nil)
	var asked []string
	o.Ready = func(doc, _ []Entry) bool {
		var docNames []string
		for _, e := range doc {
			if want, err := os.Stat(e.Path); err != nil || e.Info.Size() != want.Size() || !e.Info.ModTime().Equal(want.ModTime()) {
				t.Errorf("%s : %v", e.Path, e.Info)
			}
			docNames = append(docNames, filepath.Base(e.Path))
		}
		asked = append(asked, strings.Join(docNames, "+"))
		return docNames[0] == "a.jpg" || docNames[0] == "oui.docx"
	}
	all := []string{"non.docx", "oui.docx", "a.jpg+a (2).jpg", "b.jpg+b_2.jpg"}

	convertibles, autres, err := Preview(o)
	if err != nil || convertibles != 2 || autres != 1 || !reflect.DeepEqual(asked, all) {
		t.Errorf("Preview = %d, %d, %v ; demandé %q", convertibles, autres, err, asked)
	}
	asked = nil
	res := execute(t, o)
	if !reflect.DeepEqual(asked, all) || res.Held != 2 || len(res.Made) != 1 || len(res.Skipped) != 1 || len(res.Warnings) != 0 {
		t.Errorf("demandé %q, %+v", asked, res)
	}
	if want := []string{"a.jpg", "a (2).jpg"}; !reflect.DeepEqual(*read, want) {
		t.Errorf("lu : %q, attendu %q", *read, want)
	}
	if got := rows(t, o.Report); len(got) != 4 {
		t.Errorf("suivi : %q", got)
	}
	wantNames(t, in, "b.jpg", "b_2.jpg", "non.docx")
}

// Un fichier qui change entre la liste et le tour de son document (les documents
// d'avant ont pu prendre du temps) : le document attend, sans être lu.
func TestReadyChangeApresLaListe(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "b.jpg"))
	o.Ready = func(_, _ []Entry) bool { return true }
	afterRead(t, "a.jpg", func() { write(t, filepath.Join(in, "b.jpg"), []byte("début")) })

	res := execute(t, o)

	if len(res.Made) != 1 || res.Held != 1 || len(res.Skipped) != 0 {
		t.Errorf("%+v", res)
	}
	wantNames(t, in, "b.jpg")
	wantNames(t, o.Errors)
}

// Les fichiers en cours d'envoi sont rattachés au document qu'ils complèteront, sans en
// faire partie ; ils restent traités pour eux-mêmes comme tout format non pris en charge.
func TestReadyNomProvisoire(t *testing.T) {
	for name, c := range map[string]struct {
		files, want []string
		alone       bool // sans regroupement
		sensitive   bool // les majuscules distinguent deux fichiers
	}{
		"page suivante":           {[]string{"a.jpg", "a (2).jpg.part", "b.jpg"}, []string{"a (2).jpg.part|", "a.jpg|a (2).jpg.part", "b.jpg|"}, false, false},
		"même page, casse":        {[]string{"a.jpg", "a (2).jpg", "A.JPG.Crdownload"}, []string{"A.JPG.Crdownload|", "a.jpg+a (2).jpg|A.JPG.Crdownload"}, false, false},
		"base qui réunit":         {[]string{"a_2.jpg", "a.jpg.tmp", "a_3.jpg.filepart"}, []string{"a.jpg.tmp|", "a_3.jpg.filepart|", "a_2.jpg|a.jpg.tmp"}, false, false},
		"numéro sans base":        {[]string{"a_1.jpg", "a_2.jpg.part"}, []string{"a_2.jpg.part|", "a_1.jpg|"}, false, false},
		"autre casse, sous Linux": {[]string{"A.jpg", "a (2).jpg", "a.jpg.part"}, []string{"a.jpg.part|", "A.jpg+a (2).jpg|a.jpg.part"}, false, true},
		"sans regroupement":       {[]string{"a.jpg", "a (2).jpg.part", "a.jpg.part"}, []string{"a (2).jpg.part|", "a.jpg.part|", "a.jpg|a.jpg.part"}, true, false},
		"terminaison absente":     {[]string{"a.jpg", "a (2).jpg.bak", "part"}, []string{"a (2).jpg.bak|", "part|", "a.jpg|"}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			setCase(t, c.sensitive)
			in, o := dirs(t)
			o.Group = !c.alone
			for _, n := range c.files {
				put(t, "petit.jpg", filepath.Join(in, n))
			}
			var asked []string
			o.Ready = func(doc, incoming []Entry) bool {
				text := ""
				for i, e := range doc {
					if i > 0 {
						text += "+"
					}
					text += filepath.Base(e.Path)
				}
				text += "|"
				for _, e := range incoming {
					if e.Info == nil {
						t.Errorf("%s sans taille", e.Path)
					}
					text += filepath.Base(e.Path)
				}
				asked = append(asked, text)
				return false
			}
			if _, _, err := Preview(o); err != nil || !reflect.DeepEqual(asked, c.want) {
				t.Errorf("Preview : %q, %v ; attendu %q", asked, err, c.want)
			}
			asked = nil
			if res := execute(t, o); !reflect.DeepEqual(asked, c.want) || res.Held != len(c.want) {
				t.Errorf("Execute : %q, %+v ; attendu %q", asked, res, c.want)
			}
		})
	}
}
