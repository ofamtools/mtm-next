package exec

import (
	"bytes"
	"context"
	"errors"
	osexec "os/exec"
	"strings"
	"time"
)

// ShellCommand is one command line for the POSIX shell, with the directory
// it runs in and the text it reads on stdin.
type ShellCommand struct {
	Command string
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

// Shell runs cmd through /bin/sh -c, feeds it Stdin and captures stdout and
// stderr apart. A command that exits non-zero reports its code with a nil
// Err; Err is set when the command could not run or ctx ended it.
func Shell(ctx context.Context, cmd ShellCommand) ShellResult {
	res := ShellResult{StartedAt: time.Now()}
	if strings.TrimSpace(cmd.Command) == "" {
		res.Err, res.ExitCode, res.FinishedAt = errEmptyCommand, -1, res.StartedAt
		return res
	}
	proc := osexec.CommandContext(ctx, "/bin/sh", "-c", cmd.Command)
	proc.Dir = cmd.Dir
	if cmd.Stdin != "" {
		proc.Stdin = strings.NewReader(cmd.Stdin)
	}
	stdout, stderr := &capBuffer{limit: cmd.Limit}, &capBuffer{limit: cmd.Limit}
	proc.Stdout, proc.Stderr = stdout, stderr
	err := proc.Run()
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
