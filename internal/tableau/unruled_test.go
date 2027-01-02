package tableau

import (
	"slices"
	"testing"
)

func TestUnruled(t *testing.T) {
	grid := stock("Atelier", "Stock", "Vis", "12")
	empty := "q 1 0 0 1 0 90 cm " + lattice + "Q "
	extra := at(20, 270, "Zone") + at(170, 270, "Releve") +
		at(20, 250, "Four") + at(170, 250, "22,5") +
		at(20, 230, "Salle") + at(170, 230, "19,5") +
		at(20, 210, "Stock") + at(170, 210, "18,0")
	const reason = "tableau sans quadrillage non repris"
	r := read(t, pdf(grid+extra, grid+empty+extra, lattice+extra, extra))
	if !slices.Equal(r.Issues, []Issue{{Page: 1, Reason: reason}, {Page: 2, Reason: reason}, {Page: 3, Reason: reason}}) ||
		!slices.Equal(r.Empty, []int{4}) || len(r.Tables) != 2 {
		t.Fatal(r)
	}
	for _, table := range r.Tables {
		check(t, table, "Atelier|Stock", "Vis|12")
	}
	r = read(t, pdf(lattice+at(107, 30, "37")+extra))
	if len(r.Issues) != 2 || r.Issues[1].Reason != reason || len(r.Tables) != 0 {
		t.Fatal(r)
	}
	r = read(t, pdf(extra), 1)
	if !slices.Equal(r.Issues, []Issue{{Page: 1, Reason: absent}}) {
		t.Fatal(r)
	}
}

func TestUnruledAlignment(t *testing.T) {
	// Première colonne centrée, seconde alignée à droite.
	rows := at(46, 240, "12") + at(194, 240, "8") +
		at(43, 220, "120") + at(189, 220, "18") +
		at(40, 200, "1200") + at(183, 200, "108")
	r := read(t, pdf(lattice+rows))
	if len(r.Issues) != 1 || r.Issues[0].Reason != "tableau sans quadrillage non repris" {
		t.Fatal(r)
	}
}

func TestUnruledOtherText(t *testing.T) {
	pair := func(y int, a, b string) string { return at(15, y, a) + at(155, y, b) }
	for name, body := range map[string]string{
		"courrier":     pair(260, "Service technique", "Salle de lecture") + pair(245, "Atelier du nord", "Secteur jeunesse") + pair(230, "Bureau 2", "Niveau 1"),
		"pied":         pair(25, "Entretien", "Page 1"),
		"signatures":   pair(230, "Controle", "Validation") + pair(170, "Atelier", "Bibliotheque"),
		"colonnes":     pair(270, "Le stock de vis", "Les livres sont") + pair(255, "est verifie avant", "ranges dans la") + pair(240, "chaque ouverture.", "salle de lecture."),
		"liste":        pair(210, "1.", "Nettoyer") + pair(190, "2.", "Verifier") + pair(170, "3.", "Ranger"),
		"legendes":     pair(260, "Figure 1", "Plan du rez") + pair(240, "Figure 2", "Plan du haut") + pair(220, "Figure 3", "Plan du sous-sol"),
		"irregulier":   pair(270, "Salle", "18") + pair(250, "Four", "22") + pair(215, "Reserve", "20"),
		"interruption": pair(270, "Salle", "18") + pair(250, "Four", "22") + at(15, 240, "Note") + pair(230, "Reserve", "20"),
		"decale":       pair(270, "Salle", "18") + pair(250, "Four", "22") + at(15, 230, "Reserve") + at(180, 230, "20"),
	} {
		t.Run(name, func(t *testing.T) {
			one(t, pdf("q 1 0 0 1 0 50 cm "+lattice+at(15, 30, "14")+"Q "+body))
		})
	}
}
