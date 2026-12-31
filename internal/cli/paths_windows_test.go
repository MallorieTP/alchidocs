package cli

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestShortPath(t *testing.T) {
	long := strings.Repeat("x", 100) + " fin.jpg"
	for _, c := range []struct {
		path string
		most int
		want string
	}{
		{`C:\Scans\PDF`, 40, `C:\Scans\PDF`},
		{`C:\Utilisateurs\Jeanne\Documents\Transport\Année 2026\Traités`, 40, `C:\…\Transport\Année 2026\Traités`},
		{`C:\Utilisateurs\Jeanne\Documents\Transport\Année 2026\Traités`, 20, `C:\…\Traités`},
		{`\\serveur\partage\Documents\Transport\Année 2026\Traités`, 40, `\\serveur\partage\…\Année 2026\Traités`},
		{`\\serveur\partage\Documents\Transport\Année 2026\Traités`, 5, `\\serveur\partage\…Traités`},
		{`\\pirate.example\c$\` + long, 40, `\\pirate.example\c$\…xxxxxxxxxxx fin.jpg`},
		{`D:\` + long, 40, `D:\…` + strings.Repeat("x", 28) + ` fin.jpg`},
		{`3 fichiers déposés`, 40, `3 fichiers déposés`},
	} {
		got := ShortPath(c.path, func(s string) bool { return utf8.RuneCountInString(s) <= c.most })
		if got != c.want {
			t.Errorf("%s en %d : %s, attendu %s", c.path, c.most, got, c.want)
		}
	}
}

func TestRemoteWarnings(t *testing.T) {
	local := Form{In: `C:\Scans`, Out: `C:\Scans\PDF`, Done: `D:\Traités`, Errors: `\\?\C:\Erreurs`}
	if got := RemoteWarnings(local); len(got) != 0 {
		t.Errorf("dossiers locaux : %q", got)
	}
	// Des lettres dont la majuscule n'occupe pas le même nombre d'octets.
	for _, share := range []string{`ßß\partage`, `srv\ŉŉ`, `srv\ııı`, `srv\ɐɐɐ`} {
		if got, _ := remoteShare(`\\?\unc\` + share + `\x`); got != `\\`+share {
			t.Errorf("%s : %q", share, got)
		}
	}
	// Le même partage, écrit autrement ; et des écritures qui ne disent pas où elles mènent.
	for _, path := range []string{
		`\\.\UNC\srv\depot\x`, `//./UNC/srv/depot/x`, `//srv/depot/x`,
		`\\?\GLOBALROOT\Device\Mup\srv\depot\x`, `\\.\GLOBALROOT\Device\Mup\srv\depot\x`,
		`\\?\GLOBALROOT\GLOBAL??\UNC\srv\depot\x`, `\\?\GLOBALROOT\??\UNC\srv\depot\x`,
		`\\?\GLOBALROOT\DosDevices\UNC\srv\depot\x`, `\\?\GLOBALROOT\Device\LanmanRedirector\srv\depot\x`,
		`\\?\Volume{b75e2c83-0000-0000-0000-602f00000000}\x`, `\\.\C:\x`,
	} {
		if got := RemoteWarnings(Form{In: `C:\Scans`, Out: `C:\PDF`, Done: path}); len(got) != 1 || !strings.HasPrefix(got[0], "Attention : « Traités » est ") {
			t.Errorf("%s : %q", path, got)
		}
	}
	if got, want := RemoteWarnings(Form{Out: `\\?\GLOBALROOT\Device\Mup\srv\depot\x`}), `Attention : « PDF » est peut-être sur un autre ordinateur (chemin inhabituel : \\?\GLOBALROOT).`; len(got) != 1 || got[0] != want {
		t.Errorf("%q, attendu %q", got, want)
	}
	if got, want := RemoteWarnings(Form{Out: `\??\C:\x`}), `Attention : « PDF » est peut-être sur un autre ordinateur (chemin inhabituel : \??\C:).`; len(got) != 1 || got[0] != want {
		t.Errorf("%q, attendu %q", got, want)
	}
	for _, path := range []string{``, `C:\x`, `c:x`, `\\?\d:\x`, `\x`, `x`} {
		if got := RemoteWarnings(Form{In: path}); len(got) != 0 {
			t.Errorf("%s : %q", path, got)
		}
	}
	remote := Form{In: `\\srv\depot\Scans`, Out: `C:\PDF`, Done: `\\pirate\c$\x\y`, Errors: `\\?\UNC\srv\Erreurs\x`, Report: `\\srv\suivi\s.csv`}
	want := []string{
		`Attention : « Fichiers à convertir » est sur un autre ordinateur (\\srv\depot).`,
		`Attention : « Traités » est sur un autre ordinateur (\\pirate\c$).`,
		`Attention : « Erreurs » est sur un autre ordinateur (\\srv\Erreurs).`,
		`Attention : le suivi est sur un autre ordinateur (\\srv\suivi).`,
	}
	if got := RemoteWarnings(remote); !slices.Equal(got, want) {
		t.Errorf("%q, attendu %q", got, want)
	}
}
