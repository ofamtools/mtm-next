// Package clipboard reads and writes the operating system's clipboard
// through the clipboard command the machine has installed.
package clipboard

import (
	"context"
	"errors"
	"fmt"
	osexec "os/exec"
	"runtime"
	"strings"
	"time"
)

// commandTimeout bounds one clipboard command, so an unanswered X selection
// cannot hold the caller.
const commandTimeout = 5 * time.Second

var errNoCommand = errors.New("no system clipboard command found (pbcopy, wl-copy, xclip or xsel)")

// tool is one installed clipboard program: how it copies and how it pastes.
type tool struct {
	copy, paste []string
}

// System is the machine's clipboard.
type System struct {
	tools []tool
	look  func(string) (string, error)
	run   func(argv []string, stdin string) (string, error)
	goos  string
}

// New returns the clipboard of this machine. The command is looked up on
// each use, so a session that gains or loses one needs no restart.
func New() System {
	return System{tools: toolsFor(runtime.GOOS), look: osexec.LookPath, run: runCommand, goos: runtime.GOOS}
}

func toolsFor(goos string) []tool {
	mac := tool{copy: []string{"pbcopy"}, paste: []string{"pbpaste"}}
	if goos == "darwin" {
		return []tool{mac}
	}
	return []tool{
		{copy: []string{"wl-copy"}, paste: []string{"wl-paste", "--no-newline"}},
		{copy: []string{"xclip", "-selection", "clipboard"}, paste: []string{"xclip", "-selection", "clipboard", "-o"}},
		{copy: []string{"xsel", "--clipboard", "--input"}, paste: []string{"xsel", "--clipboard", "--output"}},
		mac,
	}
}

// Copy puts text on the clipboard.
func (s System) Copy(text string) error {
	_, err := s.first(func(t tool) []string { return t.copy }, text)
	return err
}

// Read returns the text on the clipboard.
func (s System) Read() (string, error) {
	return s.first(func(t tool) []string { return t.paste }, "")
}

// first runs the first installed command that works; with several display
// servers' tools installed, only one of them may answer.
func (s System) first(argv func(tool) []string, stdin string) (string, error) {
	err := errNoCommand
	for _, t := range s.tools {
		command := argv(t)
		if _, missing := s.look(command[0]); missing != nil {
			continue
		}
		out, failed := s.run(command, stdin)
		if failed == nil {
			return out, nil
		}
		err = fmt.Errorf("%s: %w", command[0], failed)
	}
	return "", err
}

func runCommand(argv []string, stdin string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	cmd := osexec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(stdin)
	if stdin != "" {
		// A copy command may stay behind to serve the selection; it must not
		// hold a pipe this call waits on.
		return "", cmd.Run()
	}
	out, err := cmd.Output()
	return string(out), err
}
