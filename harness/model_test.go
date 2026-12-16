package harness_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/harness"
)

func TestConfiguredDefaultAndModelArgv(t *testing.T) {
	cfg, err := harness.ParseConfig([]byte(`{"harnesses":{"omp":{"defaultModel":"model:omp-glm","command":["omp","-m","old","--","-literal"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := harness.ResolveEntry("omp", cfg)
	if !ok || entry.DefaultModel != "model:omp-glm" {
		t.Fatalf("OMP default: %+v", entry)
	}
	model, err := entry.ResolveModel("", func(ref string) (string, error) {
		if ref != "model:omp-glm" {
			t.Fatalf("default lookup: %q", ref)
		}
		return "vendor/glm", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := entry.WithModel(model).Command
	if want := []string{"omp", "--model", "vendor/glm", "--", "-literal"}; !slices.Equal(got, want) {
		t.Fatalf("command = %q, want %q", got, want)
	}
	if entry.Command[1] != "-m" {
		t.Fatalf("original command changed: %q", entry.Command)
	}
}

func TestInsertModelInCustomHarnessCommand(t *testing.T) {
	entry, _ := harness.ResolveEntry("omp", harness.FileConfig{})
	for _, tc := range []struct{ cmd, want string }{
		{"omp", "omp --model 'vendor model'"},
		{"'/tmp/with spaces/omp' -- -p", "'/tmp/with spaces/omp' --model 'vendor model' -- -p"},
		{"omp '--model=existing'", "omp '--model=existing'"},
		{"omp -m existing", "omp -m existing"},
		{"echo 'omp --model=supplied'; omp", "echo 'omp --model=supplied'; omp"},
	} {
		if got := entry.InsertModelInCommand(tc.cmd, "vendor model"); got != tc.want {
			t.Errorf("model command for %q = %q, want %q", tc.cmd, got, tc.want)
		}
	}
}

func TestModelListParsersKeepExactSelectors(t *testing.T) {
	selectors := func(models []harness.ModelDefinition) []string {
		out := []string{}
		for _, m := range models {
			out = append(out, m.Provider+"|"+m.Name+"|"+m.CLIModel+"|"+m.Harness)
		}
		return out
	}
	check := func(name string, got []harness.ModelDefinition, want ...string) {
		t.Helper()
		if lines := selectors(got); !slices.Equal(lines, want) {
			t.Errorf("%s = %q, want %q", name, lines, want)
		}
	}
	check("opencode", harness.ParseOpenCodeModels("Available models:\n\nopenai/gpt-x\nlmstudio/qwen/qwen3\nsee https://example.invalid/x\nhttps://example.invalid/y\n"),
		"openai|gpt-x|openai/gpt-x|opencode", "lmstudio|qwen/qwen3|lmstudio/qwen/qwen3|opencode")

	gateway := harness.ParseOpenAIModelsJSON([]byte(`{"data":[{"id":"cc/opus","context_length":200000},{"id":" "}]}`), "gateway", "omp", "gateway list", "http://localhost")
	check("gateway", gateway, "gateway|cc/opus|cc/opus|omp")
	if gateway[0].ContextLimit != 200000 || gateway[0].Source != "gateway list" || gateway[0].DefinedIn != "http://localhost" {
		t.Errorf("gateway metadata: %+v", gateway[0])
	}

	rows := `[{"id":"model/omp:nvidia/kimi","data":{"cliSlug":"nvidia/kimi","slug":"kimi","name":"Kimi","provider":"nvidia","harness":"omp"}},
		{"id":"flat","harness":"agy","provider":"unresolved","access":"no configured credentials reported"}]`
	for _, raw := range []string{rows, `{"models":` + rows + `}`} {
		models := harness.ParseOAIModelsJSON([]byte(raw))
		check("o-ai", models, "nvidia|kimi|nvidia/kimi|omp", "|flat|flat|agy")
		if !models[0].Available() || models[1].Available() {
			t.Errorf("availability: %+v", models)
		}
	}
	if harness.ParseOAIModelsJSON([]byte("warning: x")) != nil || harness.ParseOpenAIModelsJSON([]byte("x"), "", "", "", "") != nil {
		t.Error("unreadable output produced models")
	}
}

func TestDedupeModelsMergesOneSelector(t *testing.T) {
	got := harness.DedupeModels([]harness.ModelDefinition{
		{Name: "gpt-x", CLIModel: "gpt-x", Harness: "codex"},
		{Name: "gpt-x", CLIModel: "openai/gpt-x", Provider: "openai", Harness: "opencode"},
		{Name: "GPT-X", CLIModel: "GPT-X", Provider: "openai", Family: "gpt", Harness: "codex-sol", ContextLimit: 400000, Aliases: []string{"x"}},
		{Name: "gpt-x", Provider: "openai", Harness: "omp"},
	})
	if len(got) != 2 {
		t.Fatalf("got %d models, want 2: %+v", len(got), got)
	}
	bare, qualified := got[0], got[1]
	if bare.Provider != "openai" || bare.Family != "gpt" || bare.ContextLimit != 400000 || !slices.Equal(bare.Aliases, []string{"x"}) ||
		!slices.Equal(bare.HarnessIDs(), []string{"codex", "codex-sol"}) {
		t.Errorf("merged model lost metadata: %+v", bare)
	}
	if qualified.Selector() != "openai/gpt-x" || !slices.Equal(qualified.HarnessIDs(), []string{"opencode", "omp"}) {
		t.Errorf("qualified model: %+v", qualified)
	}
}

func TestDiscoverModelsReadsQualifiedSelectors(t *testing.T) {
	home := t.TempDir()
	writeFiles(t, home, map[string]string{
		".codex/config.toml":           "model = \"gpt-x\"\nmodel_provider = \"corp\"\n",
		".omp/agent/settings.json":     `{"defaultModel":"glm","defaultProvider":"zai"}`,
		".pi/agent/models.json":        `{"providers":{"ollama":{"apiKey":"secret","models":[{"id":"qwen3","contextWindow":32000}]}}}`,
		".config/claude/settings.json": `{"model":"opus"}`,
	})
	got := []string{}
	for _, m := range harness.DiscoverModels(home, "") {
		got = append(got, m.Harness+" "+m.CLIModel)
	}
	if want := []string{"codex gpt-x", "claude opus", "omp zai/glm", "pi ollama/qwen3"}; !slices.Equal(got, want) {
		t.Fatalf("selectors = %q, want %q", got, want)
	}
}
