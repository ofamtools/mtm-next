package setup

import (
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
)

type SkillSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}
type ToolSummary struct{ Name, Group, Description string }
type ToolGroupSummary struct {
	Group string   `json:"group"`
	Count int      `json:"count"`
	Tools []string `json:"tools"`
}
type PrimeInput struct {
	Mode, Version string
	Env           map[string]string
	Tools         []ToolSummary
}
type PrimeReport struct {
	Version     string             `json:"version"`
	Mode        string             `json:"mode"`
	Env         map[string]string  `json:"env"`
	ToolCount   int                `json:"toolCount"`
	ToolGroups  []ToolGroupSummary `json:"toolGroups,omitempty"`
	CLICommands []string           `json:"cliCommands,omitempty"`
	Skills      []SkillSummary     `json:"skills"`
}

var (
	primeEnvKeys = []string{"MTM_PANE_ID", "MTM_TASK_ID", "MTM_MCP_URL", "MTM_SOCKET"}
	cliCommands  = []string{
		"`mtm-next prime [--json] [--mode auto|mcp|cli]` — live env, MCP tools, CLI, and skills",
		"`mtm-next skill [topic | --list | --all]` — read embedded playbook (alias: `mtm-next --skill [topic]`)",
		"`mtm-next daemon <serve|status|stop|reset|upgrade>` — manage local Matomeru daemon",
		"`mtm-next setup [sync|check|purge] [--dry-run] [--transport http|stdio]` — configure/audit harnesses",
	}
)

func ListSkills() ([]SkillSummary, error) {
	matches, err := fs.Glob(SkillsFS(), "*/SKILL.md")
	out := make([]SkillSummary, 0, len(matches))
	for _, m := range matches {
		raw, _ := fs.ReadFile(SkillsFS(), m)
		_, rest, _ := strings.Cut(string(raw), "---\n")
		fm, _, _ := strings.Cut(rest, "\n---")
		name, desc := path.Dir(m), ""
		for line := range strings.SplitSeq(fm, "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok {
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				name = pick(strings.TrimSpace(k) == "name" && v != "", v, name)
				desc = pick(strings.TrimSpace(k) == "description", v, desc)
			}
		}
		out = append(out, SkillSummary{name, desc})
	}
	return out, err
}

func ReadSkill(name string) (string, error) {
	clean := path.Clean(strings.TrimSpace(strings.ReplaceAll(name, "\\", "/")))
	if clean == "" || clean == "." || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("invalid skill %q", name)
	}
	fsys, sub := SkillsFS(), strings.Contains(clean, "/")
	for _, c := range pick(sub, []string{clean, clean + ".md"}, []string{clean + "/SKILL.md"}) {
		if raw, err := fs.ReadFile(fsys, c); err == nil {
			out := strings.TrimRight(string(raw), "\n") + "\n"
			if extra, _ := fs.Glob(fsys, clean+"/*/*"); !sub && len(extra) > 0 {
				out += "\n## Bundled files\n- `" + strings.Join(extra, "`\n- `") + "`\n"
			}
			return out, nil
		}
	}
	return "", fmt.Errorf("skill %q not found (run mtm-next skill --list)", name)
}

func Prime(in PrimeInput) PrimeReport {
	mode, env, byGroup := orDefault(strings.ToLower(in.Mode), "auto"), map[string]string{}, map[string][]string{}
	for _, k := range primeEnvKeys {
		if v := strings.TrimSpace(in.Env[k]); v != "" {
			env[k] = v
		}
	}
	for _, t := range in.Tools {
		byGroup[orDefault(t.Group, "other")] = append(byGroup[orDefault(t.Group, "other")], t.Name)
	}
	var groups []ToolGroupSummary
	for _, g := range slices.Sorted(maps.Keys(byGroup)) {
		slices.Sort(byGroup[g])
		groups = append(groups, ToolGroupSummary{g, len(byGroup[g]), byGroup[g]})
	}
	skills, _ := ListSkills()
	return PrimeReport{in.Version, mode, env, pick(mode == "cli", 0, len(in.Tools)), pick(mode == "cli", []ToolGroupSummary(nil), groups), pick(mode == "mcp", []string(nil), cliCommands), skills}
}

func FormatPrime(r PrimeReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Matomeru Live Guidance (%s, mode=%s)\n\n## Environment\n", orDefault(r.Version, "dev"), r.Mode)
	for _, k := range primeEnvKeys {
		if r.Env[k] != "" {
			fmt.Fprintf(&b, "- **%s:** `%s`\n", k, r.Env[k])
		}
	}
	if len(r.Env) == 0 {
		b.WriteString("- No `MTM_*` environment variables set.\n")
	}
	if len(r.ToolGroups) > 0 {
		fmt.Fprintf(&b, "\n## MCP Tools (%d)\n", r.ToolCount)
		for _, g := range r.ToolGroups {
			fmt.Fprintf(&b, "- **%s** (%d): %s\n", g.Group, g.Count, strings.Join(g.Tools, ", "))
		}
	}
	if len(r.CLICommands) > 0 {
		b.WriteString("\n## CLI Commands\n- " + strings.Join(r.CLICommands, "\n- ") + "\n")
	}
	fmt.Fprintf(&b, "\n## Skills (%d)\n", len(r.Skills))
	for _, s := range r.Skills {
		d, _, _ := strings.Cut(strings.TrimSpace(s.Description), ". ")
		fmt.Fprintf(&b, "- **%s** — %s\n", s.Name, d)
	}
	return b.String() + "\nRun `mtm-next skill <topic>` (or `mtm-next --skill <topic>`) to read any skill.\n"
}
