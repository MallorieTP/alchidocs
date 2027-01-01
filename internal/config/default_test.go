package config

// Default sert aux essais qui attendent un profil valide, sans fichier de réglages.
func Default(exeDir string) Config {
	base, err := documentDir(exeDir, Packaged())
	if err != nil {
		panic(err)
	}
	return defaults(base)
}
