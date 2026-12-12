package subsystems_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPreviewBindingUsesLiveEvaluatorWithoutExecuting(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	list, err := p.Checklists().Create(checklists.ChecklistSpec{Title: "Preview", Items: []checklists.ItemSpec{{Title: "Do this"}}})
	if err != nil {
		t.Fatal(err)
	}
	root := list.Ref()
	page, err := p.UI().Open(values.Route{View: "checklist_items", Ref: &root})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	live := func() values.BindingRule {
		e := p.Actions().Evaluate(values.KeyEvent{Key: "x"}, screen)
		if !e.Ready() || e.Trace().Winner == nil {
			t.Fatal("expected live x binding")
		}
		return e.Trace().Winner.Rule
	}
	rule := live()
	original := mustLoad(t, p.Config(), values.Ref{Kind: "binding", ID: catalog.RuleID(rule)})
	fields := original.Raw()
	fields["keys"], fields["awaitChar"] = []string{"ctrl+f12", "q"}, true
	edited := values.NewRecord(original.Ref(), original.Schema(), fields, nil, nil)
	preview := func(keys ...string) (values.BindingRule, bool) {
		return p.PreviewBinding(screen, []values.Record{original}, []values.Record{edited}, keys)
	}
	if got, ok := preview("x"); ok && got.Verb == rule.Verb {
		t.Fatal("preview retained prior key")
	}
	for _, keys := range [][]string{{"ctrl+f12", "q"}, {"ctrl+f12", "q", "c"}} {
		got, ok := preview(keys...)
		if !ok || !got.AwaitChar || got.Verb != "checklist.toggleItem" || got.Args["item"] != "$subject" {
			t.Fatalf("preview %v: %+v", keys, got)
		}
	}
	unchanged, err := p.Checklists().Open(root)
	if err != nil || unchanged.Items()[0].IsChecked() || live().Verb != rule.Verb || !screen.Chord().Idle() {
		t.Fatal("preview mutated live state")
	}
}
