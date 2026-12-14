package subsystems_test

import (
	"reflect"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func editTypedPaletteText(t *testing.T, p *subsystems.Prototype, screen values.Screen, text string) values.Screen {
	t.Helper()
	screen = vimStep(t, p, screen, "e")
	screen = prototypeKey(t, p, screen, "paste", text)
	return vimStep(t, p, screen, "enter")
}

func chooseTypedPaletteRow(t *testing.T, p *subsystems.Prototype, screen values.Screen, field, value string) values.Screen {
	t.Helper()
	region, _ := screen.Top().Page().FocusedRegion()
	_, found := region.Selected()
	if !found {
		t.Fatal("picker did not select a row")
	}
	var options []string
	for range region.Nav().VisibleItems().Len() {
		region, _ = screen.Top().Page().FocusedRegion()
		selected, _ := region.Selected()
		actual := selected.Field(field).DisplayText()
		options = append(options, actual)
		if actual == value {
			return vimStep(t, p, screen, "enter")
		}
		screen = vimStep(t, p, screen, "down")
	}
	t.Fatalf("picker has no row with %s=%q; saw %v in %s", field, value, options, screen.FormatSummary())
	return screen
}

func TestTypedPaletteFormSubmission(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	task := actPickerTask(t, p)
	const verb = "test.typedPalette"
	params := []values.ParamSpec{
		{Name: "flag", Type: "bool", Required: true},
		{Name: "choice", Type: "string", Enum: []string{"first", "second"}, Required: true},
		{Name: "target", Type: "ref", Required: true},
		{Name: "items", Type: "list", Required: true},
		{Name: "meta", Type: "object", Required: true},
		{Name: "count", Type: "int", Required: true},
		{Name: "text", Type: "string", Default: "catalog text"},
		{Name: "value", Type: "any", Required: true},
	}
	writer := p.Catalog().Writer()
	if _, err := writer.RegisterVerb(values.VerbSpec{ID: verb, Params: params, ComposedOf: []values.StepSpec{
		{Verb: "record.set", Args: values.Args{"record": "$args.target", "field": "title", "value": "$args.text"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Bind(values.BindingRule{
		NounKind: "task", Keys: []string{"g", "!"}, Verb: verb, Args: values.Args{"text": "bound text"},
	}); err != nil {
		t.Fatal(err)
	}

	screen := vimStep(t, p, actPickerOrigin(p, task), ":", "/")
	screen = prototypeKey(t, p, screen, "paste", verb)
	screen = vimStep(t, p, screen, "enter", "enter")
	form, _ := screen.Top().Page().FocusedRegion()
	draft, ok := form.Selected()
	if !ok || form.Kind() != values.RegionForm || screen.ActiveRoute().View != "typed_arguments" {
		t.Fatalf("typed argument form did not open: %s", screen.FormatSummary())
	}
	wantKinds := []values.FieldKind{
		values.FieldBool, values.FieldChoice, values.FieldRef, values.FieldList,
		values.FieldObject, values.FieldInt, values.FieldText, values.FieldAny,
	}
	for i, param := range params {
		if got := draft.Field(param.Name).Kind; got != wantKinds[i] {
			t.Errorf("%s field kind %q, want %q", param.Name, got, wantKinds[i])
		}
	}
	if got := draft.Field("text").Value; got != "bound text" {
		t.Fatalf("binding text %v did not override catalog default", got)
	}

	screen = vimStep(t, p, screen, "space", "down", "e")
	screen = chooseTypedPaletteRow(t, p, screen, "value", "second")
	screen = vimStep(t, p, screen, "down", "e")
	screen = chooseTypedPaletteRow(t, p, screen, "type", "task")
	screen = chooseTypedPaletteRow(t, p, screen, "title", task.HumanTitle())
	screen = vimStep(t, p, screen, "l")
	if route := screen.ActiveRoute(); route.View != "show" || route.Ref == nil || *route.Ref != task.Ref() {
		t.Fatalf("open reference did not show the selected target: %s", screen.FormatSummary())
	}
	screen = vimStep(t, p, screen, "esc")
	if screen.ActiveRoute().View != "typed_arguments" {
		t.Fatalf("closing the reference did not return to the draft: %s", screen.FormatSummary())
	}
	screen = vimStep(t, p, screen, "down", "e", "a")
	screen = prototypeKey(t, p, screen, "paste", "first item")
	screen = vimStep(t, p, screen, "enter", "backspace", "down", "e", "a")
	screen = prototypeKey(t, p, screen, "paste", "enabled")
	screen = vimStep(t, p, screen, "enter")
	screen = editTypedPaletteText(t, p, screen, "true")
	screen = vimStep(t, p, screen, "backspace", "down")
	screen = editTypedPaletteText(t, p, screen, "42")
	screen = vimStep(t, p, screen, "down", "down")
	screen = editTypedPaletteText(t, p, screen, "false")

	form, _ = screen.Top().Page().FocusedRegion()
	next, ok := form.Selected()
	if !ok {
		t.Fatalf("form has no draft: %s", screen.FormatSummary())
	}
	want := values.Map{
		"flag": true, "choice": "second", "target": task.Ref(), "items": []any{"first item"},
		"meta": values.Map{"enabled": true}, "count": 42, "text": "bound text", "value": false,
	}
	if !reflect.DeepEqual(next.Raw(), want) {
		t.Fatalf("draft values with types = %#v, want %#v", next.Raw(), want)
	}

	screen = vimStep(t, p, screen, "enter")
	saved, err := p.Records().Load(task.Ref())
	if err != nil || saved.Title() != "bound text" || screen.Top().Z() != 0 {
		t.Fatalf("submit did not invoke the chosen verb: title=%q err=%v %s", saved.Title(), err, screen.FormatSummary())
	}
}

func TestTypedPaletteOptOut(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "palette.typedArgForms"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setting.Set("value", false); err != nil {
		t.Fatal(err)
	}
	task := actPickerTask(t, p)
	screen := vimStep(t, p, actPickerOrigin(p, task), ":", "/")
	screen = prototypeKey(t, p, screen, "paste", "record.set")
	screen = vimStep(t, p, screen, "enter", "enter")
	region, _ := screen.Top().Page().FocusedRegion()
	if _, open := region.Input(); !open || screen.ActiveRoute().View != "arguments" {
		t.Fatalf("opt-out did not open the JSON input: %s", screen.FormatSummary())
	}
	screen = vimStep(t, p, screen, "ctrl+u")
	screen = prototypeKey(t, p, screen, "paste", `{"field":"title","value":"JSON opt-out"}`)
	screen = vimStep(t, p, screen, "enter")
	saved, err := p.Records().Load(task.Ref())
	if err != nil || saved.Title() != "JSON opt-out" || screen.Top().Z() != 0 {
		t.Fatalf("JSON opt-out did not submit: title=%q err=%v %s", saved.Title(), err, screen.FormatSummary())
	}
}

func naturalPalette(t *testing.T, proto *subsystems.Prototype, origin values.Screen, phrase string) values.Screen {
	t.Helper()
	screen := prototypeKey(t, proto, origin, ":", "")
	screen = prototypeKey(t, proto, screen, "/", "")
	return prototypeKey(t, proto, screen, "paste", phrase)
}

func naturalPreview(t *testing.T, screen values.Screen, verb string) values.Record {
	t.Helper()
	items := paletteRegion(t, screen).Nav().VisibleItems()
	choice, ok := items.First()
	if !ok || items.Len() != 1 || choice.Field("verb").DisplayText() != verb {
		t.Fatalf("visible choices = %v; want the resolved %s", items.Items(), verb)
	}
	return choice
}

func TestNaturalCommandsYankLatestAttachment(t *testing.T) {
	t.Parallel()
	proto, clipboard := clipboardPrototype(t)
	clipCreate(t, proto, "attachment", values.Map{"title": "Old file"})
	latest := clipCreate(t, proto, "attachment", values.Map{"title": "Newest file"})
	origin := collectionFixture(t, proto)

	for _, phrase := range []string{"yank last attachment", "copy last attachment"} {
		clipboard.text = ""
		screen := naturalPalette(t, proto, origin, phrase)
		choice := naturalPreview(t, screen, "yank.primary")
		cmd := choice.Raw()["command"].(values.Command)
		ref, ok := cmd.Args.Ref("record")
		if !ok || ref != latest.Ref() || !strings.Contains(choice.Field("description").DisplayText(), latest.Ref().String()) {
			t.Fatalf("preview for %q is %+v, want %s", phrase, choice.Raw(), latest.Ref())
		}
		if clipboard.text != "" {
			t.Fatalf("preview wrote to the clipboard: %q", clipboard.text)
		}

		screen = listKeys(t, proto, screen, "enter", "enter")
		if screen.Top().Z() != 0 || clipboard.text != latest.Ref().String() {
			t.Fatalf("%q left overlay depth %d and clipboard %q", phrase, screen.Top().Z(), clipboard.text)
		}
	}
}

func TestNaturalCommandsFindLink(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	link := clipCreate(t, proto, "context", values.Map{
		"title": "Build notes", "contextKind": "url", "value": "https://example.com/team/weekly-build",
	})
	clipCreate(t, proto, "context", values.Map{
		"title": "Build command", "contextKind": "command", "value": "weekly-build --version",
	})
	origin := collectionFixture(t, proto)
	phrase := "find link with weekly-build"

	screen := naturalPalette(t, proto, origin, phrase)
	choice := naturalPreview(t, screen, "route.open")
	cmd := choice.Raw()["command"].(values.Command)
	if ref, ok := cmd.Args.Ref("ref"); !ok || ref != link.Ref() {
		t.Fatalf("resolved %v, want link %s", cmd.Args, link.Ref())
	}
	screen = listKeys(t, proto, screen, "enter", "enter")
	if ref := screen.ActiveRoute().Ref; ref == nil || *ref != link.Ref() {
		t.Fatalf("following the preview opened %+v, want %s", screen.ActiveRoute(), link.Ref())
	}

	second := clipCreate(t, proto, "context", values.Map{
		"title": "Weekly build artifacts", "contextKind": "url", "value": "https://example.net/weekly-build/artifacts",
	})
	screen = commandCollection(t, proto, origin, "commands.natural", values.Args{"phrase": phrase})
	_, picker := screen.Top().Page().FocusedLeaf()
	items := picker.Nav().Items()
	if screen.Top().Z() != 1 || items.Len() != 2 {
		t.Fatalf("expected a picker for the two links, got %+v, %d rows", screen.ActiveRoute(), items.Len())
	}
	for _, item := range items.Items() {
		if item.Ref() != link.Ref() && item.Ref() != second.Ref() {
			t.Fatalf("picker includes %s", item.Ref())
		}
	}
}

func TestNaturalCommandsPaletteOptOutAndExactVerb(t *testing.T) {
	t.Parallel()
	proto, clipboard := clipboardPrototype(t)
	attachment := clipCreate(t, proto, "attachment", values.Map{"title": "Attached file"})
	origin := collectionFixture(t, proto)
	const phrase = "yank last attachment"

	clipSet(t, proto, "palette.naturalCommands", false)
	screen := naturalPalette(t, proto, origin, phrase)
	if got := paletteRegion(t, screen).Nav().VisibleItems().Len(); got != 0 {
		t.Fatalf("disabled natural phrases produced %d palette rows", got)
	}
	collectionEvent(t, proto, origin, values.CommandEvent{Command: values.Command{
		Verb: "commands.natural", Args: values.Args{"phrase": phrase},
	}})
	if clipboard.text != attachment.Ref().String() {
		t.Fatalf("explicit command wrote %q, want %s", clipboard.text, attachment.Ref())
	}

	clipSet(t, proto, "palette.naturalCommands", true)
	_, err := proto.Catalog().Open().RegisterVerb(values.VerbSpec{
		ID: phrase,
		ComposedOf: []values.StepSpec{{
			Verb: "yank.copy", Args: values.Args{"text": "exact verb"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	screen = naturalPalette(t, proto, origin, phrase)
	naturalPreview(t, screen, phrase)
	listKeys(t, proto, screen, "enter", "enter")
	if clipboard.text != "exact verb" {
		t.Fatalf("exact verb ID lost to the phrase pattern, clipboard = %q", clipboard.text)
	}
}
