package run

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestFluxRangement(t *testing.T) {
	for _, mode := range []string{"copie", "autre disque", "trop de flux"} {
		t.Run(mode, func(t *testing.T) {
			in, o := dirs(t)
			if mode == "autre disque" {
				o.Done = otherVolume(t)
			} else {
				forceCopy(t)
			}
			src := filepath.Join(in, "Plan.jpg")
			put(t, "petit.jpg", src)
			setZone(t, src, "[ZoneTransfer]\r\nZoneId=3\r\n")
			count := 2
			if mode == "trop de flux" {
				count = 65
			}
			for i := range count {
				write(t, fmt.Sprintf("%s:annexe%d", src, i), []byte{0, 255, byte(i)})
			}
			setAttributes(t, src, windows.FILE_ATTRIBUTE_READONLY)
			res := execute(t, o)
			if mode == "autre disque" && withoutStreams(o.Done) { // exFAT : rien ne doit se perdre
				wantNames(t, in, "Plan.jpg")
				wantNames(t, o.Done)
				if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "flux") {
					t.Fatal("Le refus du disque doit être expliqué.")
				}
				return
			}
			if mode == "trop de flux" {
				wantNames(t, in, "Plan.jpg")
				wantNames(t, o.Done)
				if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "64") || strings.Contains(res.Warnings[0], "annexe0") {
					t.Fatal("Le dépassement doit être signalé sans citer les noms des flux.")
				}
				return
			}
			dst := filepath.Join(o.Done, "Plan.jpg")
			if res.ExitCode() != 0 || zoneOf(dst) != 3 || attributes(t, dst)&windows.FILE_ATTRIBUTE_READONLY == 0 {
				t.Fatal("La copie doit conserver sa marque et la lecture seule.")
			}
			for i := range count {
				data, err := os.ReadFile(fmt.Sprintf("%s:annexe%d", dst, i))
				if err != nil || string(data) != string([]byte{0, 255, byte(i)}) {
					t.Fatal("Un flux est absent ou différent.")
				}
			}
		})
	}
}

func TestFluxRangementRefuse(t *testing.T) {
	for _, mode := range []string{"destination", "taille"} {
		t.Run(mode, func(t *testing.T) {
			forceCopy(t)
			in, o := dirs(t)
			src := filepath.Join(in, "Plan.jpg")
			put(t, "petit.jpg", src)
			setZone(t, src, "[ZoneTransfer]\r\nZoneId=3\r\n")
			write(t, src+":complement", []byte{1})
			if mode == "taille" {
				if err := os.Truncate(src+":complement", 64<<20+1); err != nil {
					t.Fatal(err)
				}
			} else {
				old := verify
				t.Cleanup(func() { verify = old })
				verify = func(tmp string, digest []byte) error {
					if err := old(tmp, digest); err != nil {
						return err
					}
					setAttributes(t, tmp, windows.FILE_ATTRIBUTE_READONLY)
					return nil
				}
			}
			res := execute(t, o)
			wantNames(t, in, "Plan.jpg")
			wantNames(t, o.Done)
			if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "flux") || strings.Contains(res.Warnings[0], "complement") {
				t.Fatal("Un refus doit être expliqué sans révéler le nom du flux.")
			}
		})
	}
}

func TestFluxRangementRetour(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	a, b := filepath.Join(in, "Plan.jpg"), filepath.Join(in, "Plan (2).jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	setZone(t, a, "[ZoneTransfer]\r\nZoneId=4\r\n")
	write(t, a+":notes", []byte{1, 2, 3})
	prior := filepath.Join(o.Done, "Plan.jpg")
	write(t, prior, []byte("déjà rangé"))
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(src, dst string) error {
		if src == b {
			return errNoSafeMove
		}
		return old(src, dst)
	}
	res := execute(t, o)
	if len(res.Warnings) != 1 || res.ManualReview || len(res.Unmoved) != 2 {
		t.Fatal("Le groupe doit revenir sans conflit.")
	}
	wantNames(t, in, "Plan.jpg", "Plan (2).jpg")
	wantNames(t, o.Done, "Plan.jpg")
	if string(read(t, prior)) != "déjà rangé" || zoneOf(a) != 4 {
		t.Fatal("Le fichier précédent ou la marque a changé.")
	}
	data, err := os.ReadFile(a + ":notes")
	if err != nil || string(data) != "\x01\x02\x03" {
		t.Fatal("Le flux n'a pas suivi le retour.")
	}
}

func TestFluxRangementMemeDisque(t *testing.T) {
	in, o := dirs(t)
	a := filepath.Join(in, "Plan.jpg")
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", filepath.Join(in, "Plan (2).jpg"))
	setZone(t, a, "[ZoneTransfer]\r\nZoneId=4\r\n")
	for i := range 65 {
		write(t, fmt.Sprintf("%s:note%d", a, i), []byte{byte(i)})
	}
	if res := execute(t, o); res.ExitCode() != 0 {
		t.Fatal("Un renommage doit conserver les flux sans limite de copie.")
	}
	for i := range 65 {
		data, err := os.ReadFile(fmt.Sprintf("%s:note%d", filepath.Join(o.Done, "Plan.jpg"), i))
		if err != nil || len(data) != 1 || data[0] != byte(i) {
			t.Fatal("Un flux est absent ou différent après renommage.")
		}
	}
}

func TestRangementSansMarque(t *testing.T) {
	forceCopy(t)
	in, o := dirs(t)
	src := filepath.Join(in, "Atelier.jpg")
	put(t, "petit.jpg", src)
	setZone(t, src, "[ZoneTransfer]\r\nZoneId=3\r\n")
	if zoneOf(src) != 3 {
		t.Fatal("La photo de départ doit porter la marque.")
	}
	before := sum(t, src)
	// La lecture seule empêche la pose de la marque sur la copie vérifiée.
	old := verify
	t.Cleanup(func() { verify = old })
	verify = func(path string, digest []byte) error {
		if err := old(path, digest); err != nil {
			return err
		}
		setAttributes(t, path, windows.FILE_ATTRIBUTE_READONLY)
		return nil
	}
	res := execute(t, o)
	if res.ExitCode() != 0 || len(res.Made) != 1 || zoneOf(res.Made[0].PDF) != 3 {
		t.Fatalf("Le rangement a échoué ou le PDF a perdu sa marque. %v", res.Warnings)
	}
	wantNames(t, in)
	wantNames(t, o.Done, "Atelier.jpg")
	dst := filepath.Join(o.Done, "Atelier.jpg")
	if zoneOf(dst) != 0 || sum(t, dst) != before {
		t.Fatal("La copie doit être intacte et sans marque.")
	}
}

func TestFluxGroupeSecondDisque(t *testing.T) {
	dest := otherVolume(t)
	in, o := dirs(t)
	o.Done = dest
	first, second := "Classe.jpg", "Classe (2).jpg"
	a, b := filepath.Join(in, first), filepath.Join(in, second)
	put(t, "petit.jpg", a)
	put(t, "petit.jpg", b)
	const data = "Annexe\x00\xff"
	write(t, b+":notes", []byte(data))
	before := [2][32]byte{sum(t, a), sum(t, b)}
	// Mesurer la capacité du disque indépendamment du contrôle du moteur.
	probePath := filepath.Join(dest, "essai")
	write(t, probePath, nil)
	noStreams := os.WriteFile(probePath+":notes", []byte(data), 0600) != nil
	if !noStreams && string(read(t, probePath+":notes")) != data {
		t.Fatal("Le disque ne restitue pas les données écrites.")
	}
	if err := os.Remove(probePath); err != nil {
		t.Fatal(err)
	}
	res := execute(t, o)
	if res.ManualReview || len(res.Made) != 1 || pageCount(t, res.Made[0].PDF) != 2 {
		t.Fatal("Le PDF doit contenir les deux pages et le rangement doit être certain.")
	}
	kept := dest
	if noStreams {
		kept = in
		wantNames(t, dest)
		if res.ExitCode() != 1 || len(res.Unmoved) != 2 || len(res.Warnings) != 1 ||
			!strings.Contains(res.Warnings[0], second) || !strings.Contains(res.Warnings[0], "flux") {
			t.Fatalf("Le refus du flux doit être signalé. %v", res.Warnings)
		}
	} else {
		wantNames(t, in)
		if res.ExitCode() != 0 || len(res.Unmoved) != 0 {
			t.Fatalf("Le rangement a échoué. %v", res.Warnings)
		}
	}
	wantNames(t, kept, first, second)
	a, b = filepath.Join(kept, first), filepath.Join(kept, second)
	if [2][32]byte{sum(t, a), sum(t, b)} != before || string(read(t, b+":notes")) != data {
		t.Fatal("Le contenu des pages ou du flux a changé.")
	}
}
