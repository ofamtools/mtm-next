package setup_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/setup"
)

func mustWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func TestSyncCheckPurgeRoundTrip(t *testing.T) {
	t.Parallel()
	home := t.TempDir()

	// Seed sibling user content across every surface + a symlinked rules target.
	claudeMD := filepath.Join(home, ".claude", "CLAUDE.md")
	codexMD := filepath.Join(home, ".codex", "AGENTS.md")
	mustWrite(t, claudeMD, "# User Claude Rules\nKeep this.\n")
	if err := os.MkdirAll(filepath.Dir(codexMD), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(claudeMD, codexMD); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"other":{"command":"other-mcp"}},"theme":"dark"}`+"\n")
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), `{"model":"opus","hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo user-hook"}]}]}}`+"\n")
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "[model]\nname = \"o3\"\n\n[features]\nother = true\n")
	mustWrite(t, filepath.Join(home, ".gemini", "settings.json"), `{"security":{"ok":true},"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo gem-user"}]}]}}`+"\n")
	mustWrite(t, filepath.Join(home, ".gemini", "config", "hooks.json"), `{"user-hook":{"Stop":[]}}`+"\n")
	userSkill := filepath.Join(home, ".agents", "skills", "user-custom", "SKILL.md")
	mustWrite(t, userSkill, "---\nname: user-custom\n---\n")

	// Initial check reports drift.
	rep, err := setup.Check(setup.Options{Home: home})
	if err != nil {
		t.Fatalf("initial Check: %v", err)
	}
	if rep.OK {
		t.Fatalf("expected initial Check OK=false, got true")
	}

	// Sync default (HTTP MCP + prime pointer rules + skills + hooks).
	rep, err = setup.Sync(setup.Options{Home: home})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	// Verify symlink deduplication skipped codex rules.
	skippedCodex := false
	for _, a := range rep.Actions {
		if a.Component == "rules" && a.Target == "codex" && a.Status == setup.StatusSkipped {
			skippedCodex = true
		}
	}
	if !skippedCodex {
		t.Fatalf("expected codex symlink rules target to be skipped, actions=%+v", rep.Actions)
	}
	if got := mustRead(t, claudeMD); !strings.Contains(got, "# User Claude Rules") || strings.Count(got, "<!-- mtm-prime:begin -->") != 1 {
		t.Fatalf("unexpected CLAUDE.md:\n%s", got)
	}

	// Verify HTTP MCP headers & sibling preservation.
	var claudeJSON map[string]any
	if err := json.Unmarshal([]byte(mustRead(t, filepath.Join(home, ".claude.json"))), &claudeJSON); err != nil {
		t.Fatal(err)
	}
	servers := claudeJSON["mcpServers"].(map[string]any)
	if servers["other"] == nil || claudeJSON["theme"] != "dark" {
		t.Fatalf("lost sibling data in .claude.json: %+v", claudeJSON)
	}
	mtmSrv := servers["mtm"].(map[string]any)
	if mtmSrv["url"] != setup.DefaultMCPURL || mtmSrv["headers"].(map[string]any)["X-MTM-Pane-ID"] != "${MTM_PANE_ID:-}" {
		t.Fatalf("unexpected claude HTTP MCP config: %+v", mtmSrv)
	}
	if got := mustRead(t, filepath.Join(home, ".gemini", "antigravity", "mcp_config.json")); !strings.Contains(got, `"serverUrl": "`+setup.DefaultMCPURL+`"`) {
		t.Fatalf("unexpected antigravity mcp_config.json:\n%s", got)
	}
	if got := mustRead(t, filepath.Join(home, ".codex", "config.toml")); !strings.Contains(got, "[mcp_servers.mtm]") || !strings.Contains(got, "env_http_headers") || !strings.Contains(got, "hooks = true") || !strings.Contains(got, "other = true") {
		t.Fatalf("unexpected codex config.toml:\n%s", got)
	}
	if got := mustRead(t, filepath.Join(home, ".claude", "settings.json")); !strings.Contains(got, "echo user-hook") || !strings.Contains(got, "mtm-hook claude-code") {
		t.Fatalf("unexpected claude settings.json:\n%s", got)
	}
	if got := mustRead(t, filepath.Join(home, ".gemini", "config", "hooks.json")); !strings.Contains(got, `"user-hook"`) || !strings.Contains(got, `"mtm-agent-state"`) {
		t.Fatalf("unexpected antigravity hooks.json:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".omp", "agent", "extensions", "mtm-omp-agent-state.ts")); err != nil {
		t.Fatalf("OMP extension missing: %v", err)
	}

	// Check after Sync must be OK with every target unchanged or skipped.
	rep, err = setup.Check(setup.Options{Home: home})
	if err != nil {
		t.Fatalf("Check after Sync: %v", err)
	}
	if !rep.OK {
		t.Fatalf("expected Check OK=true after Sync, actions=%+v", rep.Actions)
	}
	for _, a := range rep.Actions {
		if a.Status != setup.StatusUnchanged && a.Status != setup.StatusSkipped {
			t.Errorf("expected unchanged/skipped after Sync, got %+v", a)
		}
	}

	// Re-sync with stdio transport updates MCP cleanly and converges.
	if _, err := setup.Sync(setup.Options{Home: home, Transport: setup.MCPTransportStdio, Only: []string{"mcp"}}); err != nil {
		t.Fatalf("Sync stdio: %v", err)
	}
	if got := mustRead(t, filepath.Join(home, ".claude.json")); !strings.Contains(got, `"command": "mtm-next"`) {
		t.Fatalf("expected stdio command in .claude.json:\n%s", got)
	}
	if got := mustRead(t, filepath.Join(home, ".codex", "config.toml")); !strings.Contains(got, `command = "mtm-next"`) {
		t.Fatalf("expected stdio command in codex config.toml:\n%s", got)
	}
	if rep, err := setup.Check(setup.Options{Home: home, Transport: setup.MCPTransportStdio, Only: []string{"mcp"}}); err != nil || !rep.OK {
		t.Fatalf("expected stdio Check OK=true, err=%v rep=%+v", err, rep)
	}

	// Purge removes all managed state while preserving every sibling user artifact.
	if _, err := setup.Purge(setup.Options{Home: home}); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if got := mustRead(t, claudeMD); got != "# User Claude Rules\nKeep this.\n" {
		t.Fatalf("CLAUDE.md not cleanly restored after Purge:\n%q", got)
	}
	if got := mustRead(t, filepath.Join(home, ".claude.json")); strings.Contains(got, `"mtm"`) || !strings.Contains(got, `"other"`) {
		t.Fatalf(".claude.json sibling not preserved after Purge:\n%s", got)
	}
	if got := mustRead(t, filepath.Join(home, ".claude", "settings.json")); strings.Contains(got, "mtm-hook") || !strings.Contains(got, "echo user-hook") {
		t.Fatalf("claude settings.json sibling hook not preserved:\n%s", got)
	}
	if got := mustRead(t, filepath.Join(home, ".codex", "config.toml")); strings.Contains(got, "mcp_servers.mtm") || strings.Contains(got, "hooks = true") || !strings.Contains(got, "other = true") {
		t.Fatalf("codex config.toml siblings not preserved:\n%s", got)
	}
	if got := mustRead(t, filepath.Join(home, ".gemini", "config", "hooks.json")); strings.Contains(got, "mtm-agent-state") || !strings.Contains(got, "user-hook") {
		t.Fatalf("antigravity hooks.json sibling not preserved:\n%s", got)
	}
	if _, err := os.Stat(userSkill); err != nil {
		t.Fatalf("user custom skill deleted during Purge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".omp", "agent", "extensions", "mtm-omp-agent-state.ts")); !os.IsNotExist(err) {
		t.Fatalf("expected OMP extension removed on Purge, err=%v", err)
	}
	if rep, err := setup.Check(setup.Options{Home: home}); err != nil || rep.OK {
		t.Fatalf("expected Check OK=false after Purge, err=%v rep=%+v", err, rep)
	}
}

func TestDryRunAndFullRules(t *testing.T) {
	t.Parallel()
	home := t.TempDir()

	rep, err := setup.Sync(setup.Options{Home: home, DryRun: true, Only: []string{"rules"}, FullRules: true})
	if err != nil {
		t.Fatalf("DryRun Sync: %v", err)
	}
	if len(rep.Actions) == 0 || rep.Actions[0].Status != setup.StatusWouldCreate {
		t.Fatalf("expected would_create on dry-run, got %+v", rep.Actions)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("dry-run should not write files")
	}

	if _, err := setup.Sync(setup.Options{Home: home, Only: []string{"rules"}, FullRules: true}); err != nil {
		t.Fatalf("FullRules Sync: %v", err)
	}
	got := mustRead(t, filepath.Join(home, ".claude", "CLAUDE.md"))
	if !strings.Contains(got, "<!-- ofam:begin -->") || !strings.Contains(got, setup.OFAMRulesBlock()) {
		t.Fatalf("expected full OFAM rules block")
	}
	if _, err := setup.Purge(setup.Options{Home: home, Only: []string{"rules"}, FullRules: true}); err != nil {
		t.Fatalf("FullRules Purge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("expected empty file removed on full-rules purge")
	}
}

func TestSkillsAndPrime(t *testing.T) {
	t.Parallel()

	skills, err := setup.ListSkills()
	if err != nil || len(skills) == 0 {
		t.Fatalf("ListSkills err=%v len=%d", err, len(skills))
	}
	if body, err := setup.ReadSkill("mtm-data"); err != nil || !strings.Contains(body, "# mtm-data") {
		t.Fatalf("ReadSkill(mtm-data) err=%v", err)
	}
	if body, err := setup.ReadSkill("subsystems"); err != nil || !strings.Contains(body, "## Bundled files") || !strings.Contains(body, "subsystems/references/principles.md") {
		t.Fatalf("ReadSkill(subsystems) missing bundled files list: err=%v", err)
	}
	if body, err := setup.ReadSkill("subsystems/references/principles.md"); err != nil || len(body) == 0 {
		t.Fatalf("ReadSkill bundled reference failed: err=%v", err)
	}
	if _, err := setup.ReadSkill("../escape"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}

	rep := setup.Prime(setup.PrimeInput{
		Version: "1.2.3",
		Env:     map[string]string{"MTM_PANE_ID": "p-1", "MTM_TASK_ID": "t-2"},
		Tools: []setup.ToolSummary{
			{Name: "data.query", Group: "data"},
			{Name: "ui.create_page", Group: "ui"},
		},
	})
	if rep.ToolCount != 2 || len(rep.ToolGroups) != 2 || rep.Env["MTM_PANE_ID"] != "p-1" {
		t.Fatalf("unexpected PrimeReport: %+v", rep)
	}
	text := setup.FormatPrime(rep)
	for _, want := range []string{"1.2.3", "MTM_PANE_ID", "data.query", "ui.create_page", "mtm-data"} {
		if !strings.Contains(text, want) {
			t.Errorf("FormatPrime missing %q:\n%s", want, text)
		}
	}
	if cliRep := setup.Prime(setup.PrimeInput{Mode: "cli", Tools: []setup.ToolSummary{{Name: "a", Group: "g"}}}); cliRep.ToolCount != 0 || len(cliRep.CLICommands) == 0 {
		t.Fatalf("cli mode should hide MCP tools: %+v", cliRep)
	}
	if mcpRep := setup.Prime(setup.PrimeInput{Mode: "mcp", Tools: []setup.ToolSummary{{Name: "a", Group: "g"}}}); mcpRep.ToolCount != 1 || len(mcpRep.CLICommands) != 0 {
		t.Fatalf("mcp mode should hide CLI commands: %+v", mcpRep)
	}
}
