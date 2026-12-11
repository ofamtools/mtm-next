package actions

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestReferencesResolveNestedArgsWithoutConsumingPickedReferences(t *testing.T) {
	subject := values.NewRecord(values.Ref{Kind: "task", ID: "target"}, values.Schema{}, values.Map{"title": "Target"}, nil, nil)
	resolver := newRefResolver(values.Map{"$subject": subject})
	args := values.Args{"onPickArgs": values.Map{"subject": "$subject", "value": "$picked.command"}, "items": []any{values.Map{"description": "$subject.title"}}}
	resolved := resolver.ResolveArgs(args)
	picked := resolved["onPickArgs"].(values.Map)
	if got, ok := picked["subject"].(values.Record); !ok || got.Ref() != subject.Ref() {
		t.Fatalf("nested subject = %#v", picked["subject"])
	}
	if picked["value"] != "$picked.command" {
		t.Fatalf("picked reference resolved too early: %#v", picked["value"])
	}
	if resolved["items"].([]any)[0].(values.Map)["description"] != subject.Title() {
		t.Fatal("nested list reference was not resolved")
	}
	if args["onPickArgs"].(values.Map)["subject"] != "$subject" {
		t.Fatal("resolution mutated its template")
	}
}
