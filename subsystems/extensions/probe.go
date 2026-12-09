package extensions

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	extext "ofam.dev/mtm-next/ext/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

// ExtensionKind is the record kind stored for discovered extensions.
const ExtensionKind = "extension"

// Health states written to an extension's runStatus.
const (
	StatusHealthy   = "healthy"
	StatusDegraded  = "degraded"
	StatusOffline   = "offline"
	StatusAvailable = "available"
)

// Contribution sources recorded on discovery results.
const (
	SourceBundle = "bundle"
	SourceBinary = "binary"
	SourceBoth   = "bundle+binary"
)

// DefaultTools are the o-* tools probed when Options.Tools is nil.
var DefaultTools = []string{
	"o-ai", "o-ai2",
	"o-cmds", "o-cmds2",
	"o-csv", "o-csv2",
	"o-design",
	"o-df", "o-df2",
	"o-fleet", "o-fleet2",
	"o-gh", "o-gh2",
	"o-git", "o-git2",
	"o-json", "o-json2",
	"o-lane", "o-lane2",
	"o-links",
	"o-md", "o-md2",
	"o-mermaid", "o-mermaid2",
	"o-proj", "o-proj2",
	"o-questions", "o-questions2",
	"o-services", "o-services2",
}

// Defaults for Options fields left zero.
const (
	DefaultMaxProcesses   = 4
	DefaultProbeTimeout   = 2 * time.Second
	DefaultMaxProbeOutput = 512 << 10
)

// Result describes one discovered extension (bundle directory, probed binary,
// or both) and any declarative config contribution it provided.
type Result struct {
	Name         string
	Binary       string
	BundleDir    string
	Source       string
	Status       string
	Version      string
	Summary      string
	InstallPkg   string
	Category     string
	Capabilities []string
	Commands     []string
	Contribution values.ConfigContribution
	Err          error
	Record       *values.Record
	Changed      bool
}

func (e *engine) probeTool(ctx context.Context, name string) Result {
	toolName := filepath.Base(name)
	res := Result{
		Name:   toolName,
		Source: SourceBinary,
		Status: StatusOffline,
	}
	res.Binary = extext.FindBinary(name, e.opts.SearchDirs, !e.opts.DisablePATH)
	if res.Binary == "" {
		res.Err = fmt.Errorf("%s not found", name)
		return res
	}

	ver := e.invoke(ctx, res.Binary, "--version")
	if !ver.Exited {
		res.Err = ver.Err
		return res
	}
	res.Status = StatusHealthy
	if ver.Err == nil {
		res.Version = firstLine(ver.Stdout)
	}

	caps := e.invoke(ctx, res.Binary, "capabilities", "--json")
	if caps.Err == nil && len(bytes.TrimSpace(caps.Stdout)) > 0 {
		bundle, loadErr := ParseManifest(caps.Stdout, res.Name, filepath.Dir(res.Binary))
		if bundle.Name != "" || loadErr == nil {
			if bundle.Name != "" {
				res.Name = bundle.Name
			}
			if bundle.Summary != "" {
				res.Summary = bundle.Summary
			}
			if bundle.Version != "" {
				res.Version = bundle.Version
			}
			if bundle.InstallPkg != "" {
				res.InstallPkg = bundle.InstallPkg
			}
			if bundle.Category != "" {
				res.Category = bundle.Category
			}
			res.Capabilities = bundle.Capabilities
			res.Commands = bundle.Commands
			res.Contribution = bundle.Contribution
			if loadErr != nil {
				res.Status = StatusDegraded
				res.Err = loadErr
			}
			return res
		}
	}

	help := e.invoke(ctx, res.Binary, "--help")
	if help.Exited {
		res.Commands = helpCommands(help.Stdout)
	}
	return res
}

func (e *engine) invoke(ctx context.Context, bin string, args ...string) extext.ProbeResult {
	if err := e.acquire(ctx); err != nil {
		return extext.ProbeResult{Err: err}
	}
	defer e.release()
	return extext.Probe(ctx, bin, e.opts.ProbeTimeout, e.opts.MaxProbeOutput, args...)
}

func (e *engine) acquire(ctx context.Context) error {
	select {
	case e.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *engine) release() { <-e.sem }

func firstLine(out []byte) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line)
}

func helpCommands(out []byte) []string {
	var cmds []string
	in := false
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			continue
		case line[0] != ' ' && line[0] != '\t':
			in = strings.HasSuffix(strings.ToLower(trimmed), "commands:")
		case in:
			word, _, _ := strings.Cut(trimmed, " ")
			fields := strings.Fields(word)
			if len(fields) == 0 {
				continue
			}
			cmd := strings.TrimRight(fields[0], ":,")
			if cmd != "" && !strings.HasPrefix(cmd, "-") && !slices.Contains(cmds, cmd) {
				cmds = append(cmds, cmd)
			}
		}
	}
	return cmds
}
