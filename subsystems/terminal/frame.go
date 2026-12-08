package terminal

import (
	"errors"

	"ofam.dev/mtm-next/subsystems/values"
)

// readFrame assembles one projection-ready buffer using the live screen and
// current process metadata. Each RPC can fail independently.
func (e *engine) readFrame(paneID string) values.TerminalBuffer {
	screen, snapshotErr := e.Snapshot(paneID, 0)
	status, statusErr := e.Status(paneID)
	exited := false
	errorText := ""
	switch {
	case errors.Is(snapshotErr, ErrNoPane) && (statusErr == nil || errors.Is(statusErr, ErrNoPane)):
		exited = true
	case snapshotErr != nil:
		errorText = snapshotErr.Error()
	case errors.Is(statusErr, ErrNoPane):
		exited = true
	case statusErr != nil:
		errorText = statusErr.Error()
	case !status.Running:
		exited = true
	}
	return screen.withStatus(paneID, status, exited, errorText)
}

func (b ScreenBuffer) withStatus(paneID string, status PaneStatus, exited bool, errorText string) values.TerminalBuffer {
	size := b.Size()
	if size == (values.Size{}) {
		size = status.Size
	}
	title := b.Title()
	if title == "" {
		title = status.Title
	}
	return values.NewTerminalBuffer(paneID, b.lines, b.styled, b.scrollback, size).
		WithCursor(b.cursor.X, b.cursor.Y, b.cursor.Visible).
		WithStatus(title, status.Running, status.HookState, errorText).
		WithExited(exited)
}
