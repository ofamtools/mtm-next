package config_test

import (
	"encoding/json"
	"testing"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestAwaitCharBindingRecordRoundTrip(t *testing.T) {
	cfg := loadConfig(t, t.TempDir())
	rule := values.BindingRule{NounKind: "list", Mode: "browse", Keys: []string{"t"}}
	ref := values.Ref{Kind: "binding", ID: catalog.RuleID(rule)}
	record, err := cfg.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if record.Raw()["awaitChar"] != true {
		t.Fatalf("built-in awaitChar=%v", record.Raw()["awaitChar"])
	}
	declared := false
	for _, field := range record.Fields() {
		if field.Name == "awaitChar" {
			declared = true
		}
	}
	if !declared {
		t.Fatal("awaitChar is absent from ordinary binding properties")
	}
	for _, want := range []bool{false, true} {
		if _, err := record.Set("awaitChar", want); err != nil {
			t.Fatal(err)
		}
		if err := cfg.Reload(); err != nil {
			t.Fatal(err)
		}
		record, err = cfg.Load(ref)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(record.Raw())
		if err != nil {
			t.Fatal(err)
		}
		var decoded values.BindingRule
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.AwaitChar != want {
			t.Fatalf("roundtrip awaitChar=%v want %v", decoded.AwaitChar, want)
		}
		if catalog.RuleID(decoded) != ref.ID {
			t.Fatal("awaitChar changed binding identity")
		}
	}
}

func TestBindingDisplayTitleKeepsCatalogID(t *testing.T) {
	cfg := loadConfig(t, t.TempDir())
	for _, tc := range []struct {
		rule values.BindingRule
		want string
	}{
		{values.BindingRule{NounKind: "list", Mode: "browse", Keys: []string{"C"}}, "list · browse · C"},
		{values.BindingRule{NounKind: "text", Mode: "insert", Class: "printable"}, "text · insert · printable"},
	} {
		ref := values.Ref{Kind: "binding", ID: catalog.RuleID(tc.rule)}
		rec, err := cfg.Load(ref)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Title() != tc.want || rec.Ref() != ref || rec.Field("id").DisplayText() != ref.ID {
			t.Fatalf("binding title/identity = %q/%s (%s), want %q/%s", rec.Title(), rec.Ref(), rec.Field("id").DisplayText(), tc.want, ref)
		}
		saved, err := rec.Set("mode", "extension-mode")
		if err != nil {
			t.Fatal(err)
		}
		if saved.Record().Ref() != ref || saved.Record().Title() == tc.want {
			t.Fatalf("editing the binding did not update its title with the original config ID: %s (%s)", saved.Record().Title(), saved.Record().Ref())
		}
	}
}
