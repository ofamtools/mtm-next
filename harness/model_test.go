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
