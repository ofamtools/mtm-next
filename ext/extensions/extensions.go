// Package extensions provides process probing and binary lookup I/O for
// Matomeru extensions without domain policy.
package extensions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	osexec "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	defaultProbeTimeout = 2 * time.Second
	defaultMaxOutput    = 512 << 10
)

// ProbeResult is the raw outcome of running a read-only probe command.
// Exited is true whenever the process started and exited on its own (with any
// exit status); Err is nil only for exit status 0.
type ProbeResult struct {
	Stdout []byte
	Exited bool
	Err    error
}

// FindBinary returns the absolute path to an executable named name, checking
// explicit paths first, then searchDirs in order, then PATH when usePATH is
// true. Returns "" when no executable is found.
func FindBinary(name string, searchDirs []string, usePATH bool) string {
	if name == "" {
		return ""
	}
	if filepath.IsAbs(name) || strings.ContainsRune(name, filepath.Separator) {
		return executableFile(name)
	}
	for _, dir := range searchDirs {
		if dir == "" {
			continue
		}
		if path := executableFile(filepath.Join(dir, name)); path != "" {
			return path
		}
	}
	if !usePATH {
		return ""
	}
	path, err := osexec.LookPath(name)
	if err != nil {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// DiscoverTools returns unique executable o-* binary paths found directly in
// searchDirs, sorted by tool basename. Missing directories are ignored.
func DiscoverTools(searchDirs []string) []string {
	seen := map[string]string{}
	for _, dir := range searchDirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, "o-") {
				continue
			}
			if _, exists := seen[name]; exists {
				continue
			}
			if path := executableFile(filepath.Join(dir, name)); path != "" {
				seen[name] = path
			}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	paths := make([]string, 0, len(names))
	for _, name := range names {
		paths = append(paths, seen[name])
	}
	return paths
}

// Probe runs bin with args under ctx and timeout, capping captured stdout at
// maxOutput bytes and killing the entire process group if the timeout fires.
func Probe(ctx context.Context, bin string, timeout time.Duration, maxOutput int, args ...string) ProbeResult {
	if bin == "" {
		return ProbeResult{Err: errors.New("extensions: empty binary path")}
	}
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	if maxOutput <= 0 {
		maxOutput = defaultMaxOutput
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := osexec.CommandContext(pctx, bin, args...)
	cmd.Dir = filepath.Dir(bin)
	buf := limitedBuffer{limit: maxOutput}
	cmd.Stdout = &buf
	cmd.Stderr = io.Discard
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 500 * time.Millisecond

	err := cmd.Run()
	if pctx.Err() != nil {
		return ProbeResult{
			Stdout: buf.Bytes(),
			Exited: false,
			Err:    fmt.Errorf("%s %s: no answer in %v", filepath.Base(bin), strings.Join(args, " "), timeout),
		}
	}
	var exitErr *osexec.ExitError
	exited := err == nil || errors.As(err, &exitErr)
	return ProbeResult{Stdout: buf.Bytes(), Exited: exited, Err: err}
}

func executableFile(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }
