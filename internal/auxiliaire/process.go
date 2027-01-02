// Package auxiliaire réserve l'envoi des données aux processus dont la mémoire est plafonnée.
package auxiliaire

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"alchidocs/internal/imgload"
)

var ErrNoCap = errors.New("le plafond de mémoire de l’auxiliaire n’a pas été posé")
var ErrBeforeReply = errors.New("auxiliaire interrompu avant sa première réponse")

const marker = "ALCHIDOCS_AUXILIAIRE"

func Command(ctx context.Context, name string) (*exec.Cmd, error) {
	// Même si le fils se trompe de point d'entrée, il ne peut pas se relancer.
	if _, child := os.LookupEnv(marker); child {
		return nil, errors.New("un auxiliaire ne peut pas en lancer un autre")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, errors.New("programme auxiliaire introuvable")
	}
	cmd := exec.CommandContext(ctx, exe, name)
	cmd.Env = append(os.Environ(), marker+"=1")
	hide(cmd)
	return cmd, nil
}

func Start(capped bool, timeout time.Duration) (uint64, func(), error) {
	if !capped {
		return 0, nil, ErrNoCap
	}
	timer := time.AfterFunc(timeout+5*time.Second, func() { os.Exit(2) })
	limit, err := supervise()
	if err != nil {
		timer.Stop()
		return 0, nil, err
	}
	return limit, func() { timer.Stop() }, nil
}

func Announce(out io.Writer, limit uint64) error {
	if limit == 0 || limit > imgload.MemoryCap {
		return ErrNoCap
	}
	return binary.Write(out, binary.LittleEndian, limit)
}

func Watch(in io.Reader) {
	// Le parent garde le tube ouvert jusqu’à la fin de la réponse.
	// Un octet supplémentaire ou une fermeture met fin à cette requête unique.
	go func() {
		var extra [1]byte
		io.ReadFull(in, extra[:])
		os.Exit(2)
	}()
}

func Run(cmd *exec.Cmd) error {
	response := cmd.Stdout
	cmd.Stdout = nil
	return Exchange(cmd, func(out io.Reader) error { _, err := io.Copy(response, out); return err })
}

// Le premier entier de 64 bits est le plafond mesuré en octets.
// Aucune donnée ne sort du parent avant son contrôle.
func Exchange(cmd *exec.Cmd, receive func(io.Reader) error) error {
	request := cmd.Stdin
	cmd.Stdin = nil
	var sendErr error
	err := Session(cmd, func(in io.Writer, out io.Reader) error {
		_, sendErr = io.Copy(in, request)
		return receive(out)
	})
	if err != nil {
		return err
	}
	return sendErr
}

// Session ne donne accès aux tubes qu'après vérification du plafond.
func Session(cmd *exec.Cmd, exchange func(io.Writer, io.Reader) error) error {
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	var limit uint64
	if err := binary.Read(out, binary.LittleEndian, &limit); err != nil {
		// Sans annonce, seul le code 4 confirme le refus du plafond.
		in.Close()
		cmd.Wait()
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 4 {
			return ErrNoCap
		}
		return ErrBeforeReply
	}
	if limit == 0 || limit > imgload.MemoryCap {
		cmd.Process.Kill()
		cmd.Wait()
		return ErrNoCap
	}
	readErr := exchange(in, out)
	if readErr != nil {
		cmd.Process.Kill()
	}
	if err = cmd.Wait(); err != nil {
		return err
	}
	return readErr
}
