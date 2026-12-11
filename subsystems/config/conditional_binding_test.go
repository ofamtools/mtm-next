package config_test

import (
	"encoding/json"
	"testing"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestConditionalBindingsKeepDistinctConfigIdentities(t *testing.T) {
	cfg := loadConfig(t, t.TempDir())
	for _, condition := range []string{"record.confirmArchive", "!record.confirmArchive"} {
		rule := values.BindingRule{NounKind: "*", Keys: []string{"a"}, IfSetting: condition}
		ref := values.Ref{Kind: "binding", ID: catalog.RuleID(rule)}
		rec, err := cfg.Load(ref)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Field("ifSetting").DisplayText() != condition {
			t.Fatalf("%s lost condition %q", ref, condition)
		}
		if _, err := rec.Set("hint", "archive under "+condition); err != nil {
			t.Fatal(err)
		}
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	for _, condition := range []string{"record.confirmArchive", "!record.confirmArchive"} {
		ref := values.Ref{Kind: "binding", ID: catalog.RuleID(values.BindingRule{NounKind: "*", Keys: []string{"a"}, IfSetting: condition})}
		rec, err := cfg.Load(ref)
		if err != nil {
			t.Fatal(err)
		}
		var roundtrip values.BindingRule
		raw, _ := json.Marshal(rec.Raw())
		if err := json.Unmarshal(raw, &roundtrip); err != nil {
			t.Fatal(err)
		}
		if roundtrip.IfSetting != condition || roundtrip.Hint != "archive under "+condition || catalog.RuleID(roundtrip) != ref.ID {
			t.Fatalf("conditional binding roundtrip: %+v", roundtrip)
		}
	}
}
