package subsystems

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/harness"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestModelDiscoveryAllowsOnlyModelMetadata(t *testing.T) {
	home := t.TempDir()
	const secret = "fixture-credential-never-exported"
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(".codex/config.toml", "model = \"shared\"\nmodel_provider = 'example'\n[providers]\napi_key = \""+secret+"\"\nmodel = 'ignored'\n")
	write(".claude/settings.json", `{"model":"shared","env":{"API_KEY":"`+secret+`"}}`)
	write(".gemini/settings.json", `{"model":{"name":"gemini","apiKey":"`+secret+`"},"token":"`+secret+`"}`)
	write(".omp/agent/settings.json", `{"defaultModel":"omp-model","defaultProvider":"example","auth":"`+secret+`"}`)
	write(".config/opencode/opencode.jsonc", `{
      // model configuration
      "model":"openai/shared",
      "provider":{"openai":{"options":{"apiKey":"`+secret+`"},"models":{"shared":{"limit":{"context":200000}}}}},
    }`)
	config := write("harnesses.json", `{"harnesses":{"example":{"command":["example","--model=argument","--token","`+secret+`"],"defaultModel":"defaulted","env":{"API_KEY":"`+secret+`"}}}}`)
	rows := harness.DiscoverModels(home, config)
	if len(rows) != 8 {
		t.Fatalf("got %d models, want 8: %v", len(rows), rows)
	}
	var records []values.Record
	for _, row := range rows {
		encoded, err := json.Marshal(row)
		if err != nil || strings.Contains(string(encoded), secret) {
			t.Fatal("model projection included a credential or failed to serialize")
		}
		fields := values.Map{"name": row.Name, "provider": row.Provider, "harness": row.Harness}
		records = append(records, values.NewRecord(values.Ref{Kind: "model"}, values.Schema{}, fields, nil, nil))
	}
	grouped := (values.SourceConfig{DedupeBy: "name"}).CollapseDuplicates(values.NewRecordSet(records, nil), nil)
	first, _ := grouped.First()
	if first.VariantCount() != 4 || first.Field("variantSources").DisplayText() != "codex, claude, opencode" {
		t.Fatalf("model provenance: %v", first.Raw())
	}
}
