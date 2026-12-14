package subsystems

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestPromptDeriveMCPAndFetchArguments(t *testing.T) {
	_, p, steps := newPhase2TestHarness(t)
	src, err := p.records.Create("note", values.Map{"title": "Incident", "body": "Details"})
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"data.derive", "record.derive"} {
		out := mustPhase2Step(t, steps, values.CallContext{}, verb, values.Args{"sources": []any{map[string]any{"kind": src.Ref().Kind, "id": src.Ref().ID}}, "targetKind": "prompt", "inline": true})
		rec := out["record"].(map[string]any)
		if rec["kind"] != "prompt" {
			t.Fatal(out)
		}
	}
	args := values.Args{"ref": map[string]any{"kind": src.Ref().Kind, "id": src.Ref().ID}}
	rs := values.NewRunState(values.Screen{}, nil)
	if out := p.stepDataGet(rs, args); out.Err() != nil {
		t.Fatal(out.Err())
	}
	if out := p.stepDataRelated(rs, args); out.Err() != nil {
		t.Fatal(out.Err())
	}
	if out := p.stepDataQuery(rs, values.Args{"kind": src.Ref().Kind}); out.Err() != nil {
		t.Fatal(out.Err())
	}
}
