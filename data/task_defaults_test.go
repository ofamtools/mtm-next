package data

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestTaskDefaultsIndependentInheritanceAndCycle(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	actor := core.Actor{Kind: "user", ID: "owner"}
	makeRecord := func(kind string, fields map[string]any) Record {
		t.Helper()
		rec, _, err := s.Create(CreateInput{Kind: kind, Fields: fields}, actor)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	profile := makeRecord(KindAgentProfile, map[string]any{
		"name": "Review", "model": core.Ref{Kind: "model", ID: "review-model"},
	})
	root := makeRecord(KindTask, map[string]any{
		"title": "Root", "defaultDir": "/root", "defaultAgentProfile": profile.Ref(), "defaultHarness": "root-harness",
	})
	parent := makeRecord(KindTask, map[string]any{"title": "Parent", "parent": root.Ref(), "defaultHarness": "parent-harness"})
	child := makeRecord(KindTask, map[string]any{"title": "Child", "parent": parent.Ref(), "defaultDir": "/child"})
	if _, _, err := s.Patch(PatchInput{Ref: root.Ref(), Fields: map[string]any{"parent": child.Ref()}}, actor); err != nil {
		t.Fatal(err)
	}
	got, err := s.ResolveTaskDefaults(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := TaskDefaults{
		DefaultDir: "/child", DirSource: child.Ref(), AgentProfile: profile.Ref(), ProfileSource: root.Ref(),
		Harness: "parent-harness", Model: "review-model",
	}
	if got != want {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}

	override := makeRecord(KindAgentProfile, map[string]any{
		"name": "Implement", "harness": core.Ref{Kind: "harness", ID: "override"},
	})
	got, err = s.ResolveTaskDefaultsWithProfile(child.ID, override.Ref())
	if err != nil {
		t.Fatal(err)
	}
	want.AgentProfile, want.ProfileSource = override.Ref(), core.Ref{}
	want.Harness, want.Model = "override", ""
	if got != want {
		t.Fatalf("overridden defaults = %+v, want %+v", got, want)
	}
}
