package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestPasse9Champs(t *testing.T) {
	for text, want := range map[string]string{
		"Choix ☐ ou ☑":  "cases à cocher",
		"Trajet → port": "symboles saisis",
		"Étiquette </t></r><fldSimple instr=\"INCONNU\"><r><t>bleu</t></r></fldSimple><r><t>": "non reconnus",
		"Départ </t><fldChar fldCharType=\"begin\"/><fldChar fldCharType=\"end\"/><t>":        "non reconnus",
	} {
		i, e := Preflight("atelier.docx", wordDocument(t, text))
		if e != nil || !strings.Contains(i.note(), want) {
			t.Error(want, e, i.note())
		}
	}
	p := append(wordParts("Sommet"), [2]string{"word/autre.xml", "<styles xmlns=\"" + wordNS + "\"/>"})
	i, e := Preflight("montagne.docx", zipData(t, p))
	if e != nil || !strings.Contains(i.note(), "styles") {
		t.Error(e, i.note())
	}
}
func TestPasse9SignetsSuperposes(t *testing.T) {
	var b strings.Builder
	b.WriteString("Plan </t></r>")
	for n := range 96 {
		fmt.Fprintf(&b, "<bookmarkStart name=\"parc%d\" id=\"%d\"/>", n, n)
	}
	const s = "Chêne Frêne Bouleau Érable Pin Sapin If Saule "
	b.WriteString("<r><t>" + s + "</t></r>")
	for n := range 96 {
		fmt.Fprintf(&b, "<bookmarkEnd id=\"%d\"/><fldSimple instr=\"REF parc%d\"><r><t>Allée </t></r></fldSimple>", n, n)
	}
	i, e := Preflight("parc.docx", wordDocument(t, b.String()+"<r><t>Fin"))
	if e != nil {
		t.Fatal(e)
	}
	check := func(repeat string) error {
		return i.compare(t.Context(), i.text.String(), "", "Plan "+s+strings.Repeat(repeat, 96)+"Fin", 1, 500)
	}
	if check("Allée ") != nil || !strings.Contains(i.note(), "renvois") || !errors.Is(check(s), missing) {
		t.Fatal(i.note())
	}
}
func TestPasse9Budget(t *testing.T) {
	s := strings.Repeat("a ", 1000000)
	if e := compareText(s, s); e != nil {
		t.Fatal(e)
	}
	if e := compareText(s+"a", s); !errors.Is(e, ErrLimit) {
		t.Fatal(e)
	}
}
func TestPasse9Panique(t *testing.T) {
	data := wordDocument(t, "Céramique")
	pdf, _, why, e := prepare(t.Context(), "vase.docx", data, func(context.Context, []byte) ([]byte, error) { panic("détail confidentiel") })
	if e != nil || pdf != nil || why == "" || strings.Contains(why, "confidentiel") {
		t.Fatal(e, why)
	}
}

func words(text string, visit func(string)) {
	_, err := scanWords(context.Background(), text, func(w string) error { visit(w); return nil })
	if err != nil {
		panic(err)
	}
}

func TestPasse9Memoire(t *testing.T) {
	v := vocabulary{ids: map[string]uint32{}, remaining: []int{0}}
	v.id("lilas")
	v.memory = maxWordMemory - 64
	var ids []uint32
	if _, e := v.appendText(t.Context(), &ids, "lilas"); e != nil {
		t.Fatal(e)
	}
	if _, e := v.appendText(t.Context(), &ids, "lilas"); !errors.Is(e, ErrLimit) || len(ids) != 1 {
		t.Fatal(e, ids)
	}
}

func TestPasse9Annulation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := 0
	_, e := scanWords(ctx, strings.Repeat("pin ", 20000), func(string) error { n++; cancel(); return nil })
	if !errors.Is(e, context.Canceled) || n > 2048 {
		t.Fatal(e, n)
	}
}

func TestPasse9PanneControle(t *testing.T) {
	i := inspection{running: []runningPart{{textSpan{-1, 2}, "hdr"}}}
	if e := i.compare(t.Context(), "Port", "", "Port", 1, 4); !errors.Is(e, incomplete) {
		t.Fatal(e)
	}
	if e := compareText("Bassin", "Bassin"); e != nil {
		t.Fatal(e)
	}
}
