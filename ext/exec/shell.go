package exec

import (
	"bytes"
	"context"
	"errors"
	osexec "os/exec"
	"strings"
	"time"
)

// ShellCommand is a command line or argv with a working directory and stdin.
type ShellCommand struct {
	Command string
	Argv    []string // bypasses the shell when supplied
	Dir     string
	Stdin   string
	// Limit caps each captured stream in bytes; zero keeps everything.
	Limit int
}

// ShellResult is what a finished shell command wrote and how it exited.
type ShellResult struct {
	Stdout     string
	Stderr     string
	ExitCode   int
	Err        error
	Truncated  bool
	StartedAt  time.Time
	FinishedAt time.Time
}

// Shell runs cmd, feeds it Stdin and captures stdout and stderr apart. A command that exits non-zero reports its code with a nil
// Err; Err is set when the command could not run or ctx ended it.
func Shell(ctx context.Context, cmd ShellCommand) ShellResult {
	res := ShellResult{StartedAt: time.Now()}
	argv := cmd.Argv
	if len(argv) == 0 && strings.TrimSpace(cmd.Command) != "" {
		argv = []string{"/bin/sh", "-c", cmd.Command}
	}
	proc, err := command(ctx, argv)
	if err != nil {
		res.Err, res.ExitCode, res.FinishedAt = err, -1, res.StartedAt
		return res
	}
	proc.Dir = cmd.Dir
	if cmd.Stdin != "" {
		proc.Stdin = strings.NewReader(cmd.Stdin)
	}
	stdout, stderr := &capBuffer{limit: cmd.Limit}, &capBuffer{limit: cmd.Limit}
	proc.Stdout, proc.Stderr = stdout, stderr
	err = proc.Run()
	res.FinishedAt = time.Now()
	res.Stdout, res.Stderr = stdout.String(), stderr.String()
	res.Truncated = stdout.truncated || stderr.truncated
	var exit *osexec.ExitError
	switch {
	case ctx.Err() != nil:
		res.Err, res.ExitCode = ctx.Err(), -1
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
	case err != nil:
		res.Err, res.ExitCode = err, -1
	}
	return res
}

// capBuffer keeps the first limit bytes and keeps accepting the rest, so a
// chatty command still runs to its end.
type capBuffer struct {
	// buf is a field, not embedded: an embedded buffer's ReadFrom would let
	// io.Copy bypass the cap.
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *capBuffer) String() string { return b.buf.String() }

func (b *capBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return b.buf.Write(p)
	}
	if room := b.limit - b.buf.Len(); room < len(p) {
		b.truncated = true
		if room > 0 {
			b.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return b.buf.Write(p)
}
