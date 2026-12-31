package main

import (
	"strings"
	"testing"
)

func TestPasse12Variantes(t *testing.T) {
	for _, role := range []string{"header", "footer"} {
		for _, variant := range []string{"first", "even", "default"} {
			t.Run(role+"/"+variant, func(t *testing.T) {
				p := section11(role, "word/"+role+"1.xml", variant)
				// La perte éventuelle du seul mot de la variante reste sous le seuil de refus.
				p[2][1] = strings.Replace(p[2][1], "Phare", strings.Repeat("Le soleil éclaire les dunes et le rivage. ", 15), 1)
				note := checkDocument(t, "littoral.docx", zipData(t, p))
				if strings.Contains(note, "non affichés dans Word") != (variant != "default") {
					t.Fatal(note)
				}
			})
		}
	}
}

func TestPasse12Annexes(t *testing.T) {
	p := linked12("package", "word/embeddings/objet.bin", "inerte")
	p[1][1] = strings.Replace(p[1][1], "</Relationships>", `<Relationship Id="vue" Type="`+relNS+`/metadata/thumbnail" Target="docProps/thumbnail.jpeg"/></Relationships>`, 1)
	p = append(p, [2]string{"docProps/thumbnail.jpeg", "aperçu"})
	note := checkDocument(t, "relief.docx", zipData(t, p))
	if !strings.Contains(note, "Objets incorporés") {
		t.Fatal(note)
	}
}
