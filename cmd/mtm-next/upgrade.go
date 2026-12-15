package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"syscall"
	"time"

	"ofam.dev/mtm-next/subsystems/filesystem"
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
	target, switchedName, err := filesystem.ResolveUpgradeBinary(req.Binary, curExe, homeBin, h.lookPath, h.stat)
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
