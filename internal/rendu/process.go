package rendu

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"os"
	"os/exec"
	"time"

	"alchidocs/internal/auxiliaire"
	"alchidocs/internal/imgload"
)

const Command = "rendu-auxiliaire"
const maxImage = MaxPixels * 5

// La première requête apporte le PDF. Ensuite seul le numéro de page circule.
type request struct{ Size, Page, DPI, Quality, JPEG uint32 }
type response struct{ Page, Status, Size uint32 }

var statuses = [...]error{nil, ErrUnreadable, ErrEncrypted, ErrTooBig, ErrMissing, ErrPixels, ErrUnsupported, imgload.ErrMemory}

func Serve(in io.Reader, out io.Writer, capped bool) error {
	limit, stop, err := auxiliaire.Start(capped, timeout)
	if err != nil {
		return err
	}
	defer stop()
	if err = auxiliaire.Announce(out, limit); err != nil {
		return err
	}
	var req request
	if err = binary.Read(in, binary.LittleEndian, &req); err != nil {
		return err
	}
	o := Options{DPI: int(req.DPI), Quality: int(req.Quality), Format: "png"}
	if req.JPEG == 1 {
		o.Format = "jpeg"
	}
	if req.Size == 0 || req.Size > MaxBytes || req.Page > maxPages || req.JPEG > 1 || o.defaults() != nil {
		return ErrOptions
	}
	pdf := make([]byte, req.Size)
	if _, err = io.ReadFull(in, pdf); err != nil {
		return err
	}
	page := req.Page
	err = native(pdf, o, func(count int, render func(int) ([]byte, error)) error {
		stop()
		for {
			timer := time.AfterFunc(timeout+5*time.Second, func() { os.Exit(2) })
			var data []byte
			var failure error
			switch {
			case page == 0:
				data = []byte{byte(count)}
			case page > uint32(count):
				failure = ErrMissing
			default:
				data, failure = render(int(page))
			}
			err := reply(out, page, data, failure)
			timer.Stop()
			if err != nil {
				return err
			}
			var next uint32
			if err = binary.Read(in, binary.LittleEndian, &next); err != nil {
				return err
			}
			if next == 0 {
				return nil
			}
			if next <= page || next > maxPages {
				return ErrOptions
			}
			page = next
		}
	})
	if err != nil {
		return reply(out, page, nil, err)
	}
	return nil
}

func reply(out io.Writer, page uint32, data []byte, err error) error {
	h := response{Page: page}
	if err != nil {
		for i, e := range statuses {
			if errors.Is(err, e) {
				h.Status = uint32(i)
				return binary.Write(out, binary.LittleEndian, h)
			}
		}
		return err
	}
	if len(data) == 0 || len(data) > maxImage {
		return ErrTooBig
	}
	h.Size = uint32(len(data))
	if err = binary.Write(out, binary.LittleEndian, h); err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

var command = func(ctx context.Context) (*exec.Cmd, error) { return auxiliaire.Command(ctx, Command) }

var errNotSent = errors.New("numéro de page non transmis")

// Une réponse absente ne permet pas de savoir si le rendu a commencé.
func session(ctx context.Context, pdf []byte, o Options, page int, accept func([]byte, error) int) error {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd, err := command(child)
	if err != nil {
		return err
	}
	timer := time.AfterFunc(timeout, cancel)
	defer timer.Stop()
	var failure error
	err = auxiliaire.Session(cmd, func(in io.Writer, out io.Reader) error {
		req := request{Size: uint32(len(pdf)), Page: uint32(page), DPI: uint32(o.DPI), Quality: uint32(o.Quality)}
		if o.Format == "jpeg" {
			req.JPEG = 1
		}
		if err := binary.Write(in, binary.LittleEndian, req); err != nil {
			return err
		}
		if _, err := in.Write(pdf); err != nil {
			return err
		}
		for {
			data, problem, err := receive(out, page, o.Format)
			if err != nil {
				failure = err
				return err
			}
			if !timer.Stop() || ctx.Err() != nil {
				return ErrTimeout
			}
			next := accept(data, problem)
			timer.Reset(timeout)
			var number [4]byte
			binary.LittleEndian.PutUint32(number[:], uint32(next))
			sent, err := in.Write(number[:])
			if sent != len(number) && next != 0 {
				// Le fils ne commence qu'après lecture des quatre octets.
				failure = errNotSent
				return failure
			}
			if err != nil {
				return err
			}
			if next == 0 {
				var extra [1]byte
				if n, err := out.Read(extra[:]); n != 0 || err != io.EOF {
					return ErrInterrupted
				}
				return nil
			}
			page = next
		}
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if child.Err() != nil || errors.Is(err, ErrTimeout) {
		return ErrTimeout
	}
	if failure == errNotSent || errors.Is(failure, imgload.ErrMemory) {
		return failure
	}
	if errors.Is(err, auxiliaire.ErrNoCap) {
		return err
	}
	if err != nil {
		return ErrInterrupted
	}
	return nil
}

// Une erreur de page laisse le canal utilisable. Une trame invalide le condamne.
func receive(out io.Reader, page int, format string) ([]byte, error, error) {
	var h response
	if err := binary.Read(out, binary.LittleEndian, &h); err != nil {
		return nil, nil, err
	}
	if h.Page != uint32(page) || h.Status >= uint32(len(statuses)) || h.Size > maxImage {
		return nil, nil, ErrInterrupted
	}
	if h.Status != 0 {
		if h.Size != 0 {
			return nil, nil, ErrInterrupted
		}
		return nil, statuses[h.Status], nil
	}
	if h.Size == 0 || page == 0 && h.Size != 1 {
		return nil, nil, ErrInterrupted
	}
	need := uint64(h.Size) + 16<<20
	if need > min(imgload.AvailableMemory(), imgload.MemoryBudget-min(imgload.UsedMemory(), imgload.MemoryBudget)) {
		return nil, nil, imgload.ErrMemory
	}
	data := make([]byte, h.Size)
	if _, err := io.ReadFull(out, data); err != nil {
		return nil, nil, err
	}
	if page != 0 {
		cfg, f, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || f != format || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxPixels/cfg.Height {
			return nil, nil, ErrInterrupted
		}
	}
	return data, nil, nil
}
