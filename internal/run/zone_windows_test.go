package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func setZone(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path+":Zone.Identifier", []byte(text), 0o644); err != nil {
		t.Skip(err) // ce disque n'a pas de flux
	}
}

// Le PDF porte la marque « venu d'Internet » dès qu'un de ses originaux la porte, avec
// la zone la plus stricte.
func TestExecuteMarqueInternet(t *testing.T) {
	in, o := dirs(t)
	at := func(name string) string { return filepath.Join(in, name) }
	write(t, at("a.pdf"), photoPDF(t))
	setZone(t, at("a.pdf"), "[ZoneTransfer]\r\nZoneId=3\r\nHostUrl=https://exemple.test/a.pdf\r\n")
	for _, n := range []string{"b.jpg", "b (2).jpg", "c.jpg", "c (2).jpg", "d.jpg", "e.jpg", "f.jpg"} {
		put(t, "petit.jpg", at(n))
	}
	setZone(t, at("b (2).jpg"), "[ZoneTransfer]\r\nZoneId=3\r\n")
	setZone(t, at("c.jpg"), "[ZoneTransfer]\r\nzoneid = 4\r\n")
	setZone(t, at("c (2).jpg"), "[ZoneTransfer]\r\nZoneId=3\r\n")
	setZone(t, at("e.jpg"), "[ZoneTransfer]\r\nZoneId=1\r\n")             // intranet
	setZone(t, at("f.jpg"), strings.Repeat("x", 5000)+"\r\nZoneId=3\r\n") // au-delà de 4 Ko

	if res := execute(t, o); res.ExitCode() != 0 {
		t.Fatalf("Result = %+v", res)
	}
	for name, want := range map[string]string{
		"a.pdf": "[ZoneTransfer]\r\nZoneId=3\r\n", "b.pdf": "[ZoneTransfer]\r\nZoneId=3\r\n", "c.pdf": "[ZoneTransfer]\r\nZoneId=4\r\n",
		"d.pdf": "", "e.pdf": "", "f.pdf": "",
	} {
		if got, _ := os.ReadFile(filepath.Join(o.Out, name) + ":Zone.Identifier"); string(got) != want {
			t.Errorf("%s : %q, attendu %q", name, got, want)
		}
	}
}

// Rangé par copie (autre disque), un original garde la marque et sa date, même en lecture
// seule : écrire la marque change la date, et échoue sur un fichier en lecture seule.
func TestMarqueInternetApresCopie(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	date := time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)
	for _, name := range []string{"macro.docm", "photo.jpg", "protege.docm", "sans marque.docm"} {
		path := filepath.Join(in, name)
		put(t, "petit.jpg", path)
		if name != "sans marque.docm" {
			setZone(t, path, "[ZoneTransfer]\r\nZoneId=3\r\nHostUrl=https://exemple.test/x\r\n")
		}
		if err := os.Chtimes(path, date, date); err != nil {
			t.Fatal(err)
		}
	}
	setAttributes(t, filepath.Join(in, "protege.docm"), windows.FILE_ATTRIBUTE_READONLY)

	execute(t, o)

	for path, want := range map[string]string{
		filepath.Join(o.Errors, "macro.docm"):       "[ZoneTransfer]\r\nZoneId=3\r\n",
		filepath.Join(o.Done, "photo.jpg"):          "[ZoneTransfer]\r\nZoneId=3\r\n",
		filepath.Join(o.Errors, "protege.docm"):     "[ZoneTransfer]\r\nZoneId=3\r\n",
		filepath.Join(o.Errors, "sans marque.docm"): "",
	} {
		if got, _ := os.ReadFile(path + ":Zone.Identifier"); string(got) != want {
			t.Errorf("%s : marque %q, attendu %q", filepath.Base(path), got, want)
		}
		if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(date) {
			t.Errorf("%s : %v, %v ; attendu la date %v", filepath.Base(path), info, err, date)
		}
	}
	if path := filepath.Join(o.Errors, "protege.docm"); attributes(t, path)&windows.FILE_ATTRIBUTE_READONLY == 0 {
		t.Error("lecture seule perdue")
	}
	setAttributes(t, filepath.Join(o.Errors, "protege.docm"), windows.FILE_ATTRIBUTE_NORMAL)
}
