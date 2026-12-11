package terminal

import (
	"context"

	"ofam.dev/mtm-next/ext/daemon"
	"ofam.dev/mtm-next/subsystems/values"
)

// daemonClient is the Client over the live mtm daemon's PTYs.
type daemonClient struct {
	client *daemon.Client
}

// NewDaemonClient returns the Client over the daemon listening on
// socketPath (the daemon's own default socket when empty). It only talks to
// a daemon that is already there: it never starts one.
func NewDaemonClient(socketPath string) Client {
	return daemonClient{client: daemon.Connect(socketPath)}
}

// DaemonSocket resolves socketPath as the daemon does, and reports whether
// a socket exists there.
func DaemonSocket(socketPath string) (string, bool) {
	return daemon.Socket(socketPath)
}

// DaemonUpgradeResult describes a completed zero-downtime daemon handoff.
type DaemonUpgradeResult struct {
	PID        int
	Binary     string
	Socket     string
	PaneCount  int
	Generation int
}

// DaemonUpgrader talks to a live daemon to check liveness and perform a
// zero-downtime exec handoff that preserves all running agent sessions.
type DaemonUpgrader interface {
	DaemonRunning(ctx context.Context) (bool, int, error)
	Upgrade(ctx context.Context, binary string) (DaemonUpgradeResult, error)
}

type daemonUpgrader struct{ client *daemon.Client }

// NewDaemonUpgrader returns a DaemonUpgrader for the daemon on socketPath.
func NewDaemonUpgrader(socketPath string) DaemonUpgrader {
	return daemonUpgrader{client: daemon.Connect(socketPath)}
}

func (u daemonUpgrader) DaemonRunning(ctx context.Context) (bool, int, error) {
	return u.client.DaemonRunning(ctx)
}

func (u daemonUpgrader) Upgrade(ctx context.Context, binary string) (DaemonUpgradeResult, error) {
	res, err := u.client.Upgrade(ctx, binary)
	if err != nil {
		return DaemonUpgradeResult{}, err
	}
	return DaemonUpgradeResult{
		PID:        res.PID,
		Binary:     res.Binary,
		Socket:     res.Socket,
		PaneCount:  res.PaneCount,
		Generation: res.Generation,
	}, nil
}

func (d daemonClient) Snapshot(paneID string) (ScreenBuffer, bool, error) {
	frame, found, err := d.client.Snapshot(context.Background(), paneID)
	if err != nil || !found {
		return ScreenBuffer{}, false, err
	}
	return NewScreenBuffer(ScreenSpec{
		PaneID: paneID, Lines: frame.Plain, Styled: frame.Styled, Scrollback: frame.Scrollback,
		Size: values.Size{Width: frame.Cols, Height: frame.Rows}, Title: frame.Title,
		Cursor: Cursor{X: frame.CursorX, Y: frame.CursorY, Visible: frame.CursorVisible},
	}).withInputModes(frame.InputModes()), true, nil
}

func (d daemonClient) Write(paneID string, data []byte) error {
	return d.client.Send(context.Background(), paneID, data)
}

func (d daemonClient) Close(paneID string) error {
	return d.client.Close(context.Background(), paneID)
}

func (d daemonClient) Resize(paneID string, size values.Size) error {
	return d.client.Resize(context.Background(), paneID, size.Width, size.Height)
}

func (d daemonClient) Status(paneID string) (PaneStatus, bool, error) {
	p, found, err := d.client.Status(context.Background(), paneID)
	if err != nil || !found {
		return PaneStatus{}, false, err
	}
	return PaneStatus{
		PaneID: p.ID, Running: !p.Exited, HookState: p.HookState, PID: p.PID,
		ExitCode: p.ExitCode, Title: p.Title, Size: values.Size{Width: p.Cols, Height: p.Rows},
	}, true, nil
}
