package subsystems

import (
	"regexp"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func newLaunchTestPrototype(t *testing.T) (*Prototype, *dispatchFakePanes, map[string]func(values.RunState, values.Args) values.RunState, values.Ref) {
	t.Helper()
	fake := &dispatchFakePanes{}
	proto, steps := newDispatchTestPrototype(t, fake)
	runPipelineStep(t, steps, "pipeline.presets.seed", values.Args{})
	kickoff := dispatchCreate(t, proto, data.KindPane, values.Map{"title": "Kickoff"})
	return proto, fake, steps, kickoff
}

func launchState(kickoff values.Ref) values.RunState {
	return values.NewRunState(values.Screen{}, values.Map{values.CallContextKey: values.CallContext{PaneID: kickoff.ID}})
}

// TestStartPipelineOnlyWithLaunchOverrides starts from a pipeline alone (no config) with
// top-level overrides and checks the stage 1 spawn carries every one, plus the kickoff pane.
func TestStartPipelineOnlyWithLaunchOverrides(t *testing.T) {
	proto, fake, steps, kickoff := newLaunchTestPrototype(t)
	_, started := runPipelineStepWithState(t, steps, launchState(kickoff), "pipeline.start", values.Args{
		"pipeline": "generic-feature-5step",
		"harness":  "claude-opus",
		"model":    "opus",
		"cwd":      "/tmp/repo",
		"prompt":   "focus on error paths",
	})
	if started["status"] != "running" {
		t.Fatalf("run status = %v, want running", started["status"])
	}
	if len(fake.spawned) != 1 {
		t.Fatalf("spawned %d panes, want stage 1", len(fake.spawned))
	}
	req := fake.spawned[0]
	if req.Harness != "claude-opus" || req.Model != "opus" || req.Cwd != "/tmp/repo" {
		t.Fatalf("spawn harness=%q model=%q cwd=%q", req.Harness, req.Model, req.Cwd)
	}
	if !strings.Contains(req.Prompt, "focus on error paths") {
		t.Fatalf("prompt lacks run instructions:\n%s", req.Prompt)
	}
	pane := mustLoadPipelineRecord(t, proto, values.Ref{Kind: data.KindPane, ID: req.PaneID})
	if parent, _ := pane.Field("parentPane").AsRef(); parent != kickoff {
		t.Fatalf("stage 1 parentPane = %v, want kickoff %v", parent, kickoff)
	}
}

// TestStartConfigHarnessOverride checks a top-level harness beats the config's default
// agent, and a per-stage run override still beats the top-level harness.
func TestStartConfigHarnessOverride(t *testing.T) {
	_, fake, steps, kickoff := newLaunchTestPrototype(t)
	started := runPipelineStep(t, steps, "pipeline.start", values.Args{"config": "generic-repo", "harness": "codex-sol"})
	if len(fake.spawned) != 1 || fake.spawned[0].Harness != "codex-sol" {
		t.Fatalf("spawned %+v, want codex-sol", fake.spawned)
	}
	stage := started["currentStage"].(string)
	runPipelineStepWithState(t, steps, launchState(kickoff), "pipeline.start", values.Args{
		"config":    "generic-repo",
		"harness":   "codex-sol",
		"overrides": map[string]any{stage: map[string]any{"agentProfile": "codex-astra"}},
	})
	if len(fake.spawned) != 2 || fake.spawned[1].Harness != "codex-astra" {
		t.Fatalf("second spawn harness = %q, want per-stage codex-astra", fake.spawned[len(fake.spawned)-1].Harness)
	}
}

// TestExpandPipelineConfigPreset checks a config preset fills the launch slots with
// human labels.
func TestExpandPipelineConfigPreset(t *testing.T) {
	proto, _, _, _ := newLaunchTestPrototype(t)
	cfg, err := proto.resolvePipelineRef(values.Args{"config": "generic-repo"}, "config", "pipeline.config")
	if err != nil {
		t.Fatal(err)
	}
	vals, labels := proto.expandPipelineConfigPreset(cfg)
	if ref, _ := vals["pipeline"].(values.Ref); ref.Kind != "pipeline" {
		t.Fatalf("pipeline slot = %v", vals["pipeline"])
	}
	if _, ok := vals["requireQA"].(bool); !ok {
		t.Fatalf("requireQA slot = %v", vals["requireQA"])
	}
	if vals["agentProfile"] == nil && vals["harness"] == nil {
		t.Fatalf("no agent slot in %v", vals)
	}
	if vals["model"] == nil {
		t.Fatalf("no model slot in %v", vals)
	}
	rawID := regexp.MustCompile(`^[0-9a-f]{8,}$`)
	for key := range vals {
		label, _ := labels[key].(string)
		if strings.TrimSpace(label) == "" || rawID.MatchString(label) {
			t.Errorf("label for %s = %q, want a human label", key, label)
		}
	}
}
