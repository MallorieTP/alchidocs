package ocr

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"alchidocs/internal/imgload"
)

const Command = "ocr-auxiliaire"
const Hint = "Texte cherchable, à vérifier sur l’image."
const maxReply = 2 << 20

// Serve est réservé au processus auxiliaire. Il annonce son plafond,
// puis lit deux entiers de 32 bits en petit-boutiste et un octet de gris par pixel.
// Deux zéros demandent seulement de contrôler la disponibilité du français.
func Serve(in io.Reader, out io.Writer, capped bool) error {
	if !capped {
		return ErrNoCap
	}
	timer := time.AfterFunc(timeout+5*time.Second, func() { os.Exit(2) })
	defer timer.Stop()
	limit, err := supervise()
	if err != nil {
		return err
	}
	return serveRequest(in, out, limit)
}

func serveRequest(in io.Reader, out io.Writer, limit uint64) error {
	if limit == 0 || limit > imgload.MemoryCap {
		return ErrNoCap
	}
	if err := binary.Write(out, binary.LittleEndian, limit); err != nil {
		return err
	}
	var size [2]uint32
	if err := binary.Read(in, binary.LittleEndian, &size); err != nil {
		return err
	}
	w, h := int(size[0]), int(size[1])
	if size != [2]uint32{} && (w <= 0 || h <= 0 || w > imgload.MaxPixels/h) {
		return errors.New("dimensions invalides")
	}
	var src *image.Gray
	if w != 0 {
		src = image.NewGray(image.Rect(0, 0, w, h))
		if _, err := io.ReadFull(in, src.Pix); err != nil {
			return err
		}
	}
	// Le parent garde le tube ouvert jusqu’à la fin de la réponse.
	// Un octet supplémentaire ou une fermeture met fin à cette requête unique.
	go func() {
		var extra [1]byte
		io.ReadFull(in, extra[:])
		os.Exit(2)
	}()
	result, err := native(func(limit int, read func(*image.Gray) Result) Result {
		if src == nil {
			return Result{}
		}
		return prepare(src, limit, read)
	})
	if err != nil {
		var activation activationFailure
		if errors.As(err, &activation) {
			_ = json.NewEncoder(out).Encode(activation)
		}
		return err
	}
	if result.Words == nil {
		result.Words = []Word{}
	}
	return json.NewEncoder(out).Encode(result)
}

var ErrNoCap = errors.New("le plafond de mémoire de l’auxiliaire n’a pas été posé")
var errBeforeReply = errors.New("auxiliaire interrompu avant sa première réponse")

type activationFailure struct {
	Code uint32 `json:"hresult"`
}

func (e activationFailure) Error() string {
	cause := "échec de l’activation du moteur OCR"
	switch e.Code {
	case 0x80040154, 0x8000000F:
		cause = "moteur OCR absent ou non enregistré"
	case 0x80070005:
		cause = "activation du moteur OCR refusée"
	}
	return fmt.Sprintf("%s (0x%08X)", cause, e.Code)
}

type Batch struct {
	checked     bool
	checkErr    error
	failures    int
	unavailable bool
}

func (b *Batch) Stopped() bool { return b.unavailable || b.failures >= 3 }

// Start ne sonde le moteur qu’une fois pour toute la série en attente.
func (b *Batch) Start(ctx context.Context) error {
	if !b.checked {
		b.checked = true
		b.checkErr = Check(ctx)
		b.unavailable = b.checkErr != nil
	}
	return b.checkErr
}

func Check(ctx context.Context) error {
	if runtime.GOOS != "windows" {
		return Unavailable
	}
	_, err := exchange(ctx, nil)
	return err
}

func command(ctx context.Context) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, errors.New("programme auxiliaire introuvable")
	}
	cmd := exec.CommandContext(ctx, exe, Command)
	hide(cmd)
	return cmd, nil
}

const timeout = 30 * time.Second

type reply struct{ data bytes.Buffer }

func (r *reply) Write(p []byte) (int, error) {
	if len(p) > maxReply-r.data.Len() {
		return 0, errors.New("réponse trop longue")
	}
	return r.data.Write(p)
}

var runAuxiliary = runProtected

// Le premier entier de 64 bits est le plafond mesuré en octets. Aucune
// dimension ni aucun pixel ne sort du parent avant son contrôle.
func runProtected(cmd *exec.Cmd) error {
	request, response := cmd.Stdin, cmd.Stdout
	cmd.Stdin, cmd.Stdout = nil, nil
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
		return errBeforeReply
	}
	if limit == 0 || limit > imgload.MemoryCap {
		cmd.Process.Kill()
		cmd.Wait()
		return ErrNoCap
	}
	_, sendErr := io.Copy(in, request)
	_, readErr := io.Copy(response, out)
	if readErr != nil {
		cmd.Process.Kill()
	}
	if err = cmd.Wait(); err != nil {
		return err
	}
	return errors.Join(sendErr, readErr)
}

func exchange(ctx context.Context, src *image.Gray) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd, err := command(ctx)
	if err != nil {
		return Result{}, err
	}
	var header [8]byte
	var pixels []byte
	if src != nil {
		binary.LittleEndian.PutUint32(header[:4], uint32(src.Rect.Dx()))
		binary.LittleEndian.PutUint32(header[4:], uint32(src.Rect.Dy()))
		pixels = src.Pix
	}
	cmd.Stdin = io.MultiReader(bytes.NewReader(header[:]), bytes.NewReader(pixels))
	var output reply
	cmd.Stdout = &output
	var r Result
	if err := runAuxiliary(cmd); err != nil {
		if ctx.Err() != nil {
			return r, errors.New("délai de lecture dépassé")
		}
		if errors.Is(err, errBeforeReply) {
			return r, errBeforeReply
		}
		if errors.Is(err, ErrNoCap) {
			return r, ErrNoCap
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitCode() {
			case 3:
				return r, Unavailable
			case 4:
				return r, ErrNoCap
			case 2:
				var failure activationFailure
				if json.Unmarshal(output.data.Bytes(), &failure) == nil && int32(failure.Code) < 0 {
					return r, failure
				}
			}
		}
		return r, errors.New("auxiliaire interrompu")
	}
	bad := errors.New("réponse de lecture illisible")
	if err := json.Unmarshal(output.data.Bytes(), &r); err != nil || r.Words == nil || math.Abs(r.Angle) > 360 {
		return Result{}, bad
	}
	if src != nil {
		side := float64(max(src.Rect.Dx(), src.Rect.Dy()))
		for _, w := range r.Words {
			if strings.TrimSpace(w.Text) == "" || w.W <= 0 || w.H <= 0 || max(math.Abs(w.X), math.Abs(w.Y), w.W, w.H) > 2*side {
				return Result{}, bad
			}
		}
	}
	return r, nil
}

// Le décodeur s'arrête à sa prochaine demande de données.
type pageReader struct {
	ctx context.Context
	src io.Reader
}

func (p pageReader) Read(data []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	return p.src.Read(data)
}

func (b *Batch) Read(ctx context.Context, p imgload.Page) (Result, error) {
	return b.read(ctx, p, timeout)
}

func (b *Batch) read(ctx context.Context, p imgload.Page, limit time.Duration) (r Result, err error) {
	if err := ctx.Err(); err != nil {
		return r, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if b.Stopped() {
		return r, errors.New("lecture désactivée")
	}
	defer func() {
		if recover() != nil {
			r = Result{}
			err = errors.New("préparation impossible")
		}
		if err != nil {
			b.failures++
			b.unavailable = errors.Is(err, Unavailable)
		} else {
			b.failures = 0
		}
	}()
	gray, err := grayPage(ctx, p)
	if err != nil {
		return r, err
	}
	return exchange(ctx, gray)
}

func grayPage(ctx context.Context, p imgload.Page) (*image.Gray, error) {
	need := uint64(p.Width)*uint64(p.Height)*32 + 128<<20
	if need > min(imgload.AvailableMemory(), imgload.MemoryBudget-min(imgload.MemoryBudget, imgload.UsedMemory())) {
		return nil, imgload.ErrMemory
	}
	src, _, err := image.Decode(pageReader{ctx, bytes.NewReader(p.Data)})
	if ctx.Err() != nil {
		return nil, errors.New("délai de préparation dépassé")
	}
	if err != nil {
		return nil, errors.New("image impossible à préparer pour la lecture")
	}
	gray := image.NewGray(src.Bounds())
	for y := gray.Rect.Min.Y; y < gray.Rect.Max.Y; y += 64 {
		if ctx.Err() != nil {
			return nil, errors.New("délai de préparation dépassé")
		}
		strip := gray.Rect
		strip.Min.Y = y
		strip.Max.Y = min(y+64, strip.Max.Y)
		draw.Draw(gray, strip, image.White, image.Point{}, draw.Src)
		draw.Draw(gray, strip, src, strip.Min, draw.Over)
	}
	return gray, nil
}
