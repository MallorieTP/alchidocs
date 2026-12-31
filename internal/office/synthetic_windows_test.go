package office

// Le seul lanceur réellement exercé ici est un test à données codées en dur.
// Il n'expose aucun chemin d'entrée utilisateur, et ne constitue pas un sandbox.
import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLibreOfficeSynthetic(t *testing.T) {
	if os.Getenv("ALCHIDOCS_RUN_OFFICE_SYNTHETIC") != "1" {
		t.Skip("test volontaire, fichiers fictifs uniquement")
	}
	engine := filepath.Join(os.Getenv("ProgramFiles"), "LibreOffice", "program", "soffice.com")
	if _, e := os.Stat(engine); e != nil {
		t.Fatal(e)
	}
	for _, tool := range []string{"pdfinfo", "pdftoppm", "tesseract"} {
		if _, e := exec.LookPath(tool); e != nil {
			t.Fatal(e)
		}
	}
	cases := []struct {
		name, body string
		markers    []string
	}{
		{"fictif-txt.txt", "ALPHA123 FICTIF\nÉchéance décembre\nArticles : 12\n", []string{"ALPHA123", "FICTIF", "12"}},
		{"fictif-rtf.rtf", `{\rtf1\ansi\ansicpg1252\deff0{\fonttbl{\f0 Liberation Sans;}}\fs36 ALPHA123 FICTIF\par \u201?ch\u233?ance d\u233?cembre\par Articles : 12\par}`, []string{"ALPHA123", "FICTIF", "12"}},
		{"fictif-csv.csv", "Code,Échéance,Articles\nALPHA123,FICTIF,12\nBETA456,Retour,10\n", []string{"ALPHA123", "FICTIF", "12", "10"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			input := filepath.Join(d, c.name)
			if e := os.WriteFile(input, []byte(c.body), 0600); e != nil {
				t.Fatal(e)
			}
			plan, e := Preflight(c.name, []byte(c.body))
			if e != nil {
				t.Fatal(e)
			}
			out := filepath.Join(d, "out")
			profile := filepath.Join(d, "profile")
			if e := os.MkdirAll(filepath.Join(profile, "user"), 0700); e != nil {
				t.Fatal(e)
			}
			if e := os.Mkdir(out, 0700); e != nil {
				t.Fatal(e)
			}
			registry := filepath.Join(profile, "user", "registrymodifications.xcu")
			if e := os.WriteFile(registry, []byte(profileRegistry), 0600); e != nil {
				t.Fatal(e)
			}
			u := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(profile)}
			args, e := fixtureArgs(plan, u.String(), input, out)
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, engine, args...)
			cmd.Dir = d
			// Profile unique, sans contact/personnel ni source externe ; ce test ne
			// bloque toutefois pas le réseau au niveau OS. En cas de dépassement, l'essai
			// ne doit pas être rejoué aveuglément. Aucun fichier reçu du monde extérieur.
			if b, e := cmd.CombinedOutput(); e != nil {
				t.Fatalf("conversion fictive : %v (%s)", e, string(b))
			}
			b, e := os.ReadFile(registry)
			if e != nil || !macroRegistryOK(b) {
				t.Fatal("profil macro très haute non retrouvé")
			}
			pdf := filepath.Join(out, strings.TrimSuffix(c.name, filepath.Ext(c.name))+".pdf")
			b, e = os.ReadFile(pdf)
			if e != nil || len(b) < 8 || len(b) > MaxOutput || !strings.HasPrefix(string(b[:5]), "%PDF-") {
				t.Fatal("sortie PDF invalide")
			}
			original, e := os.ReadFile(input)
			if e != nil || string(original) != c.body {
				t.Fatal("original modifié")
			}
			ctx2, c2 := context.WithTimeout(context.Background(), 30*time.Second)
			defer c2()
			info, e := exec.CommandContext(ctx2, "pdfinfo", pdf).CombinedOutput()
			if e != nil || !strings.Contains(string(info), "Pages:           1") || !strings.Contains(string(info), "Form:            none") || !strings.Contains(string(info), "JavaScript:      no") {
				t.Fatalf("pdfinfo : %v", e)
			}
			prefix := filepath.Join(d, "render")
			if b, e := exec.CommandContext(ctx2, "pdftoppm", "-f", "1", "-l", "1", "-r", "220", "-png", pdf, prefix).CombinedOutput(); e != nil {
				t.Fatalf("rendu : %v (%s)", e, b)
			}
			matches, e := filepath.Glob(prefix + "-*.png")
			if e != nil || len(matches) != 1 {
				t.Fatal("rendu PDF absent")
			}
			ocr, e := exec.CommandContext(ctx2, "tesseract", matches[0], "stdout", "-l", "fra+eng", "--psm", "6").CombinedOutput()
			if e != nil {
				t.Fatalf("OCR : %v", e)
			}
			norm := strings.ToUpper(string(ocr))
			for _, mark := range c.markers {
				if !strings.Contains(norm, mark) {
					t.Errorf("repère %s absent dans %q", mark, norm)
				}
			}
			// Garder uniquement les résultats fictifs et comptes rendus si demandé.
			// Aucun profil, secret ou source externe n'est livré.
			if evidence := os.Getenv("ALCHIDOCS_OFFICE_EVIDENCE"); evidence != "" {
				dir := filepath.Join(evidence, strings.TrimPrefix(filepath.Ext(c.name), "."))
				if e := os.MkdirAll(dir, 0700); e != nil {
					t.Fatal(e)
				}
				for _, src := range []string{input, pdf, matches[0]} {
					contents, e := os.ReadFile(src)
					if e != nil {
						t.Fatal(e)
					}
					dst := filepath.Join(dir, filepath.Base(src))
					f, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
					if e != nil {
						t.Fatal(e)
					}
					if _, e = f.Write(contents); e != nil {
						f.Close()
						t.Fatal(e)
					}
					if e = f.Close(); e != nil {
						t.Fatal(e)
					}
				}
				for _, record := range []struct {
					name    string
					content []byte
				}{{"pdfinfo.txt", info}, {"ocr.txt", ocr}} {
					f, e := os.OpenFile(filepath.Join(dir, record.name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
					if e != nil {
						t.Fatal(e)
					}
					if _, e = f.Write(record.content); e != nil {
						f.Close()
						t.Fatal(e)
					}
					f.Close()
				}
			}
			t.Logf("%s : PDF %d octets, entrée conservée, repères OCR %v ; %s", c.name, len(b), c.markers, fmt.Sprintf("%s", info))
		})
	}
}

func macroRegistryOK(data []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(data))
	found := map[string]bool{}
	itemPath := ""
	prop := ""
	value := false
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return false
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "item":
				itemPath = ""
				for _, a := range el.Attr {
					if a.Name.Local == "path" {
						itemPath = a.Value
					}
				}
			case "prop":
				prop = ""
				for _, a := range el.Attr {
					if a.Name.Local == "name" {
						prop = a.Value
					}
				}
			case "value":
				value = true
			}
		case xml.CharData:
			if itemPath == "/org.openoffice.Office.Common/Security/Scripting" && value {
				want := map[string]string{"MacroSecurityLevel": "3", "DisableMacrosExecution": "true", "BlockUntrustedRefererLinks": "true"}
				if want[prop] != "" && strings.TrimSpace(string(el)) == want[prop] {
					found[prop] = true
				}
			}
		case xml.EndElement:
			if el.Name.Local == "value" {
				value = false
			}
			if el.Name.Local == "prop" {
				prop = ""
			}
			if el.Name.Local == "item" {
				itemPath = ""
			}
		}
	}
	return found["MacroSecurityLevel"] && found["DisableMacrosExecution"] && found["BlockUntrustedRefererLinks"]
}
