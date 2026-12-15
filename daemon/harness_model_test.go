package daemon

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

func TestResolveHarnessModelLaunch(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.EnsureSeedRecords(daemonActor); err != nil {
		t.Fatal(err)
	}
	cfgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, "harnesses.json"), []byte(`{"harnesses":{"omp":{"command":["omp","-m","configured"],"env":{"FILE_SETTING":"keep"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	omp := core.Ref{Kind: "harness", ID: "omp"}
	if _, _, err := store.Patch(data.PatchInput{Ref: omp, Fields: map[string]any{"env": map[string]string{"RECORD_SETTING": "edited"}}}, daemonActor); err != nil {
		t.Fatal(err)
	}
	deepseek := core.Ref{Kind: "model", ID: "omp-deepseek"}
	if _, _, err := store.Patch(data.PatchInput{Ref: deepseek, Fields: map[string]any{"name": "provider/deepseek-custom"}}, daemonActor); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnsureSeedRecords(daemonActor); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ selector, want string }{
		{"", "glm"},
		{"model:omp-deepseek", "provider/deepseek-custom"},
		{"omp-deepseek", "provider/deepseek-custom"},
		{"deepseek", "deepseek"},
		{"provider/deepseek-custom", "provider/deepseek-custom"},
		{"vendor/unregistered", "vendor/unregistered"},
	} {
		argv, env, model, err := ResolveHarnessModelCommand(store, cfgDir, "omp", tc.selector)
		want := []string{"omp", "--model", tc.want}
		if err != nil || model != tc.want || !slices.Equal(argv, want) || env["RECORD_SETTING"] != "edited" || env["FILE_SETTING"] != "keep" {
			t.Errorf("launch %q = %q, %v, %q, %v; want %q and merged environment", tc.selector, argv, env, model, err, want)
		}
	}
	cmd, env, _, err := ResolveHarnessLaunchWithModel(store, cfgDir, "omp", "omp-deepseek", "", "pane", "omp -m supplied", "")
	if err != nil || cmd != "omp -m supplied" || env["RECORD_SETTING"] != "edited" {
		t.Fatalf("custom pane launch = %q, %v, %v", cmd, env, err)
	}
}

func TestModelHarnessLinksFollowEveryReference(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.EnsureSeedRecords(daemonActor); err != nil {
		t.Fatal(err)
	}
	extra := core.Ref{Kind: "harness", ID: "custom/cli"}
	if _, _, err := store.Create(data.CreateInput{Kind: extra.Kind, ID: extra.ID}, daemonActor); err != nil {
		t.Fatal(err)
	}
	model := core.Ref{Kind: "model", ID: "omp-glm"}
	checkLinks := func(ref core.Ref, direction data.RelationDir, want ...string) {
		t.Helper()
		related, err := store.RelatedRecords(ref, "harness", direction)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, row := range related {
			ids = append(ids, row.ID)
		}
		slices.Sort(ids)
		if !slices.Equal(ids, want) {
			t.Fatalf("%v linked to %v, want %v", ref, ids, want)
		}
	}
	setHarnesses := func(harnesses ...string) {
		t.Helper()
		if _, _, err := store.Patch(data.PatchInput{Ref: model, Fields: map[string]any{"harnesses": harnesses}}, daemonActor); err != nil {
			t.Fatal(err)
		}
	}
	checkLinks(model, data.Outgoing, "omp")
	setHarnesses("harness:omp", "harness:custom/cli")
	checkLinks(model, data.Outgoing, "custom/cli", "omp")
	checkLinks(extra, data.Incoming, model.ID)
	setHarnesses("harness:custom/cli")
	checkLinks(model, data.Outgoing, "custom/cli")
	checkLinks(core.Ref{Kind: "harness", ID: "omp"}, data.Incoming, "omp-deepseek")
}

func TestResolveHarnessModelUsesCLIModelNotDisplayName(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.EnsureSeedRecords(daemonActor); err != nil {
		t.Fatal(err)
	}
	cfgDir := t.TempDir()
	harnessesJSON := `{
		"default": "claude-fable",
		"harnesses": {
			"claude-opus": {"command": ["claude", "--model", "opus", "--dangerously-skip-permissions"], "promptMode": "positional"},
			"claude-fable": {"command": ["claude", "--model", "fable", "--dangerously-skip-permissions"], "promptMode": "positional"},
			"claude": {"command": ["claude", "--dangerously-skip-permissions"], "promptMode": "positional"},
			"codex-sol": {"command": ["codex", "exec", "-m", "gpt-6.2-sol"], "promptMode": "positional"},
			"codex": {"command": ["codex"], "promptMode": "positional"}
		}
	}`
	if err := os.WriteFile(filepath.Join(cfgDir, "harnesses.json"), []byte(harnessesJSON), 0600); err != nil {
		t.Fatal(err)
	}

	// Also simulate an existing pre-upgrade DB record that lacks cliModel and only has display name + aliases.
	if _, _, err := store.Create(data.CreateInput{
		Kind: "model", ID: "legacy-opus",
		Fields: map[string]any{"name": "Claude Opus 5.5", "aliases": []string{"opus"}},
	}, daemonActor); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		harness  string
		selector string
		want     string
	}{
		{"claude-opus", "claude-opus-5-5", "opus"},
		{"claude-fable", "claude-fable-5-2", "fable"},
		{"claude", "claude-haiku-5-5", "haiku"},
		{"claude-opus", "legacy-opus", "opus"},
		{"codex-sol", "gpt-6.2-sol", "gpt-6.2-sol"},
		{"codex", "gpt-6.2-sol", "gpt-6.2-sol"},
		{"codex", "gpt-6-astra", "gpt-6-astra"},
	}
	for _, tc := range cases {
		argv, _, model, err := ResolveHarnessModelCommand(store, cfgDir, tc.harness, tc.selector)
		if err != nil {
			t.Fatalf("%s/%s: unexpected error: %v", tc.harness, tc.selector, err)
		}
		if model != tc.want {
			t.Errorf("%s/%s: resolved model = %q, want %q (argv=%q)", tc.harness, tc.selector, model, tc.want, argv)
		}
		if slices.Contains(argv, "Claude Opus 5.5") || slices.Contains(argv, "Claude Fable 5.2") || slices.Contains(argv, "GPT-6.2 Sol") {
			t.Errorf("%s/%s: argv leaked display name: %q", tc.harness, tc.selector, argv)
		}
	}
}
