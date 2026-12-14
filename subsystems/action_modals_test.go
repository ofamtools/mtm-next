package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

var actionModals = []struct{ key, page string }{
	{";", "act_picker"},
	{":", "palette"},
	{"?", "help"},
}

func TestActionModalsKeysAndHints(t *testing.T) {
	for _, modal := range actionModals {
		t.Run(modal.page, func(t *testing.T) {
			_, p := openPrototypeStore(t)
			origin := actPickerOrigin(p, actPickerTask(t, p))
			screen := vimStep(t, p, origin, modal.key)
			assertRouteLayer(t, screen, modal.page, 1)
			if p.Config().Settings().Bool("picker.hintKeys", true) {
				t.Fatal("picker.hintKeys is on by default")
			}
			assertModalColumns(t, p, screen, "key", "verb", "label", "desc")
			region := collectionRegion(t, screen)
			verbs := p.Catalog().Open()
			for _, group := range region.Nav().Groups() {
				for _, row := range group.Items.Items() {
					verb := row.Field("verb").DisplayText()
					prefix, _, _ := strings.Cut(verb, ".")
					wantGroup := prefix
					if spec, ok := verbs.Verb(verb); ok && modal.page == "act_picker" && spec.Group != "" {
						wantGroup = spec.Group
					}
					if prefix == "" || wantGroup != group.Label || row.Field("label").DisplayText() == "" || row.Field("description").DisplayText() == "" {
						t.Fatalf("group %q has malformed action %q (expected group %q)", group.Label, verb, wantGroup)
					}
				}
			}
			star := actPickerAction(t, region, "record.star")
			if star.Field("keys").DisplayText() != "s" || star.Field("label").DisplayText() != "star" {
				t.Fatalf("record.star keys=%q, label=%q", star.Field("keys").DisplayText(), star.Field("label").DisplayText())
			}
			if unbound := actPickerAction(t, region, "task.archive"); unbound.Field("keys").DisplayText() != "" {
				t.Fatalf("unbound action has keys %q", unbound.Field("keys").DisplayText())
			}
			if _, err := p.Catalog().Writer().RegisterVerb(values.VerbSpec{
				ID: "task.review", ComposedOf: []values.StepSpec{{Verb: "ui.notify", Args: values.Args{"text": "ready"}}},
			}); err != nil {
				t.Fatal(err)
			}
			fresh := vimStep(t, p, origin, modal.key)
			if action := actPickerAction(t, collectionRegion(t, fresh), "task.review"); action.Field("keys").DisplayText() != "" {
				t.Fatal("unbound composed action has a key")
			}

			assertModalControl(t, p, screen, "ctrl+h", "picker.toggleHintKeys")
			assertModalControl(t, p, screen, "ctrl+k", "binding.promptSet")
			toggled := vimStep(t, p, screen, "ctrl+h")
			assertRouteLayer(t, toggled, modal.page, 1)
			assertModalColumns(t, p, toggled, "hint", "key", "verb", "label", "desc")
			hinted := hintRows(toggled)
			hintIndex := slices.IndexFunc(hinted, func(row values.Record) bool { return row.Ref() == star.Ref() })
			if hintIndex < 0 || hinted[hintIndex].Field("keys").DisplayText() != "s" {
				t.Fatal("adding jump hints changed the bound key")
			}
			keys := values.Args(hinted[hintIndex].Raw()).Strings("badgeKeys")
			if len(keys) == 0 {
				t.Fatal("selected action has no jump hint")
			}
			off := vimStep(t, p, toggled, "ctrl+h")
			assertModalColumns(t, p, off, "key", "verb", "label", "desc")
			if p.Config().Settings().Bool("picker.hintKeys", true) {
				t.Fatal("toggling off did not persist")
			}
			for _, key := range []string{keys[0], "1"} {
				for _, binding := range p.Actions().Evaluate(values.KeyEvent{Key: key}, off).Chain().Bindings() {
					if binding.Rule.Verb == "picker.chooseHint" || (binding.Rule.Verb == "ui.commands.choose" && binding.Rule.Args["choice"] != nil) {
						t.Fatalf("%q can jump with hints disabled", key)
					}
				}
			}
			toggled = vimStep(t, p, off, "ctrl+h")
			jumped := vimStep(t, p, toggled, keys...)
			if jumped.Top().Z() != 0 {
				t.Fatal("jump hint did not run the selected action")
			}
		})
	}
}

func TestActionModalActPickerRetainsOriginalListBindings(t *testing.T) {
	_, p := openPrototypeStore(t)
	origin := actPickerOrigin(p, actPickerTask(t, p))
	screen := vimStep(t, p, origin, ";", "h", "j", "j", "l")
	region := collectionRegion(t, screen)
	for verb, want := range map[string]string{"list.top": "g g", "list.bottom": "G", "crossref.pick": "C"} {
		if got := actPickerAction(t, region, verb).Field("keys").DisplayText(); got != want {
			t.Errorf("%s key = %q, want %q", verb, got, want)
		}
	}
}

func TestActionModalThemeControlSurvivesHintToggle(t *testing.T) {
	_, p := openPrototypeStore(t)
	theme := vimStep(t, p, mountPickerOrigin(t, p), "g", "C")
	before := p.Config().Settings().String("focus.color", "")
	assertModalControl(t, p, theme, "f", "theme.cycleFocus")
	theme = vimStep(t, p, theme, "f")
	if got := p.Config().Settings().String("focus.color", ""); got == before {
		t.Fatal("f did not cycle the focus color")
	}
	theme = vimStep(t, p, theme, "ctrl+h")
	assertModalControl(t, p, theme, "f", "theme.cycleFocus")
}

func TestActionModalHintToggleModes(t *testing.T) {
	_, p := openPrototypeStore(t)
	for _, mode := range []string{"act-actions", "act-context", "picker", "choose-command", "open-page", "theme-picker", "help"} {
		t.Run(mode, func(t *testing.T) {
			region := values.NewRegion(values.RegionSpec{
				ID: "list", Kind: values.RegionList, Mode: mode, ViewKey: "picker",
				Nav: values.NewNav("Choices", vimRows("Alpha", "Beta")),
			})
			screen := p.UI().Mount(values.NewPage(values.PageSpec{ID: "test", Regions: []values.Region{region}}))
			assertModalControl(t, p, screen, "ctrl+h", "picker.toggleHintKeys")
			screen = vimStep(t, p, screen, "ctrl+h")
			if !p.Config().Settings().Bool("picker.hintKeys", false) {
				t.Fatalf("%s did not enable picker.hintKeys", mode)
			}
			vimStep(t, p, screen, "ctrl+h")
			if p.Config().Settings().Bool("picker.hintKeys", true) {
				t.Fatalf("%s did not disable picker.hintKeys", mode)
			}
		})
	}
}

func TestActionModalsBindSelectedAction(t *testing.T) {
	for _, modal := range actionModals {
		t.Run(modal.page, func(t *testing.T) {
			dir := t.TempDir()
			p, tasks := openConfiguredPrototype(t, dir)
			origin := actPickerOrigin(p, tasks[0])
			screen := vimStep(t, p, origin, modal.key, "/")
			screen = prototypeKey(t, p, screen, "paste", "task.archive")
			screen = vimStep(t, p, screen, "enter")
			region := collectionRegion(t, screen)
			before := actPickerAction(t, region, "task.archive")
			if before.Field("keys").DisplayText() != "" {
				t.Fatalf("task.archive unexpectedly bound to %q", before.Field("keys").DisplayText())
			}
			screen = vimStep(t, p, screen, "ctrl+k")
			region = collectionRegion(t, screen)
			input, ok := region.Input()
			if !ok || input.Label() != "Bind key for task.archive (space-separated, e.g. g m)" {
				t.Fatalf("bind prompt = %q, open=%t", input.Label(), ok)
			}
			screen = prototypeKey(t, p, screen, "paste", "g Z")
			screen = vimStep(t, p, screen, "enter")
			assertRouteLayer(t, screen, modal.page, 1)
			region = collectionRegion(t, screen)
			selected, ok := region.Selected()
			if !ok || selected.Field("verb").DisplayText() != "task.archive" || selected.Field("keys").DisplayText() != "g Z" ||
				region.Nav().Filter().Query != "task.archive" {
				t.Fatalf("refresh did not retain the selection and filter: %q %q %q", selected.Field("verb").DisplayText(),
					selected.Field("keys").DisplayText(), region.Nav().Filter().Query)
			}
			table := tableNode(t, p, screen, region.ID())
			if !slices.ContainsFunc(collectionTableRows(t, table), func(row collectionTableRow) bool {
				return len(row.Cells) == 4 && row.Cells[0] == "g Z" && row.Cells[1] == "task.archive"
			}) {
				t.Fatal("the saved key is missing from the projected key column")
			}
			reopened, err := config.New(dir)
			if err != nil {
				t.Fatal(err)
			}
			rule := values.BindingRule{NounKind: "task", Keys: []string{"g", "Z"}}
			saved, err := reopened.Load(values.Ref{Kind: "binding", ID: catalog.RuleID(rule)})
			if err != nil || saved.Field("verb").DisplayText() != "task.archive" {
				t.Fatalf("binding was not saved to disk: %v", err)
			}
			origin = vimStep(t, p, screen, "esc", "g", "Z")
			if origin.Top().Z() != 0 {
				t.Fatal("saved chord was not invoked from the original context")
			}
			updated, err := p.Records().Load(tasks[0].Ref())
			if err != nil || updated.Field("archiveStatus").DisplayText() != "archived" {
				t.Fatalf("bound chord did not archive the selected task: %v", err)
			}
		})
	}
}

func assertModalColumns(t *testing.T, p *subsystems.Prototype, screen values.Screen, want ...string) {
	t.Helper()
	region := collectionRegion(t, screen)
	table := tableNode(t, p, screen, region.ID())
	if got, _ := table.props["columns"].([]string); !slices.Equal(got, want) {
		t.Fatalf("%s columns = %v, want %v", screen.ActiveRoute().View, got, want)
	}
}

func assertModalControl(t *testing.T, p *subsystems.Prototype, screen values.Screen, key, wantVerb string) {
	t.Helper()
	eval := p.Actions().Evaluate(values.KeyEvent{Key: key}, screen)
	cmd, ok := eval.Command()
	if !ok || cmd.Verb != wantVerb {
		t.Fatalf("%s dispatched %q, want %q", key, cmd.Verb, wantVerb)
	}
	for _, rule := range eval.Shadowed() {
		if slices.Equal(rule.Keys, []string{key}) {
			t.Errorf("%s shadows %s", key, rule.Rule.Verb)
		}
	}
}
