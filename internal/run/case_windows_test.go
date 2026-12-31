package run

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// distinguishCase demande à Windows de distinguer les majuscules dans un dossier
// vide, comme Linux. L'essai est passé si Windows refuse.
func distinguishCase(t *testing.T, dir string) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	const caseSensitiveDir = 1
	flags := uint32(caseSensitiveDir)
	var status windows.IO_STATUS_BLOCK
	if err := windows.NtSetInformationFile(h, &status, (*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)), windows.FileCaseSensitiveInformation); err != nil {
		t.Skipf("dossier sensible à la casse refusé : %v", err)
	}
}

// De vrais fichiers « A » et « a » côte à côte, avec le vrai moteur : deux PDF, deux
// originaux rangés, que les dossiers d'arrivée distinguent les majuscules ou non.
func TestExecuteCasse(t *testing.T) {
	for name, all := range map[string]bool{"partout": true, "entrée seulement": false} {
		t.Run(name, func(t *testing.T) {
			setCase(t, true)
			in, o := dirs(t)
			distinguishCase(t, in)
			if all {
				for _, dir := range []string{o.Out, o.Done, o.Errors} {
					mkdir(t, dir)
					distinguishCase(t, dir)
				}
			}
			put(t, "petit.jpg", filepath.Join(in, "A.jpg"))
			put(t, "scan.png", filepath.Join(in, "a.jpg"))
			put(t, "petit.jpg", filepath.Join(in, "a (2).jpg"))
			write(t, filepath.Join(in, "N.docx"), []byte("un"))
			write(t, filepath.Join(in, "n.docx"), []byte("deux"))
			wantNames(t, in, "A.jpg", "a.jpg", "a (2).jpg", "N.docx", "n.docx")
			before := map[[32]byte]int{}
			for _, n := range names(t, in) {
				before[sum(t, filepath.Join(in, n))]++
			}

			res := execute(t, o)

			if len(res.Made) != 2 || res.Made[0].Pages != 1 || res.Made[1].Pages != 2 || len(res.Skipped) != 2 || len(res.Warnings) != 0 {
				t.Errorf("Result = %+v", res)
			}
			wantNames(t, in)
			if all {
				wantNames(t, o.Out, "A.pdf", "a.pdf")
				wantNames(t, o.Done, "A.jpg", "a.jpg", "a (2).jpg")
				wantNames(t, o.Errors, "N.docx", "n.docx")
			} else {
				wantNames(t, o.Out, "A.pdf", "a (2).pdf")
			}
			after := map[[32]byte]int{}
			for _, dir := range []string{o.Done, o.Errors} {
				for _, n := range names(t, dir) {
					after[sum(t, filepath.Join(dir, n))]++
				}
			}
			for h, n := range before {
				if after[h] != n {
					t.Errorf("%d originaux de même contenu, attendu %d", after[h], n)
				}
			}
			for _, m := range res.Made {
				if _, err := os.Stat(m.PDF); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

// Des noms que Windows distingue et que les minuscules confondent : aucun fichier n'est
// passé sous silence, et la page d'un document ne part pas avec l'autre.
func TestExecuteNomsJumeaux(t *testing.T) {
	for name, c := range map[string]struct {
		sensitive bool // le dossier distingue les majuscules
		files     []string
		pdfs      []string
	}{
		"i turc":        {false, []string{"istanbul.jpg", "\u0130STANBUL.jpg", "\u0130STANBUL (2).jpg"}, []string{"istanbul.pdf", "\u0130STANBUL.pdf"}},
		"signe kelvin":  {false, []string{"k77.jpg", "\u212a77.jpg"}, []string{"k77.pdf", "\u212a77.pdf"}},
		"s dur":         {false, []string{"stra\u00dfe.jpg", "STRA\u1e9eE.jpg"}, []string{"stra\u00dfe.pdf", "STRA\u1e9eE.pdf"}},
		"majuscule":     {true, []string{"Scan.jpg", "scan.jpg"}, []string{"Scan.pdf", "scan (2).pdf"}},
		"trois noms":    {true, []string{"I.jpg", "i.jpg", "\u0130.jpg"}, []string{"I.pdf", "i (2).pdf", "\u0130.pdf"}},
		"non convertis": {false, []string{"k.docx", "\u212a.docx"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			in, o := dirs(t)
			if c.sensitive {
				distinguishCase(t, in)
			}
			for _, file := range c.files {
				put(t, "petit.jpg", filepath.Join(in, file))
			}
			wantNames(t, in, c.files...)
			if a, b, err := Preview(o); a+b != len(c.files) || err != nil {
				t.Errorf("Preview : %d, %d, %v", a, b, err)
			}

			res := execute(t, o)

			if len(res.Made) != len(c.pdfs) || len(res.Skipped) != len(names(t, o.Errors)) || len(res.Warnings) != 0 {
				t.Errorf("Result = %+v", res)
			}
			wantNames(t, in)
			wantNames(t, o.Out, c.pdfs...)
			if n := len(names(t, o.Done)) + len(names(t, o.Errors)); n != len(c.files) {
				t.Errorf("%d originaux rangés, attendu %d", n, len(c.files))
			}
		})
	}
}

// Désigné plusieurs fois, sous des casses différentes, un fichier ne compte qu'une fois ;
// deux noms du même fichier (lien physique) sont deux fichiers.
func TestListeJumeauxDesignesDeuxFois(t *testing.T) {
	in, o := dirs(t)
	upper := filepath.Join(filepath.Dir(in), "ENTREE")
	put(t, "petit.jpg", filepath.Join(in, "k.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "\u212a.jpg"))
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	want := []string{"a.jpg", "k.jpg", "\u212a.jpg"}
	if err := os.Link(filepath.Join(in, "k.jpg"), filepath.Join(in, "\u0130.jpg")); err == nil {
		if err := os.Link(filepath.Join(in, "k.jpg"), filepath.Join(in, "i.jpg")); err != nil {
			t.Fatal(err)
		}
		want = append(want, "i.jpg", "\u0130.jpg")
	}
	slices.Sort(want)
	for _, list2 := range [][]string{{in}, {in, in}, {in, upper}, {in, filepath.Join(in, "A.JPG"), filepath.Join(upper, "\u212a.jpg"), filepath.Join(in, "K.JPG")}} {
		again := o
		again.In = list2
		folders, ignored, err := list(&again)
		if err != nil || len(folders) != 1 || len(ignored) != 0 {
			t.Fatalf("%q : %+v, %v, %v", list2, folders, ignored, err)
		}
		got := slices.Sorted(slices.Values(folders[0].names))
		if !slices.Equal(got, want) {
			t.Errorf("%q : %q, attendu %q", list2, got, want)
		}
	}
}

// Deux dossiers dont les noms se confondent en minuscules restent deux dossiers.
func TestExecuteDossiersJumeaux(t *testing.T) {
	in, o := dirs(t)
	a, b := filepath.Join(in, "Stock", "a.jpg"), filepath.Join(in, "Stoc\u212a", "b.jpg")
	c, d := filepath.Join(in, "Stock", "doc.jpg"), filepath.Join(in, "Stoc\u212a", "doc (2).jpg")
	o.In = []string{a, b, c, d}
	for _, path := range o.In {
		put(t, "petit.jpg", path)
	}
	res := execute(t, o)
	if len(res.Made) != 4 || len(res.Skipped) != 0 || len(res.Warnings) != 0 {
		t.Errorf("Result = %+v", res)
	}
	wantNames(t, o.Done, "a.jpg", "b.jpg", "doc.jpg", "doc (2).jpg")
}
