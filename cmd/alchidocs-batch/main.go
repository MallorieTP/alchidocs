//go:build linux

// SPDX-License-Identifier: MIT-0
// Batch local, volontairement limité aux images JPEG/PNG de démonstration.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const maxFile int64 = 16 * 1024 * 1024
const maxTotal int64 = 64 * 1024 * 1024
const maxCount = 20

var nameOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,100}\.(png|jpg|jpeg)$`)
var pdfOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,180}\.pdf$`)

func need(ok bool, msg string) error {
	if !ok {
		return errors.New(msg)
	}
	return nil
}
func read(path string) string {
	b, e := os.ReadFile(path)
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func hasMount(path string, ro bool) error {
	var s unix.Statfs_t
	if e := unix.Statfs(path, &s); e != nil {
		return e
	}
	return need((s.Flags&unix.ST_RDONLY != 0) == ro, "mount permission mismatch")
}
func guard() error {
	if e := need(runtime.GOOS == "linux" && runtime.GOARCH == "amd64" && os.Getuid() == 10001 && os.Getgid() == 10001, "Linux amd64 nonroot 10001 required"); e != nil {
		return e
	}
	status := map[string]string{}
	for _, l := range strings.Split(read("/proc/self/status"), "\n") {
		a, b, ok := strings.Cut(l, ":")
		if ok {
			status[a] = strings.TrimSpace(b)
		}
	}
	if e := need(status["CapEff"] == "0000000000000000" && status["CapBnd"] == "0000000000000000" && status["NoNewPrivs"] == "1" && status["Seccomp"] == "2", "capability/seccomp/NNP mismatch"); e != nil {
		return e
	}
	for _, p := range []string{"/", "/in"} {
		if e := hasMount(p, true); e != nil {
			return e
		}
	}
	if e := hasMount("/out", false); e != nil {
		return e
	}
	for _, p := range []string{"/work", "/tmp"} {
		var s unix.Statfs_t
		if e := unix.Statfs(p, &s); e != nil {
			return e
		}
		limit := uint64(512 * 1024 * 1024)
		if p == "/tmp" {
			limit = 256 * 1024 * 1024
		}
		if e := need(s.Type == unix.TMPFS_MAGIC && uint64(s.Blocks)*uint64(s.Bsize) <= limit && (s.Flags&(unix.ST_NOSUID|unix.ST_NODEV|unix.ST_NOEXEC) == unix.ST_NOSUID|unix.ST_NODEV|unix.ST_NOEXEC), "bounded noexec tmpfs required"); e != nil {
			return e
		}
	}
	for _, p := range []string{"/run/docker.sock", "/var/run/docker.sock"} {
		if _, e := os.Lstat(p); !os.IsNotExist(e) {
			return errors.New("Docker socket forbidden")
		}
	}
	if e := need(len(strings.Split(read("/proc/net/route"), "\n")) == 1 && strings.HasPrefix(read("/proc/net/route"), "Iface"), "external route detected"); e != nil {
		return e
	}
	for f, v := range map[string]string{"memory.max": "1073741824", "memory.swap.max": "0", "cpu.max": "100000 100000", "pids.max": "128"} {
		if e := need(read("/sys/fs/cgroup/"+f) == v, "cgroup mismatch "+f); e != nil {
			return e
		}
	}
	return nil
}

type artifact struct {
	Name  string `json:"name"`
	SHA   string `json:"sha256"`
	Bytes int64  `json:"bytes"`
}

func copyChecked(src, dst string, limit int64) (artifact, error) {
	fd, e := unix.Open(src, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if e != nil {
		return artifact{}, e
	}
	f := os.NewFile(uintptr(fd), src)
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > limit {
		return artifact{}, errors.New("ordinary bounded nonempty file required")
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 {
		return artifact{}, errors.New("hardlink or unknown file identity refused")
	}
	hash := sha256.New()
	var target io.Writer = hash
	var o *os.File
	if dst != "" {
		o, e = os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return artifact{}, e
		}
		defer o.Close()
		target = io.MultiWriter(hash, o)
	}
	n, e := io.Copy(target, io.LimitReader(f, limit+1))
	if e != nil {
		return artifact{}, e
	}
	if n != st.Size() || n > limit {
		return artifact{}, errors.New("source changed or too large")
	}
	if o != nil {
		if e = o.Close(); e != nil {
			return artifact{}, e
		}
	}
	now, e := os.Lstat(src)
	if e != nil || !os.SameFile(st, now) || now.Size() != st.Size() || !now.ModTime().Equal(st.ModTime()) {
		return artifact{}, errors.New("source changed")
	}
	return artifact{filepath.Base(src), hex.EncodeToString(hash.Sum(nil)), n}, nil
}
func batch() error {
	if e := guard(); e != nil {
		return e
	}
	if e := need(len(os.Args) == 2 && os.Args[1] == "--lab-synthetic", "explicit synthetic-only opt-in required; no watch, MCP, PDF input or arbitrary flags"); e != nil {
		return e
	}
	entries, e := os.ReadDir("/in")
	if e != nil {
		return e
	}
	if e = need(len(entries) > 0 && len(entries) <= maxCount, "1 to 20 files required"); e != nil {
		return e
	}
	out, e := os.ReadDir("/out")
	if e != nil || len(out) != 0 {
		return errors.New("dedicated empty output directory required")
	}
	work, e := os.MkdirTemp("/work", "batch-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(work)
	in := filepath.Join(work, "in")
	pdf := filepath.Join(work, "pdf")
	done := filepath.Join(work, "done")
	bad := filepath.Join(work, "errors")
	for _, p := range []string{in, pdf, done, bad} {
		if e = os.Mkdir(p, 0700); e != nil {
			return e
		}
	}
	source := []artifact{}
	seen := map[string]bool{}
	var total int64
	for _, ent := range entries {
		n := ent.Name()
		if !nameOK.MatchString(n) || seen[strings.ToLower(n)] || !ent.Type().IsRegular() {
			return errors.New("only ordinary simple PNG/JPEG names; case collision refused")
		}
		seen[strings.ToLower(n)] = true
		a, e := copyChecked(filepath.Join("/in", n), filepath.Join(in, n), maxFile)
		if e != nil {
			return e
		}
		f, e := os.Open(filepath.Join(in, n))
		if e != nil {
			return e
		}
		cfg, format, de := image.DecodeConfig(f)
		f.Close()
		ext := filepath.Ext(n)
		if de != nil || !((format == "png" && ext == ".png") || (format == "jpeg" && (ext == ".jpg" || ext == ".jpeg"))) || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 6000 || cfg.Height > 6000 || int64(cfg.Width)*int64(cfg.Height) > 36000000 {
			return errors.New("PNG/JPEG format mismatch or dimensions exceed quota")
		}
		total += a.Bytes
		if total > maxTotal {
			return errors.New("input total exceeded")
		}
		source = append(source, a)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "/alchidocs", "--in", in, "--out", pdf, "--done", done, "--errors", bad, "--group", "no", "--quality", "original", "--json")
	c.Dir = work
	c.Env = []string{"HOME=/work", "TMPDIR=/tmp", "LANG=C.UTF-8", "TZ=UTC"}
	c.Stdout = io.Discard
	c.Stderr = io.Discard
	if e = c.Run(); e != nil {
		return errors.New("core conversion failed")
	}
	outputs, e := os.ReadDir(pdf)
	if e != nil || len(outputs) != len(source) {
		return errors.New("unexpected PDF count")
	}
	failures, e := os.ReadDir(bad)
	if e != nil || len(failures) != 0 {
		return errors.New("conversion refusal")
	}
	// Recheck every original after core processing: only staging files may move.
	for _, a := range source {
		z, e := copyChecked(filepath.Join("/in", a.Name), "", maxFile)
		if e != nil || z != a {
			return errors.New("original changed; output withheld")
		}
	}
	after, e := os.ReadDir("/in")
	if e != nil || len(after) != len(entries) {
		return errors.New("source set changed")
	}
	target := "/out/resultat"
	if e = os.Mkdir(target, 0700); e != nil {
		return e
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(target)
		}
	}()
	files := []artifact{}
	total = 0
	for _, ent := range outputs {
		if !pdfOK.MatchString(ent.Name()) || !ent.Type().IsRegular() {
			return errors.New("unexpected output file")
		}
		p := filepath.Join(pdf, ent.Name())
		f, e := os.Open(p)
		if e != nil {
			return e
		}
		b := make([]byte, 5)
		_, e = io.ReadFull(f, b)
		f.Close()
		if e != nil || string(b) != "%PDF-" {
			return errors.New("invalid PDF output")
		}
		a, e := copyChecked(p, filepath.Join(target, ent.Name()), maxTotal)
		if e != nil {
			return e
		}
		total += a.Bytes
		if total > maxTotal {
			return errors.New("output quota exceeded")
		}
		files = append(files, a)
	}
	manifest := map[string]any{"format": "alchidocs-core-docker-batch-lab", "synthetic_lab_opt_in": true, "source_preserved": true, "input": source, "output": files, "runtime": "linux/amd64; dedicated read-only input; nonroot; no network route; read-only root; tmpfs and cgroup bounds", "limitations": "One PDF per PNG/JPEG only. Source staging copies can move; originals unchanged. No PDF input, Office, OCR, MCP, watcher, service or protected documents."}
	m, e := json.MarshalIndent(manifest, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(target, "manifest.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(m)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	ok = true
	fmt.Println(string(m))
	return nil
}
func main() {
	if e := batch(); e != nil {
		fmt.Fprintln(os.Stderr, "Refus: "+e.Error())
		os.Exit(2)
	}
}
