package tableau

import "testing"

func TestImageFiltreeHorsGrille(t *testing.T) {
	for _, filter := range []string{"CCF", "CCITTFaxDecode", "Autre"} {
		img := "BI /W 8 /H 1 /BPC 1 /CS /G /F /" + filter + " ID xEIy EI x\xff\x01 EI Q "
		body := lattice + at(20, 70, "Stock") + at(130, 30, "17")
		check(t, one(t, pdf("q 20 0 0 20 20 210 cm "+img+body)), "Stock|", "|17")
		refused(t, pdf(body+"q 20 0 0 20 20 20 cm "+img), uncertain)
	}
}

func TestFinImageIncertaine(t *testing.T) {
	for _, end := range []string{"xEI", "x EIabc", "x EI \xff"} {
		_, err := Extract(t.Context(), pdf(lattice+at(20, 70, "Stock")+"BI /W 8 /H 1 /BPC 1 /CS /G /F /CCF ID "+end), Options{})
		if err != ErrUnreadable {
			t.Error(end, err)
		}
	}
}
