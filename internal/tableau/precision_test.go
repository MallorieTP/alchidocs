package tableau

import "testing"

func TestEspacement(t *testing.T) {
	for _, s := range []string{"[(2) -200 (0) -200 (2) -200 (7)] TJ", "(2) Tj 7.56 0 Td (0) Tj 7.56 0 Td (2) Tj 7.56 0 Td (7) Tj"} {
		b := pdf(lattice + "BT /F 10 Tf 20 30 Td " + s + " ET")
		wantCells(t, b, map[string]string{"A2": "inlineStr:2 0 2 7"})
	}
}

func TestEspacementIncomplet(t *testing.T) {
	check(t, one(t, pdf(lattice+"BT /F 10 Tf 20 30 Td [(1) -200 (2) -200 (34)] TJ ET")), "|", "1 2 34|")
	check(t, one(t, pdf(lattice+"BT /F 10 Tf 20 30 Td 2 Tc (12 34) Tj ET")), "|", "12 34|")
}

func TestTonsDirects(t *testing.T) {
	const res = "/ColorSpace << /T [/Separation /Noir /DeviceGray 4 0 R] /D [/DeviceN [/Noir /Bleu] /DeviceRGB 4 0 R] /P [/Indexed /DeviceGray 1 <00ff>] >>"
	extra := []string{"<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >>"}
	for _, v := range []struct{ cs, data string }{{"T", "x EI Q"}, {"D", "x EI Qx EI Q"}, {"P", "x EI Q"}, {"Autre", "abcdef"}} {
		img := "q 10 0 0 10 20 180 cm BI /W 6 /H 1 /BPC 8 /CS /" + v.cs + " ID " + v.data + " EI Q "
		b := build(simple, extra, "", "", res, img+lattice+at(20, 70, "Effectif")+at(120, 30, "17"))
		wantCells(t, b, map[string]string{"A1": "inlineStr:Effectif", "B2": "n:17"})
	}
}

func TestImageSansMesure(t *testing.T) {
	for _, spec := range []string{"/W 1 /H 1 /CS /Autre", "/W 1 /H 1 /BPC 3 /CS /G"} {
		img := "q 10 0 0 10 20 180 cm BI " + spec + " ID x EI Q "
		check(t, one(t, pdf(img+lattice+at(20, 30, "17"))), "|", "17|")
	}
}

func TestFinAmbigue(t *testing.T) {
	img := "q BI /W 1 /H 1 /BPC 8 /CS /G /F /Autre ID x EI BT /F 10 Tf 20 30 Td (99) Tj ET Q % EI Q\n"
	r := read(t, pdf(lattice+img, lattice+at(20, 30, "17")))
	if len(r.Issues) != 1 || r.Issues[0].Page != 1 || len(r.Tables) != 1 || r.Tables[0].FirstPage != 2 {
		t.Fatal(r)
	}
	check(t, r.Tables[0], "|", "17|")
}

func TestRoundedAdvance(t *testing.T) {
	a := one(t, pdf(lattice+"BT /F 10 Tf 2 Tc 20 30 Td (20) Tj 15.1 0 Td (27) Tj ET"))
	if c := a.Rows[1][0]; c.Kind != Number || c.Number != "2027" {
		t.Fatal(c)
	}
}
