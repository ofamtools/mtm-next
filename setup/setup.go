// Package setup configures harnesses declaratively from targets.json and renders live agent guidance.
package setup

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	MCPTransportHTTP, MCPTransportStdio                                                  = "http", "stdio"
	DefaultMCPURL, DefaultMCPCmd                                                         = "http://127.0.0.1:4388/mcp", "mtm-next"
	StatusCreated, StatusUpdated, StatusUnchanged, StatusSkipped, StatusMissing          = "created", "updated", "unchanged", "skipped", "missing"
	StatusOutdated, StatusWouldCreate, StatusWouldUpdate, StatusPurged, StatusWouldPurge = "outdated", "would_create", "would_update", "purged", "would_purge"
	primePointerBody                                                                     = "## Matomeru Live Guidance\nWhen `MTM_PANE_ID` is set, run `mtm-next prime` at session start for live MCP tools, CLI commands, and active pane/task context.\nRead topic playbooks on demand with `mtm-next skill <topic>` (or `mtm-next --skill <topic>`); list topics with `mtm-next skill --list`.\nCheck your agent mailbox via MCP (`agent.inbox`) and link lanes, docs, pages, and context to the active task.\nA task's subtasks are part of its request; read `data.task_tree` before starting."
)

//go:embed targets.json assets/ofam-rules.md assets/skills assets/extensions/mtm-omp-agent-state.ts
var assetsFS embed.FS

type Options struct {
	Home, Transport, MCPURL, MCPCmd string
	Only                            []string
	FullRules, DryRun, Check        bool
}
type Action struct {
	Component string `json:"component"`
	Target    string `json:"target"`
	Path      string `json:"path"`
	Status    string `json:"status"`
	Detail    string `json:"detail,omitempty"`
}
type Report struct {
	OK      bool     `json:"ok"`
	Mode    string   `json:"mode"`
	DryRun  bool     `json:"dryRun,omitempty"`
	Actions []Action `json:"actions"`
}
type targetSpec struct {
	Component, Name, Format, Path, Asset, Section, Key, MatchKey, MatchSubstr string
	JSONPath, HTTPLines, StdioLines                                           []string
	HTTP, Stdio                                                               map[string]any
	Events                                                                    map[string][]any
	Value                                                                     any
}

func SkillsFS() fs.FS { sub, _ := fs.Sub(assetsFS, "assets/skills"); return sub }
func OFAMRulesBlock() string {
	b, _ := assetsFS.ReadFile("assets/ofam-rules.md")
	return strings.TrimSpace(string(b))
}
func Sync(opts Options) (Report, error) { opts.Check = false; return runTargets("sync", opts, false) }
func Check(opts Options) (Report, error) {
	opts.Check, opts.DryRun = true, false
	return runTargets("check", opts, false)
}
func Purge(opts Options) (Report, error) { opts.Check = false; return runTargets("purge", opts, true) }

func runTargets(mode string, opts Options, purge bool) (Report, error) {
	rep, home, err := Report{OK: true, Mode: mode, DryRun: opts.DryRun}, strings.TrimSpace(opts.Home), error(nil)
	if home == "" {
		home, err = os.UserHomeDir()
	}
	tr := orDefault(strings.ToLower(opts.Transport), MCPTransportHTTP)
	if err == nil && tr != MCPTransportHTTP && tr != MCPTransportStdio {
		err = fmt.Errorf("unknown transport %q (want http or stdio)", opts.Transport)
	}
	if err != nil {
		return rep, err
	}
	rawTargets, _ := assetsFS.ReadFile("targets.json")
	esc := func(s string) string { b := mustJSON(s); return string(b[1 : len(b)-1]) }
	var targets []targetSpec
	if err = json.Unmarshal([]byte(strings.NewReplacer("{{url}}", esc(orDefault(opts.MCPURL, DefaultMCPURL)), "{{cmd}}", esc(orDefault(opts.MCPCmd, DefaultMCPCmd))).Replace(string(rawTargets))), &targets); err != nil {
		return rep, err
	}
	only := strings.ToLower(strings.Join(opts.Only, ","))
	seen, tag, body := map[string]string{}, pick(opts.FullRules, "ofam", "mtm-prime"), pick(opts.FullRules, OFAMRulesBlock(), primePointerBody)
	for _, t := range targets {
		if only != "" && !strings.Contains(","+strings.ReplaceAll(only, " ", "")+",", ","+t.Component+",") {
			continue
		}
		p := filepath.Join(filepath.Clean(home), filepath.FromSlash(t.Path))
		if c := canonicalPath(p); t.Format == "marker" && seen[c] != "" {
			rep.Actions = append(rep.Actions, Action{t.Component, t.Name, p, StatusSkipped, "symlink duplicate of " + seen[c]})
			continue
		} else if t.Format == "marker" {
			seen[c] = t.Name
		}
		act, err := applyTarget(t, p, tr, tag, body, opts, purge)
		rep.Actions = append(rep.Actions, act)
		if err != nil {
			return rep, err
		}
	}
	rep.OK = !opts.Check || !slices.ContainsFunc(rep.Actions, func(a Action) bool { return a.Status != StatusUnchanged && a.Status != StatusSkipped })
	return rep, nil
}

func orDefault(v, fb string) string {
	return pick(strings.TrimSpace(v) != "", strings.TrimSpace(v), fb)
}
func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
