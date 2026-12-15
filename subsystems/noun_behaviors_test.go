package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestNounBehaviorOpenPrimaryPrecedence(t *testing.T) {
	_, p := openPrototypeStore(t)
	rec := mustCreate(t, p.Records(), "task", values.Map{"title": "Behavior subject"})
	createRoute := func(path, target, view string, priority int) values.Record {
		t.Helper()
		route, err := p.Config().Create("route", values.Map{
			"path": path, "subjectRef": target, "behaviorSlot": "open",
			"pageTemplate": view, "priority": priority,
		})
		if err != nil {
			t.Fatal(err)
		}
		return route
	}

	setBehavior := func(route values.Record, enabled bool) {
		t.Helper()
		if _, err := route.Set("enabled", enabled); err != nil {
			t.Fatal(err)
		}
	}
	assertOpen := func(view string) {
		t.Helper()
		screen := commandCollection(t, p, openRecordIndex(t, p, "task"), "record.openPrimary",
			values.Args{"subject": rec})
		if active := screen.ActiveRoute(); active.View != view || active.Ref == nil || *active.Ref != rec.Ref() {
			t.Fatalf("active route = %#v, want %s:%s", active, view, rec.Ref())
		}
	}

	createRoute("fixture.open.universal", "noun:*", "show", -100)
	assertOpen("show")
	noun := createRoute("fixture.open.noun", "noun:task", "edit", 20)
	assertOpen("edit")
	instance := createRoute("fixture.open.instance", rec.Ref().String(), "show", 500)
	assertOpen("show")
	setBehavior(instance, false)
	assertOpen("edit")
	setBehavior(instance, true)
	setSetting(t, p, "routes.instanceOverrides", false)
	assertOpen("edit")
	setSetting(t, p, "routes.instanceOverrides", true)
	assertOpen("show")
	setBehavior(instance, false)
	setBehavior(noun, false)
	assertOpen("show")
}

func TestNounBehaviorReportsFallbackAndBothOverrideLevels(t *testing.T) {
	_, p := openPrototypeStore(t)
	rec := mustCreate(t, p.Records(), "task", values.Map{"title": "Behavior subject"})
	cfg := p.Config()
	assertSlot := func(origin string, chosen values.Ref, disabled values.Ref) {
		t.Helper()
		rows, err := cfg.Behaviors(rec.Ref(), rec, false, cfg.Settings())
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Slot != "preview" {
				continue
			}
			if row.Origin != origin || row.Effective.Ref() != chosen || row.Disabled.Ref() != disabled ||
				row.Default.Field("pageTemplate").DisplayText() != "show" {
				t.Fatalf("preview resolution = %#v", row)
			}
			return
		}
		t.Fatal("preview slot missing")
	}

	universal := values.Ref{Kind: "route", ID: "behavior.default.preview"}
	assertSlot("inherited", universal, values.Ref{})
	noun, err := cfg.Create("route", values.Map{"subjectKind": "task", "name": "preview", "pageTemplate": "edit"})
	if err != nil {
		t.Fatal(err)
	}
	assertSlot("noun-override", noun.Ref(), values.Ref{})
	instance, err := cfg.Create("route", values.Map{"subjectRef": rec.Ref().String(), "name": "preview", "pageTemplate": "show"})
	if err != nil {
		t.Fatal(err)
	}
	assertSlot("instance-override", instance.Ref(), values.Ref{})
	if _, err := instance.Set("enabled", false); err != nil {
		t.Fatal(err)
	}
	assertSlot("disabled", noun.Ref(), instance.Ref())
	page, err := p.UI().Open(values.Route{View: "noun_explorer", Params: values.Map{
		"schema": false, "scope": "behaviors", "subjectRef": rec.Ref().String(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	view := explorerRegion(t, p.UI().Mount(page), "connections")
	if !slices.ContainsFunc(view.Nav().Items().Items(), func(row values.Record) bool {
		return row.Field("slot").DisplayText() == "preview" &&
			row.Field("diffFromDefault").DisplayText() == "was show; now edit" &&
			row.Field("targetRef").DisplayText() == instance.Ref().String()
	}) {
		t.Fatal("Explorer omitted the effective fallback diff or its disabled override")
	}
}

func TestBindingEnabledTogglePreservesRule(t *testing.T) {
	_, p := openPrototypeStore(t)
	rule := values.BindingRule{NounKind: "task", Mode: "noun-behavior-test", Keys: []string{"F12"}, Verb: "record.inspect"}
	record, err := p.Config().Create("binding", values.Map{
		"nounKind": rule.NounKind, "mode": rule.Mode, "keys": rule.Keys, "verb": rule.Verb,
	})
	if err != nil {
		t.Fatal(err)
	}
	if enabled, present := record.Field("enabled").AsBool(); !enabled || !present {
		t.Fatalf("new binding enabled = %v, present = %v", enabled, present)
	}
	screen := openRecordIndex(t, p, "task")
	active := func() bool {
		profile := p.Catalog().Reader().Open().Noun("task")
		return slices.ContainsFunc(profile.BindingRules(), func(candidate values.BindingRule) bool {
			return catalog.RuleID(candidate) == catalog.RuleID(rule)
		})
	}
	if !active() {
		t.Fatal("fixture binding absent")
	}
	screen = commandCollection(t, p, screen, "nounExplorer.toggleBehavior", values.Args{"ref": record.Ref()})
	if active() {
		t.Fatal("disabled binding remained active")
	}
	saved, err := p.Config().Load(record.Ref())
	if err != nil || saved.Field("verb").DisplayText() != rule.Verb {
		t.Fatalf("disabled binding lost its verb: %v, %v", saved.Raw(), err)
	}
	commandCollection(t, p, screen, "nounExplorer.toggleBehavior", values.Args{"ref": record.Ref()})
	if !active() {
		t.Fatal("binding did not return on re-enable")
	}
}
