package subsystems_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

type userPageSlide struct {
	Slug   string       `json:"slug"`
	Title  string       `json:"title"`
	Blocks []values.Map `json:"blocks"`
}

func userPageSlides(t *testing.T, p *subsystems.Prototype, ref values.Ref) []userPageSlide {
	t.Helper()
	record := mustLoadRecord(t, p, ref)
	field := record.Field("subPages")
	if field.Kind != values.FieldList {
		t.Fatalf("%s subPages property kind = %q, want list", ref, field.Kind)
	}
	data, err := json.Marshal(field.Value)
	if err != nil {
		t.Fatal(err)
	}
	var slides []userPageSlide
	if err := json.Unmarshal(data, &slides); err != nil {
		t.Fatal(err)
	}
	return slides
}

func userPageFixture(t *testing.T, p *subsystems.Prototype, kind, title string) (values.Screen, values.Ref) {
	t.Helper()
	screen := commandCollection(t, p, mountPickerOrigin(t, p), "userpage.create", values.Args{"kind": kind, "title": title})
	route := screen.ActiveRoute()
	if route.Ref == nil || route.Ref.Kind != kind || screen.Top().Z() != 0 {
		t.Fatalf("creating %s opened %s", kind, screen.FormatSummary())
	}
	if record := mustLoadRecord(t, p, *route.Ref); record.Title() != title {
		t.Fatalf("created title = %q, want %q", record.Title(), title)
	}
	return screen, *route.Ref
}

func userPagePickRow(t *testing.T, p *subsystems.Prototype, screen values.Screen, id string) values.Screen {
	t.Helper()
	assertViewLayer(t, screen, "modal.picker", 1)
	nav := collectionRegion(t, screen).Nav()
	rows := nav.VisibleItems().Items()
	index := slices.IndexFunc(rows, func(row values.Record) bool { return row.Ref().ID == id })
	if index < 0 {
		t.Fatalf("%q absent from picker rows %v", id, rows)
	}
	cursor := nav.Window().Cursor
	for cursor < index {
		screen = listKeys(t, p, screen, "down")
		cursor++
	}
	for cursor > index {
		screen = listKeys(t, p, screen, "up")
		cursor--
	}
	if row, ok := collectionRegion(t, screen).Selected(); !ok || row.Ref().ID != id {
		t.Fatalf("picker selected %s instead of %q", row.Ref(), id)
	}
	return listKeys(t, p, screen, "enter")
}

func TestUserPagesComposeEditAndReorderBlocks(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Live widget task"})
	screen, ref := userPageFixture(t, p, "ui.page", "Field notes")
	screen = commandCollection(t, p, screen, "userpage.addBlock", values.Args{
		"type": "heading", "text": "Opening remarks",
	})

	picker := listKeys(t, p, screen, "/")
	assertViewLayer(t, picker, "modal.picker", 1)
	var choices []string
	for _, row := range collectionRegion(t, picker).Nav().VisibleItems().Items() {
		choices = append(choices, row.Ref().ID)
	}
	for _, want := range []string{
		"paragraph", "heading", "list", "checklist", "code",
		"callout", "card", "record-list", "table", "metrics", "divider", "link-card",
	} {
		if !slices.Contains(choices, want) {
			t.Errorf("block picker missing %q from %v", want, choices)
		}
	}
	screen = userPagePickRow(t, p, picker, "callout")
	if screen.Top().Z() != 0 {
		t.Fatalf("block picker stayed open after insertion: %s", screen.FormatSummary())
	}
	screen = commandCollection(t, p, screen, "userpage.editBlock", values.Args{"index": 1, "text": "Editable callout"})
	screen = commandCollection(t, p, screen, "userpage.addBlock", values.Args{
		"type": "record-list", "params": values.Map{"query": values.Map{"kind": "task"}},
	})
	assertPrototypeFrameText(t, p, screen, []string{"Opening remarks", "Editable callout", "Live widget task"}, nil)

	screen = commandCollection(t, p, screen, "userpage.moveBlock", values.Args{"index": 1, "to": 0})
	slides := userPageSlides(t, p, ref)
	if len(slides) != 1 || len(slides[0].Blocks) != 3 {
		t.Fatalf("stored slides = %+v, want one slide with three blocks", slides)
	}
	record := mustLoadRecord(t, p, ref)
	reopened := openRichArtifact(t, p, record, "ui_page")
	frame := agentPageText(t, p, reopened)
	callout, heading := strings.Index(frame, "Editable callout"), strings.Index(frame, "Opening remarks")
	if callout < 0 || heading < callout {
		t.Fatalf("reopened page did not preserve block order:\n%s", frame)
	}
	mustSet(t, task, "title", "Renamed widget task")
	reopened, _ = collectionEvent(t, p, reopened, values.LayoutEvent{})
	assertPrototypeFrameText(t, p, reopened, []string{"Renamed widget task"}, []string{"Live widget task"})

	show := listKeys(t, p, reopened, "S")
	assertViewLayer(t, show, "show", 0)
	show = detailsField(t, p, show, "subPages")
	show = listKeys(t, p, show, "enter")
	if got := collectionRegion(t, show).ContainerKind(); got != "list" {
		t.Fatalf("Show could not enter subPages list: %q", got)
	}
	edit := mountRegionRoute(t, p, record.Route("edit"))
	subPagesField := slices.IndexFunc(record.Fields(), func(field values.Field) bool { return field.Name == "subPages" })
	if subPagesField < 0 {
		t.Fatal("Edit form has no subPages property")
	}
	for range subPagesField {
		edit = listKeys(t, p, edit, "down")
	}
	edit = listKeys(t, p, edit, "l", "l")
	region := collectionRegion(t, edit)
	section, ok := region.ActiveDetailRecord()
	if !ok || region.ContainerKind() != "object" || region.ContainerDepth() != 2 {
		t.Fatalf("Edit could not enter the first sub-page: %v", region.ContainerTrail())
	}
	titleField := slices.IndexFunc(section.Fields(), func(field values.Field) bool { return field.Name == "title" })
	if titleField < 0 {
		t.Fatal("sub-page object has no title property")
	}
	for range titleField {
		edit = listKeys(t, p, edit, "down")
	}
	edit = detailsKey(t, p, edit, "e", "")
	if input, ok := collectionRegion(t, edit).Input(); !ok || input.Value() != slides[0].Title {
		t.Fatalf("nested title editor opened with %q, want %q", input.Value(), slides[0].Title)
	}
	edit = listKeys(t, p, edit, "ctrl+u")
	const editedTitle = "Field notes revised in Edit"
	edit = detailsKey(t, p, edit, "paste", editedTitle)
	detailsKey(t, p, edit, "enter", "")
	if saved := userPageSlides(t, p, ref); len(saved) != 1 || saved[0].Title != editedTitle || len(saved[0].Blocks) != 3 {
		t.Fatalf("nested edit did not persist the new title and preserve the blocks: %+v", saved)
	}

	reopened = openRichArtifact(t, p, mustLoadRecord(t, p, ref), "ui_page")
	reopened = commandCollection(t, p, reopened, "userpage.deleteBlock", values.Args{"index": 0})
	assertPrototypeFrameText(t, p, reopened, []string{"Opening remarks", "Renamed widget task"}, []string{"Editable callout"})
}

func TestUserPagesPresentAndFollowNamedSlides(t *testing.T) {
	_, p := openPrototypeStore(t)
	screen, ref := userPageFixture(t, p, "document", "Project briefing")
	screen = commandCollection(t, p, screen, "userpage.addBlock", values.Args{
		"type": "paragraph", "text": "Start here. [[Architecture overview]]",
	})
	screen = commandCollection(t, p, screen, "userpage.addSubPage", values.Args{
		"slug": "architecture", "title": "Architecture overview",
	})
	screen = commandCollection(t, p, screen, "userpage.addBlock", values.Args{
		"type": "paragraph", "text": "System diagram. [Open delivery](#delivery)",
	})
	screen = commandCollection(t, p, screen, "userpage.addSubPage", values.Args{
		"slug": "delivery", "title": "Delivery plan",
	})
	screen = commandCollection(t, p, screen, "userpage.addBlock", values.Args{
		"type": "paragraph", "text": "Delivery milestones",
	})
	slides := userPageSlides(t, p, ref)
	var slugs, titles []string
	for _, slide := range slides {
		slugs, titles = append(slugs, slide.Slug), append(titles, slide.Title)
		if len(slide.Blocks) != 1 {
			t.Errorf("slide %q has %d blocks, want 1", slide.Slug, len(slide.Blocks))
		}
	}
	if !slices.Equal(slugs, []string{"main", "architecture", "delivery"}) ||
		!slices.Equal(titles, []string{"Project briefing", "Architecture overview", "Delivery plan"}) {
		t.Fatalf("stored slides = %v with titles %v", slugs, titles)
	}

	screen = commandCollection(t, p, screen, "userpage.gotoSubPage", values.Args{"name": "Architecture overview"})
	screen = commandCollection(t, p, screen, "userpage.togglePresentationMode", nil)
	assertPrototypeFrameText(t, p, screen, []string{"Slide 2/3 · Architecture overview", "System diagram"}, []string{"Start here", "Delivery milestones"})
	screen = listKeys(t, p, screen, "alt+right")
	assertPrototypeFrameText(t, p, screen, []string{"Slide 3/3 · Delivery plan", "Delivery milestones"}, []string{"System diagram"})
	screen = listKeys(t, p, screen, "alt+left")
	assertPrototypeFrameText(t, p, screen, []string{"Slide 2/3 · Architecture overview"}, nil)
	screen = commandCollection(t, p, screen, "userpage.togglePresentationMode", nil)
	assertPrototypeFrameText(t, p, screen, []string{"System diagram"}, []string{"Slide 2/3"})

	picker := commandCollection(t, p, screen, "userpage.pickSubPage", nil)
	assertViewLayer(t, picker, "modal.picker", 1)
	assertTitles(t, collectionRegion(t, picker).Nav(), "Project briefing", "Architecture overview", "Delivery plan")
	screen = userPagePickRow(t, p, picker, "main")
	assertPrototypeFrameText(t, p, screen, []string{"Start here"}, []string{"System diagram"})
	screen = userPageFollowFirstLink(t, p, screen)
	assertPrototypeFrameText(t, p, screen, []string{"System diagram"}, []string{"Start here"})
	screen = userPageFollowFirstLink(t, p, screen)
	assertPrototypeFrameText(t, p, screen, []string{"Delivery milestones"}, nil)
	screen = commandCollection(t, p, screen, "userpage.gotoSubPage", values.Args{"name": "architecture"})
	assertPrototypeFrameText(t, p, screen, []string{"System diagram"}, []string{"Delivery milestones"})
	if route := screen.ActiveRoute(); route.Ref == nil || *route.Ref != ref {
		t.Fatalf("following sub-page links changed the document: %s", screen.FormatSummary())
	}
}

func userPageFollowFirstLink(t *testing.T, p *subsystems.Prototype, screen values.Screen) values.Screen {
	t.Helper()
	picker := listKeys(t, p, screen, "g", "Z")
	screen = userPagePickRow(t, p, picker, "links")
	region := collectionRegion(t, screen)
	if target, ok := region.ActiveScopeTarget(); !ok || !target.Followable() {
		t.Fatalf("no followable link in %s scope: %+v", region.ScopeID(), target)
	}
	return detailsKey(t, p, screen, "enter", "")
}

func TestUserPagesPresentationOptOut(t *testing.T) {
	_, p := openPrototypeStore(t)
	setting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "pages.presentationMode"})
	if enabled, ok := setting.Field("value").AsBool(); !ok || !enabled {
		t.Fatal("presentation navigation is not enabled by default")
	}
	screen, ref := userPageFixture(t, p, "ui.page", "Opt-out page")
	screen = commandCollection(t, p, screen, "userpage.addBlock", values.Args{
		"type": "paragraph", "text": "Available prose. [Other section](#other)",
	})
	screen = commandCollection(t, p, screen, "userpage.addSubPage", values.Args{"slug": "other", "title": "Other section"})
	screen = commandCollection(t, p, screen, "userpage.addBlock", values.Args{"type": "paragraph", "text": "Offscreen prose"})
	screen = commandCollection(t, p, screen, "userpage.togglePresentationMode", nil)
	assertPrototypeFrameText(t, p, screen, []string{"Slide 2/2 · Other section", "Offscreen prose"}, nil)
	screen = listKeys(t, p, screen, "alt+left")
	assertPrototypeFrameText(t, p, screen, []string{"Slide 1/2 · Opt-out page", "Available prose"}, nil)

	setSetting(t, p, "pages.presentationMode", false)
	screen, _ = collectionEvent(t, p, screen, values.LayoutEvent{})
	screen = listKeys(t, p, screen, "alt+right")
	assertPrototypeFrameText(t, p, screen, []string{"Available prose"}, []string{"Slide 1/2", "Slide 2/2", "Offscreen prose"})

	record := mustLoadRecord(t, p, ref)
	screen = openRichArtifact(t, p, record, "ui_page")
	for _, command := range []values.Command{
		{Verb: "userpage.togglePresentationMode"},
		{Verb: "userpage.nextSlide"},
		{Verb: "userpage.pickSubPage"},
		{Verb: "userpage.gotoSubPage", Args: values.Args{"name": "other"}},
	} {
		screen = commandCollection(t, p, screen, command.Verb, command.Args)
		assertViewLayer(t, screen, "ui_page", 0)
		assertPrototypeFrameText(t, p, screen, []string{"Available prose"}, []string{"Slide 1/2", "Offscreen prose"})
	}
	region := collectionRegion(t, screen)
	if slices.ContainsFunc(region.ScopeTargets("links"), func(target values.ScopeTarget) bool { return target.Followable() }) {
		t.Fatal("disabled presentation still exposes a followable named sub-page link")
	}
	screen = listKeys(t, p, screen, "alt+right")
	screen = commandCollection(t, p, screen, "userpage.editBlock", values.Args{"index": 0, "text": "Edited while disabled"})
	assertPrototypeFrameText(t, p, screen, []string{"Edited while disabled"}, []string{"Offscreen prose"})
	if got := userPageSlides(t, p, ref); len(got) != 2 {
		t.Fatalf("disabling navigation lost stored sub-pages: %+v", got)
	}
}
