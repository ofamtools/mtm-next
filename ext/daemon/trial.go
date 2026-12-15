package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	mtmdaemon "ofam.dev/mtm-next/daemon"
)

const (
	trialPoll     = 50 * time.Millisecond
	trialStopWait = 5 * time.Second
	trialKillWait = 2 * time.Second
)

// TrialConfig describes a daemon run from another build of this program. Env
// is its whole environment. SocketPath, DBPath, ConfigDir and LogPath are
// required, so nothing falls back to the user's own.
type TrialConfig struct {
	Binary                                 string
	Env                                    []string
	SocketPath, DBPath, ConfigDir, LogPath string
}

// Trial is a daemon this process started and must stop.
type Trial struct {
	process *os.Process
	client  *mtmdaemon.Client
	exited  chan struct{}
}

// StartTrial starts cfg.Binary as a daemon and waits until that process
// answers. A trial needs one because panes, agents, hooks and MCP all live in
// the daemon: without it the startup page, Live Panes, can open nothing. The
// daemon takes a random loopback port, never the well-known MCP address.
func StartTrial(ctx context.Context, cfg TrialConfig) (*Trial, error) {
	for name, value := range map[string]string{
		"binary": cfg.Binary, "socket": cfg.SocketPath, "database": cfg.DBPath, "config directory": cfg.ConfigDir, "log": cfg.LogPath,
	} {
		if value == "" {
			return nil, fmt.Errorf("trial daemon: %s is required", name)
		}
	}
	if len(cfg.Env) == 0 {
		return nil, errors.New("trial daemon: an explicit environment is required")
	}
	client := mtmdaemon.NewClient(cfg.SocketPath)
	log, err := os.OpenFile(cfg.LogPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	args := append(serveArgs(cfg.SocketPath, cfg.DBPath, cfg.ConfigDir), "--mcp-addr", "127.0.0.1:0")
	cmd := exec.Command(cfg.Binary, args...)
	cmd.Env, cmd.Stdout, cmd.Stderr = cfg.Env, log, log
	// Its own session keeps terminal signals away, so panes end in order.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	trial := &Trial{process: cmd.Process, client: client, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(trial.exited)
	}()
	if err := trial.waitReady(ctx); err != nil {
		// Whatever answers on the socket is not known to be this process, so
		// only the process itself is signalled.
		err = errors.Join(err, trial.terminate())
		if output, readErr := os.ReadFile(cfg.LogPath); readErr == nil && len(output) > 0 {
			err = fmt.Errorf("%w\n%s", err, strings.TrimSpace(string(output)))
		}
		return nil, err
	}
	return trial, nil
}

func (t *Trial) waitReady(ctx context.Context) error {
	tick := time.NewTicker(trialPoll)
	defer tick.Stop()
	for {
		if status, err := t.client.Status(ctx); err == nil {
			if status.PID != t.process.Pid {
				return fmt.Errorf("the socket belongs to another daemon (pid %d)", status.PID)
			}
			return nil
		}
		select {
		case <-t.exited:
			return errors.New("the trial daemon exited before it was ready")
		case <-ctx.Done():
			return fmt.Errorf("the trial daemon did not become ready: %w", ctx.Err())
		case <-tick.C:
		}
	}
}

// Stop ends the daemon and its panes, and returns once the process is gone.
// Only this very process is asked over the socket; one that does not answer
// is terminated.
func (t *Trial) Stop(ctx context.Context) error {
	askCtx, cancel := context.WithTimeout(ctx, trialStopWait)
	defer cancel()
	if status, err := t.client.Status(askCtx); err == nil && status.PID == t.process.Pid {
		if t.client.Shutdown(askCtx) == nil && t.gone(trialStopWait) {
			return nil
		}
	}
	return t.terminate()
}

func (t *Trial) terminate() error {
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		if t.gone(0) {
			return nil
		}
		_ = t.process.Signal(signal)
		if t.gone(trialKillWait) {
			return nil
		}
	}
	return fmt.Errorf("the trial daemon (pid %d) did not stop", t.process.Pid)
}

func (t *Trial) gone(wait time.Duration) bool {
	select {
	case <-t.exited:
		return true
	default:
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-t.exited:
		return true
	case <-timer.C:
		return false
	}
}
