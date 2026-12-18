package subsystems

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

type pipelineSteps = map[string]func(values.RunState, values.Args) values.RunState

// newScanPrototype opens a prototype over an empty home, with the model
// probes answered from stdout by program name.
func newScanPrototype(t *testing.T, stdout map[string]string) (*Prototype, pipelineSteps, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "scan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := NewPrototype(store, nil, WithShellRunner(shellio.RunnerFunc(func(_ context.Context, req shellio.Request) shellio.Result {
		if len(req.Argv) > 0 {
			if out, ok := stdout[req.Argv[0]]; ok {
				return shellio.Result{Stdout: out}
			}
		}
		return shellio.Result{Error: "executable file not found"}
	})))
	return proto, proto.globalSteps(), home
}

func writeFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func loadModel(t *testing.T, proto *Prototype, id string) values.Record {
	t.Helper()
	rec, err := proto.Records().Load(values.Ref{Kind: "model", ID: id})
	if err != nil {
		t.Fatalf("load model %s: %v", id, err)
	}
	return rec
}

func TestMachineScanUpsertsModelsAndContext(t *testing.T) {
	proto, steps, home := newScanPrototype(t, map[string]string{
		"opencode": "openai/gpt-x\nlmstudio/qwen/qwen3\n",
		"o-ai": `[{"data":{"cliSlug":"openai/gpt-x","slug":"gpt-x","provider":"openai","harness":"omp"}},
			{"data":{"cliSlug":"opus","slug":"opus","provider":"anthropic","harness":"claude"}},
			{"data":{"cliSlug":"far/away","slug":"away","provider":"far","harness":"pi","access":"no configured credentials reported"}}]`,
	})
	writeFixture(t, filepath.Join(home, ".codex/config.toml"), "model = \"gpt-x\"\n")
	writeFixture(t, filepath.Join(home, ".config/matomeru/harnesses.json"), `{"harnesses":{"omp":{"defaultModel":"model:omp-glm"}}}`)
	repo := filepath.Join(home, "app")
	writeFixture(t, filepath.Join(repo, ".git/HEAD"), "")
	writeFixture(t, filepath.Join(repo, "AGENTS.md"), "")
	writeFixture(t, filepath.Join(repo, "go.mod"), "")
	opusSeed := loadModel(t, proto, "claude-opus-5-5")
	if _, err := opusSeed.Set("notes", "mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := loadModel(t, proto, "claude-opus-5-5").Set("harnesses", []string{"harness:claude-opus"}); err != nil {
		t.Fatal(err)
	}

	preview := runPipelineStep(t, steps, "pipeline.machine.scan", values.Args{"dir": repo, "dryRun": true})
	if preview["modelsCreated"] != 3 || preview["modelsUpdated"] != 1 || preview["modelsUnavailable"] != 1 {
		t.Fatalf("preview counts: %+v", preview)
	}
	if _, err := proto.Records().Load(values.Ref{Kind: "model", ID: "openai-gpt-x"}); err == nil {
		t.Fatal("dry run stored a model")
	}
	if got := preview["providers"]; !reflect.DeepEqual(got, []string{"anthropic", "lmstudio", "openai"}) {
		t.Fatalf("providers = %v", got)
	}

	rs, scan := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.machine.scan", values.Args{"dir": repo})
	assertToast(t, rs, "success", "3 new, 1 updated")
	for _, key := range []string{"modelsCreated", "modelsUpdated", "modelsSkipped", "contextPreset"} {
		if scan[key] != preview[key] {
			t.Errorf("%s = %v, preview said %v", key, scan[key], preview[key])
		}
	}
	qualified := loadModel(t, proto, "openai-gpt-x")
	if got := recordStringList(qualified, "harnesses"); qualified.Field("cliModel").DisplayText() != "openai/gpt-x" || !slices.Equal(got, []string{"harness:opencode", "harness:omp"}) {
		t.Errorf("qualified model: %v", qualified.Raw())
	}
	// Codex takes the bare name, so it keeps a record and selector of its own.
	if bare := loadModel(t, proto, "gpt-x"); bare.Field("cliModel").DisplayText() != "gpt-x" || !slices.Equal(recordStringList(bare, "harnesses"), []string{"harness:codex"}) {
		t.Errorf("codex model: %v", bare.Raw())
	}
	opus := loadModel(t, proto, "claude-opus-5-5")
	if opus.Field("notes").DisplayText() != "mine" || opus.Field("name").DisplayText() != "Claude Opus 5.5" ||
		!slices.Equal(recordStringList(opus, "harnesses"), []string{"harness:claude-opus", "harness:claude"}) {
		t.Errorf("stored model was not merged: %v", opus.Raw())
	}
	preset, err := proto.Records().Load(values.Ref{Kind: pipeline.KindContextPreset, ID: "repo-app"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(recordStringList(preset, "paths"), []string{"~/app/AGENTS.md"}) || !slices.Equal(recordStringList(preset, "subscribeTags"), []string{"app", "go"}) {
		t.Errorf("context preset: %v", preset.Raw())
	}

	again := runPipelineStep(t, steps, "pipeline.machine.scan", values.Args{"dir": repo})
	if again["modelsCreated"] != 0 || again["modelsUpdated"] != 0 || again["modelsSkipped"] != 4 {
		t.Errorf("second scan changed models: %v", again["summary"])
	}
}

func TestMachineScanOptionsAndMissingTools(t *testing.T) {
	proto, steps, home := newScanPrototype(t, nil)
	writeFixture(t, filepath.Join(home, "app/README.md"), "")
	args := values.Args{"dir": "~/app", "includeContext": false}
	rs, out := runPipelineStepWithState(t, steps, values.RunState{}, "pipeline.machine.scan", args)
	assertToast(t, rs, "success", "no answer from opencode models")
	probes := out["probes"].([]values.Map)
	if len(probes) != 2 || probes[0]["ok"] != false || probes[0]["error"] == "" {
		t.Errorf("missing tools not reported: %v", probes)
	}
	if set, err := proto.Records().Query(values.QuerySpec{Kind: pipeline.KindContextPreset}); err != nil || set.Len() != 0 {
		t.Errorf("includeContext=false stored %d presets (%v)", set.Len(), err)
	}
	args["includeLiveProbes"] = false
	if out := runPipelineStep(t, steps, "pipeline.machine.scan", args); len(out["probes"].([]values.Map)) != 0 {
		t.Errorf("includeLiveProbes=false probed: %v", out["probes"])
	}
}

// entriesByID reads the records of every preset kind as bundle entries.
func entriesByID(t *testing.T, proto *Prototype) map[string]values.Map {
	t.Helper()
	out := map[string]values.Map{}
	for _, kind := range presetKinds {
		set, err := proto.Records().Query(values.QuerySpec{Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		for _, rec := range set.Items() {
			out[rec.Ref().String()] = presetEntry(rec)
		}
	}
	return out
}

func TestPresetBundleRoundTrips(t *testing.T) {
	t.Parallel()
	source, sourceSteps := newPipelineTestPrototype(t)
	runPipelineStep(t, sourceSteps, "pipeline.presets.seed", values.Args{})
	if _, err := source.Records().Create("model", values.Map{"name": "Local", "cliModel": "lab/local", "contextLimit": 9000, "harnesses": []string{"harness:omp"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Records().Create(pipeline.KindContextPreset, values.Map{"title": "Paths only", "slug": "paths-only", "officialOnly": false, "paths": []string{"README.md"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "new", "bundle.json")
	rs, exported := runPipelineStepWithState(t, sourceSteps, values.RunState{}, "pipeline.presets.export", values.Args{"path": path})
	assertToast(t, rs, "success", path)

	target, targetSteps := newPipelineTestPrototype(t)
	project, err := target.Records().Create(data.KindTask, values.Map{"title": "Project"})
	if err != nil {
		t.Fatal(err)
	}
	imported := runPipelineStep(t, targetSteps, "pipeline.presets.import", values.Args{"path": path, "project": project.Ref()})
	if imported["created"].(int) == 0 {
		t.Fatalf("import created nothing: %v", imported)
	}
	want, got := entriesByID(t, source), entriesByID(t, target)
	for id, entry := range want {
		if strings.HasPrefix(id, pipeline.KindConfig+":") {
			entry["project"] = project.Ref().ID
		}
		if !reflect.DeepEqual(got[id], entry) {
			t.Errorf("%s came back as %v, want %v", id, got[id], entry)
		}
	}
	if len(got) != len(want) {
		t.Errorf("target holds %d presets, want %d", len(got), len(want))
	}

	// The returned bundle imports as it is and as text; force rewrites.
	text, err := json.Marshal(exported["bundle"])
	if err != nil {
		t.Fatal(err)
	}
	if again := runPipelineStep(t, targetSteps, "pipeline.presets.import", values.Args{"bundle": exported["bundle"]}); again["created"] != 0 || again["updated"] != 0 {
		t.Errorf("second import changed presets: %v", again)
	}
	if forced := runPipelineStep(t, targetSteps, "pipeline.presets.import", values.Args{"bundle": string(text), "force": true}); forced["created"] != 0 || forced["updated"] != len(want) {
		t.Errorf("forced import = %v, want %d updated", forced, len(want))
	}
}

func TestPresetExportKindsAndImportErrors(t *testing.T) {
	t.Parallel()
	_, steps := newPipelineTestPrototype(t)
	out := runPipelineStep(t, steps, "pipeline.presets.export", values.Args{"kinds": []string{"model"}})
	if counts := out["counts"].(values.Map); len(counts) != 1 || counts["modelPresets"].(int) == 0 || out["path"] != "" {
		t.Errorf("model export: %v %v", counts, out["path"])
	}
	for _, tc := range []struct {
		verb, want string
		args       values.Args
	}{
		{"pipeline.presets.export", "unknown kind", values.Args{"kinds": []string{"task"}}},
		{"pipeline.presets.import", "give a bundle", nil},
		{"pipeline.presets.import", "schemaVersion 9", values.Args{"bundle": `{"schemaVersion":9}`}},
		{"pipeline.presets.import", "read bundle", values.Args{"bundle": "{"}},
	} {
		if err := steps[tc.verb](values.RunState{}, tc.args).Err(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s(%v) = %v, want %q", tc.verb, tc.args, err, tc.want)
		}
	}
}
