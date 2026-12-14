// Package shellio is the pure side of Shell I/O: a command line's context
// variables and shell-safe expansion, per-prefix history, and the request
// and result values exchanged with the process host. The ext/exec adapter
// runs the process; a host or test may supply any other Runner.
package shellio

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Request is a command line or an argument vector ready for the host.
type Request struct {
	Command string
	Argv    []string // executed directly when supplied
	Dir     string
	Stdin   string
	// Limit caps each captured stream in bytes; zero keeps everything.
	Limit int
	// Timeout ends the command; zero lets it run until its context ends.
	Timeout time.Duration
}

// Result is what a finished command wrote and how it exited. Error is the
// reason the command could not run or was ended; a non-zero exit is not one.
type Result struct {
	Stdout     string
	Stderr     string
	ExitCode   int
	Error      string
	Truncated  bool
	StartedAt  time.Time
	FinishedAt time.Time
}

// OK reports a command that ran and exited zero.
func (r Result) OK() bool { return r.Error == "" && r.ExitCode == 0 }

// Duration is how long the command ran.
func (r Result) Duration() time.Duration { return r.FinishedAt.Sub(r.StartedAt) }

// Runner runs a request on some process host.
type Runner interface {
	Run(ctx context.Context, req Request) Result
}

// RunnerFunc adapts a function to Runner.
type RunnerFunc func(ctx context.Context, req Request) Result

// Run calls f.
func (f RunnerFunc) Run(ctx context.Context, req Request) Result { return f(ctx, req) }

// Options configures a ShellIO; a nil Runner is the local /bin/sh.
type Options struct {
	Runner Runner
}

// ShellIO is the subsystem entry point: it runs command lines and remembers
// them per prefix.
type ShellIO struct {
	engine *engine
}

// New returns a ShellIO over opts.
func New(opts Options) *ShellIO { return &ShellIO{engine: newEngine(opts)} }

// Run executes req, bounded by its Timeout.
func (s *ShellIO) Run(ctx context.Context, req Request) Result { return s.engine.run(ctx, req) }

// History returns the lines remembered under prefix, oldest first.
func (s *ShellIO) History(prefix string) []string { return s.engine.lines(prefix) }

// Remember appends line to prefix's history, skipping a blank line and an
// immediate repeat, and keeps the newest limit lines (zero keeps all).
func (s *ShellIO) Remember(prefix, line string, limit int) { s.engine.remember(prefix, line, limit) }

// engine owns the runner and the history behind the entry point.
type engine struct {
	runner Runner

	mu      sync.Mutex
	history map[string][]string
}

func newEngine(opts Options) *engine {
	runner := opts.Runner
	if runner == nil {
		runner = localShell{}
	}
	return &engine{runner: runner, history: map[string][]string{}}
}

func (e *engine) run(ctx context.Context, req Request) Result {
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	return e.runner.Run(ctx, req)
}

func (e *engine) lines(prefix string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.history[prefix])
}

func (e *engine) remember(prefix, line string, limit int) {
	if line == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	lines := e.history[prefix]
	if len(lines) == 0 || lines[len(lines)-1] != line {
		lines = append(lines, line)
	}
	if limit > 0 && len(lines) > limit {
		lines = slices.Clone(lines[len(lines)-limit:])
	}
	e.history[prefix] = lines
}
