package ui

import (
	"bufio"
	"strings"
	"testing"

	"alchidocs/internal/cli"
)

func TestWordChoixClavier(t *testing.T) {
	old := stdin
	t.Cleanup(func() { stdin = old })
	for _, tc := range []struct {
		answer        string
		word, proceed bool
	}{{"\n", true, true}, {"e\n", false, true}, {"w\n", true, true}, {"n\n", true, false}, {"", true, false}} {
		stdin = bufio.NewReader(strings.NewReader(tc.answer))
		initial := cli.Form{Word: true, Dropped: true}
		if tc.answer == "w\n" {
			initial.Excel, initial.Word = true, false
		}
		chosen, ok, err := (&Windows{}).ShowForm(initial, func(f cli.Form) (string, bool) { return "1 PDF à lire.", f.Word != f.Excel })
		if err != nil || ok != tc.proceed || chosen.Word != tc.word || chosen.Excel == tc.word {
			t.Fatal(tc, chosen, ok, err)
		}
	}
}
