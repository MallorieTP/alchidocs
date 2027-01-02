package tableau

import (
	"reflect"
	"testing"
)

func TestI4Empty(t *testing.T) {
	r := read(t, pdf(stock("Section", "Effectif", "Lecture", "14"), "", at(15, 30, "Entretien"), lattice+at(107, 30, "37")))
	if !reflect.DeepEqual(r.Empty, []int{2, 3}) || len(r.Issues) != 1 || r.Issues[0].Page != 4 {
		t.Fatal(r)
	}
}

func TestI5MaxBytes(t *testing.T) {
	if MaxBytes != 128<<20 {
		t.Fatal(MaxBytes)
	}
}
