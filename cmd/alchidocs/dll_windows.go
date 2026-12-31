package main

import "golang.org/x/sys/windows"

// Une DLL posée à côté du programme, ou dans le dossier courant, ne doit pas être
// chargée à la place de celle de Windows. En cas d'échec, le programme continue.
func init() {
	_ = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
}
