package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPaneSpawnModelAndPrototypeSeeds(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctrl := &fakePaneControl{}
	proto := subsystems.NewPrototype(store, nil, subsystems.WithPaneControl(ctrl))
	undo, err := store.ActorUndoState(records.DefaultActor)
	if err != nil || len(undo.History) != 0 {
		t.Fatalf("interactive undo contains startup history: %v, %v", undo.History, err)
	}
	history, err := store.ChangeSetsSince(0)
	if err != nil || !slices.ContainsFunc(history, func(change data.ChangeSet) bool {
		return change.Action == data.SeedAction && change.Actor.ID == "mtm.seed"
	}) {
		t.Fatalf("seed audit entry missing: %v, %v", history, err)
	}
	callMCPVerb(t, proto, serving.CallContext{}, "pane.spawn", values.Map{"harness": "omp", "model": "model:omp-deepseek"})
	if len(ctrl.spawned) != 1 || ctrl.spawned[0].Harness != "omp" || ctrl.spawned[0].Model != "model:omp-deepseek" {
		t.Fatalf("pane spawn requests: %#v", ctrl.spawned)
	}
	for _, id := range []string{"omp-glm", "omp-deepseek"} {
		row, err := proto.Records().Load(values.Ref{Kind: "model", ID: id})
		if err != nil || row.Field("harnesses").DisplayText() != "harness:omp" {
			t.Fatalf("seed %q: %v %v", id, row, err)
		}
	}
}
