package mcpsrv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"

	"alchidocs/internal/run"
)

// childCall décrit le travail d'un programme à part : confine enferme pour toujours celui
// qui l'appelle, et l'essai, lui, doit rester libre pour jouer l'attaquant.
type childCall struct {
	Roots   []string
	N       int // 0 : le vrai serveur
	Options options
}

type childResult struct {
	Result run.Result
	Error  string
}

const childEnv = "ALCHIDOCS_ESSAI_ENFERME"

func TestMain(m *testing.M) {
	if text := os.Getenv(childEnv); text != "" {
		child(text)
	}
	os.Exit(m.Run())
}

func child(text string) {
	var c childCall
	if err := json.Unmarshal([]byte(text), &c); err != nil {
		panic(err)
	}
	if c.N == 0 {
		if err := Run(context.Background(), "essai", c.Roots); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(0)
	}
	if err := confine(c.Roots); err != nil {
		panic(err)
	}
	in := bufio.NewReader(os.Stdin)
	ctx := nthLook{context.Background(), &c.N, func() {
		fmt.Println("maintenant")
		in.ReadString('\n')
	}}
	_, res, err := allowed(c.Roots).convertFolder(ctx, nil, folderInput{In: filepath.Join(c.Roots[0], "entree"), options: c.Options})
	r := childResult{Result: res}
	if err != nil {
		r.Error = err.Error()
	}
	json.NewEncoder(os.Stdout).Encode(r)
	os.Exit(0)
}

func childCommand(t *testing.T, c childCall) *exec.Cmd {
	t.Helper()
	text, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if landlock() < 2 {
		if os.Getenv("ALCHIDOCS_ESSAI_LANDLOCK") != "" {
			t.Fatal("Landlock 2 exigé, mais absent de ce noyau")
		}
		t.Skip("ce noyau n'a pas Landlock 2 : le serveur MCP refuse d'y démarrer")
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), childEnv+"="+string(text))
	cmd.Stderr = os.Stderr
	return cmd
}

// convertWhile convertit root/entree dans un programme enfermé, et appelle change, hors de
// lui, au n-ième moment.
func convertWhile(t *testing.T, root string, n int, o options, change func()) (run.Result, error) {
	t.Helper()
	cmd := childCommand(t, childCall{[]string{root}, n, o})
	stdin, errIn := cmd.StdinPipe()
	stdout, errOut := cmd.StdoutPipe()
	if err := errors.Join(errIn, errOut, cmd.Start()); err != nil {
		t.Fatal(err)
	}
	var r childResult
	lines := bufio.NewScanner(stdout)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if lines.Text() == "maintenant" {
			change()
			fmt.Fprintln(stdin)
		} else if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			t.Errorf("%v : %s", err, lines.Text())
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if r.Error != "" {
		return r.Result, errors.New(r.Error)
	}
	return r.Result, nil
}

func heldBySystem(error) bool { return false }

// serve démarre le vrai serveur dans un programme à part, et rend de quoi appeler
// convert_folder.
func serve(t *testing.T, roots ...string) func(map[string]any) (text string, failed bool) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "essai", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: childCommand(t, childCall{Roots: roots})}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return func(args map[string]any) (string, bool) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "convert_folder", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		text, _ := json.Marshal(res.Content)
		return string(text), res.IsError
	}
}

// Deux racines sur deux systèmes de fichiers : l'original est copié de l'une à l'autre, avec
// sa date, puis retiré. Une racine imbriquée ne gêne pas.
func TestServeurEnfermeDeuxDisques(t *testing.T) {
	skip := t.Skip
	if os.Getenv("ALCHIDOCS_ESSAI_LANDLOCK") != "" {
		skip = t.Fatal
	}
	first := t.TempDir()
	second, err := os.MkdirTemp("/dev/shm", "alchidocs-essai-")
	if err != nil {
		skip("pas de second système de fichiers : ", err)
	}
	t.Cleanup(func() { os.RemoveAll(second) })
	a, b := filepath.Join(first, "essai"), filepath.Join(second, "essai")
	if err := errors.Join(os.WriteFile(a, nil, 0o600), os.Link(a, b)); !errors.Is(err, unix.EXDEV) {
		skip("un seul système de fichiers : ", err)
	}
	in := filepath.Join(first, "entree")
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	original := contents(t, in)[filepath.Join(in, "a.jpg")]
	date := time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(in, "a.jpg"), date, date); err != nil {
		t.Fatal(err)
	}
	text, failed := serve(t, first, in, second)(map[string]any{"in": in, "out": filepath.Join(second, "PDF"), "done": filepath.Join(second, "Faits")})
	info, err := os.Stat(filepath.Join(second, "Faits", "a.jpg"))
	if failed || err != nil || !info.ModTime().Equal(date) || !exists(filepath.Join(second, "PDF", "a.pdf")) || exists(filepath.Join(in, "a.jpg")) {
		t.Fatalf("%v, %v, %s", info, err, text)
	}
	if moved := contents(t, second)[filepath.Join(second, "Faits", "a.jpg")]; moved != original {
		t.Error("l'original rangé n'a plus le même contenu")
	}
}

// Le vrai serveur, enfermé, fait tout son travail : lire, créer un dossier, écrire, ranger
// et tenir le suivi. Une racine remplacée après son démarrage ne lui ouvre rien.
func TestServeurEnferme(t *testing.T) {
	base := t.TempDir()
	root, secret := filepath.Join(base, "Scans"), filepath.Join(base, "Secret")
	in := filepath.Join(root, "entree")
	put(t, "petit.jpg", filepath.Join(in, "a.jpg"))
	put(t, "photo.jpg", filepath.Join(in, "b.jpg"))
	put(t, "casse.jpg", filepath.Join(in, "c.jpg"))
	put(t, "petit.jpg", filepath.Join(secret, "entree", "s.jpg"))

	server := serve(t, root)
	call := func() (string, bool) {
		return server(map[string]any{
			"in": in, "out": filepath.Join(root, "PDF"), "done": filepath.Join(root, "Faits"), "errors": filepath.Join(root, "Erreurs"), "report": filepath.Join(root, "Suivi", "s.csv"),
		})
	}
	if text, failed := call(); failed {
		t.Fatal(text)
	}
	for _, want := range []string{"PDF/a.pdf", "PDF/b.pdf", "Faits/a.jpg", "Faits/b.jpg", "Erreurs/c.jpg", "Suivi/s.csv"} {
		if !exists(filepath.Join(root, want)) {
			t.Errorf("%s manque : %s", want, strings.Join(tree(t, root), "\n"))
		}
	}

	before := contents(t, secret)
	if err := os.Rename(root, root+"2"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(secret, root); err != nil { // un vrai dossier, pas un lien
		t.Fatal(err)
	}
	if text, failed := call(); !failed {
		t.Errorf("racine remplacée, mais acceptée : %s", text)
	}
	if err := os.Rename(root, secret); err != nil {
		t.Fatal(err)
	}
	if after := contents(t, secret); !maps.Equal(after, before) {
		t.Errorf("dehors modifié : avant %v, après %v", before, after)
	}
}
