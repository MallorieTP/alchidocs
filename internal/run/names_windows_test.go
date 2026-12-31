package run

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Un nom qui finit par un point ou une espace ne s'ouvre pas sous Windows : c'est un autre
// fichier, le vrai, qui serait lu et rangé à sa place, en double.
func TestExecuteNomAPointFinal(t *testing.T) {
	in, o := dirs(t)
	put(t, "petit.jpg", filepath.Join(in, "NOTE 77.jpg"))
	photo := read(t, filepath.Join(in, "NOTE 77.jpg"))
	for _, n := range []string{"NOTE 77.jpg.", "NOTE 78.jpg ", "dossier."} {
		// Seul ce préfixe permet de créer un tel nom.
		if err := os.WriteFile(`\\?\`+filepath.Join(in, n), photo, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(`\\?\` + filepath.Join(in, n)) })
	}
	mkdir(t, filepath.Join(in, "dossier"))

	res := execute(t, o)

	const reason = "fichier ignoré (nom terminé par un point ou une espace)"
	if got := reasons(res); !reflect.DeepEqual(got, map[string]string{"NOTE 77.jpg.": reason, "NOTE 78.jpg ": reason, "dossier.": reason}) {
		t.Errorf("Skipped = %q", got)
	}
	if len(res.Made) != 1 || len(res.Made[0].Sources) != 1 || res.Made[0].Pages != 1 {
		t.Errorf("Made = %+v", res.Made)
	}
	wantNames(t, o.Out, "NOTE 77.pdf")
	wantNames(t, o.Done, "NOTE 77.jpg")
	wantNames(t, in, "NOTE 77.jpg.", "NOTE 78.jpg ", "dossier", "dossier.")
}
