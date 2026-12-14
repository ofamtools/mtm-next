package shellio

import (
	"context"

	"ofam.dev/mtm-next/ext/exec"
)

// localShell runs requests through the ext/exec process adapter.
type localShell struct{}

func (localShell) Run(ctx context.Context, req Request) Result {
	out := exec.Shell(ctx, exec.ShellCommand{Command: req.Command, Argv: req.Argv, Dir: req.Dir, Stdin: req.Stdin, Limit: req.Limit})
	res := Result{
		Stdout: out.Stdout, Stderr: out.Stderr, ExitCode: out.ExitCode,
		Truncated: out.Truncated, StartedAt: out.StartedAt, FinishedAt: out.FinishedAt,
	}
	if out.Err != nil {
		res.Error = out.Err.Error()
	}
	return res
}
