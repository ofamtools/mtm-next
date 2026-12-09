package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"ofam.dev/mtm-next/subsystems/terminal"
)

type upgradeRequest struct {
	Binary     string
	SkipDaemon bool
}

type daemonUpgradeClient = terminal.DaemonUpgrader

type upgradeHooks struct {
	currentExe func() (string, error)
	homeDir    func() (string, error)
	lookPath   func(string) (string, error)
	stat       func(string) (os.FileInfo, error)
	connect    func(string) daemonUpgradeClient
	execFn     func(argv0 string, argv []string, envv []string) error
	environ    func() []string
}

func defaultUpgradeHooks() upgradeHooks {
	return upgradeHooks{
		currentExe: os.Executable,
		homeDir:    os.UserHomeDir,
		lookPath:   exec.LookPath,
		stat:       os.Stat,
		connect: func(sock string) daemonUpgradeClient {
			return terminal.NewDaemonUpgrader(sock)
		},
		execFn:  syscall.Exec,
		environ: os.Environ,
	}
}

func siblingBinaryName(name string) string {
	switch name {
	case "mtm-next":
		return "mtm"
	case "mtm":
		return "mtm-next"
	default:
		return ""
	}
}

func resolveNamedBinary(name, homeBin string, lookPath func(string) (string, error), stat func(string) (os.FileInfo, error)) (string, bool) {
	if name == "" {
		return "", false
	}
	if homeBin != "" {
		cand := filepath.Join(homeBin, name)
		if info, err := stat(cand); err == nil && !info.IsDir() {
			return cand, true
		}
	}
	if lookPath != nil {
		if found, err := lookPath(name); err == nil && found != "" {
			return found, true
		}
	}
	return "", false
}

// resolveUpgradeBinary locates the binary to exec on app.upgrade, seamlessly
// supporting re-execing the same binary OR switching between mtm-next and mtm
// (explicitly or when the installed binary name changed).
func resolveUpgradeBinary(requested, currentExe, homeBin string, lookPath func(string) (string, error), stat func(string) (os.FileInfo, error)) (target string, switchedName bool, err error) {
	req := strings.TrimSpace(requested)
	curBase := filepath.Base(currentExe)

	// Explicit path (contains path separator).
	if req != "" && req != "auto" && strings.ContainsRune(req, filepath.Separator) {
		abs, absErr := filepath.Abs(req)
		if absErr != nil {
			return "", false, absErr
		}
		info, statErr := stat(abs)
		if statErr != nil || info.IsDir() {
			return "", false, fmt.Errorf("upgrade binary %q not found", abs)
		}
		return abs, filepath.Base(abs) != curBase, nil
	}

	// Explicit binary name (e.g. "mtm" or "mtm-next").
	if req != "" && req != "auto" {
		if found, ok := resolveNamedBinary(req, homeBin, lookPath, stat); ok {
			return found, filepath.Base(found) != curBase, nil
		}
		return "", false, fmt.Errorf("upgrade binary %q not found in ~/bin or PATH", req)
	}

	// Auto mode: prefer the latest installed copy of our current binary name,
	// then currentExe itself, then fall back to the sibling name (mtm <-> mtm-next)
	// in case the installed binary switched names.
	if found, ok := resolveNamedBinary(curBase, homeBin, lookPath, stat); ok {
		return found, false, nil
	}
	if currentExe != "" {
		if info, statErr := stat(currentExe); statErr == nil && !info.IsDir() {
			return currentExe, false, nil
		}
	}
	if sib := siblingBinaryName(curBase); sib != "" {
		if found, ok := resolveNamedBinary(sib, homeBin, lookPath, stat); ok {
			return found, true, nil
		}
	}
	return "", false, fmt.Errorf("could not locate %q or sibling binary for upgrade", curBase)
}

func buildUpgradeArgv(targetPath string, switchedName bool, origArgs []string) []string {
	if switchedName || len(origArgs) <= 1 {
		return []string{targetPath}
	}
	argv := make([]string, 0, len(origArgs))
	argv = append(argv, targetPath)
	argv = append(argv, origArgs[1:]...)
	return argv
}

func performUpgradeWithHooks(ctx context.Context, req upgradeRequest, socketPath string, origArgs []string, stderr io.Writer, h upgradeHooks) error {
	curExe, _ := h.currentExe()
	homeBin := ""
	if home, err := h.homeDir(); err == nil && home != "" {
		homeBin = filepath.Join(home, "bin")
	}
	target, switchedName, err := resolveUpgradeBinary(req.Binary, curExe, homeBin, h.lookPath, h.stat)
	if err != nil {
		return err
	}

	if !req.SkipDaemon && h.connect != nil {
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		client := h.connect(socketPath)
		running, panes, runErr := client.DaemonRunning(dctx)
		if runErr == nil && running {
			// Pass target binary for zero-downtime in-place handoff. If the running
			// daemon cannot hand off safely, keep it alive untouched so live agent
			// sessions are never disrupted.
			if _, upErr := client.Upgrade(dctx, target); upErr != nil && stderr != nil {
				fmt.Fprintf(stderr, "mtm-next upgrade: skipped daemon restart (keeping %d live pane(s) untouched): %v\n", panes, upErr)
			}
		}
		cancel()
	}

	argv := buildUpgradeArgv(target, switchedName, origArgs)
	return h.execFn(target, argv, h.environ())
}
