package ui

import (
	"encoding/json"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// classicPackIDs are the classic matomeru pages and modals the pack ships,
// one subsystems/ui/pages/<id>.json each. classic_pages (the explorer over
// them) is a page of its own and is not part of the pack.
var classicPackIDs = []string{
	"classic_about", "classic_action_log", "classic_answer_modal", "classic_arguments",
	"classic_capture_agent_picker", "classic_captures", "classic_clean_slate_picker", "classic_cmdline",
	"classic_code_viewer", "classic_column_picker", "classic_composer", "classic_confirm_quit",
	"classic_context_actions", "classic_context_index", "classic_dispatch_target", "classic_explorer",
	"classic_extensions", "classic_fd_search", "classic_features", "classic_field_edit", "classic_files",
	"classic_focus", "classic_git_hub", "classic_global_search", "classic_help", "classic_hint_action_picker",
	"classic_ideas", "classic_insert_picker", "classic_inspect", "classic_jobs", "classic_note_deck",
	"classic_noun_archived", "classic_noun_index", "classic_outline", "classic_outline_modal",
	"classic_page_picker", "classic_panes", "classic_preset_picker", "classic_project_home",
	"classic_project_pin_picker", "classic_project_section_picker", "classic_projects", "classic_property_add",
	"classic_queue", "classic_queue_agent_editor", "classic_queue_picker", "classic_queue_preset_picker",
	"classic_reader", "classic_recents", "classic_record_modal", "classic_ref_picker", "classic_refiner_review",
	"classic_registers", "classic_reminders", "classic_rich_view", "classic_route_menu", "classic_runs",
	"classic_scratch", "classic_sessions", "classic_settings", "classic_show", "classic_table_presets",
	"classic_tag_picker", "classic_task_lineage", "classic_task_threads", "classic_thread_target_picker",
	"classic_threads", "classic_undo_picker", "classic_upgrade_preview", "classic_ux_notes", "classic_work",
	"classic_work_legend", "classic_zero_field",
}

// builtinPageIDs are the pages that existed before the classic pack; the pack
// adds beside them and replaces none.
var builtinPageIDs = []string{
	"about", "act_picker", "ai_tools", "approvals", "arguments", "artifact_handlers", "canvas", "checklists",
	"code", "configs", "confirm_quit", "context_item", "contextual_settings", "crossref_picker", "crossref", "details_modal", "document",
	"edit", "explorer", "file_code", "file_record", "file_text", "files", "focus_preview", "help", "inbox", "index",
	"inspect", "lane", "markdown", "modal.picker", "multi_picker", "note", "noun_picker", "outline_edit_modal", "outline",
	"page_picker", "paint", "palette", "pane-home", "portal_panes", "portal-nav-settings", "portal", "query_modal",
	"question", "queue", "record", "record_picker", "ref_picker", "refiner", "relation_graph", "reminders", "review_deck", "rich",
	"screen", "show", "skill_runner", "terminal", "text", "theme_picker", "turns-feed", "ui_page", "work",
	"workspace-collection",
}

const classicExplorerPage = "classic_pages"

// classicPageDoc is a classic page file read as written, before PageConfig
// drops the fields it does not declare.
type classicPageDoc struct {
	ID               string           `json:"id"`
	Title            string           `json:"title"`
	Description      string           `json:"description"`
	Origin           string           `json:"origin"`
	LegacyKind       string           `json:"legacyKind"`
	DefaultContainer string           `json:"defaultContainer"`
	Presentation     string           `json:"presentation"`
	Slots            []classicSlotDoc `json:"slots"`
	Regions          []struct {
		ID         string              `json:"id"`
		Kind       values.RegionKind   `json:"kind"`
		ViewKey    string              `json:"viewKey"`
		Follows    string              `json:"follows"`
		Decorators []string            `json:"decorators"`
		Source     values.SourceConfig `json:"source"`
	} `json:"regions"`
}

type classicSlotDoc struct {
	ID             string              `json:"id"`
	Region         string              `json:"region"`
	Label          string              `json:"label"`
	Accepts        []string            `json:"accepts"`
	DefaultViewKey string              `json:"defaultViewKey"`
	DefaultSource  values.SourceConfig `json:"defaultSource"`
}

func readClassicPage(t *testing.T, id string) classicPageDoc {
	t.Helper()
	raw, err := fs.ReadFile(PageFiles(), id+".json")
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	var doc classicPageDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return doc
}

// TestClassicPackIsAdditive proves the pack only adds files: every earlier
// built-in page is still there and carries no classic marker, and every
// classic_ file is a pack page (or the explorer over them).
func TestClassicPackIsAdditive(t *testing.T) {
	names, err := fs.Glob(PageFiles(), "*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range builtinPageIDs {
		if !slices.Contains(names, id+".json") {
			t.Errorf("built-in page %s.json is gone", id)
			continue
		}
		if doc := readClassicPage(t, id); doc.ID != id || doc.Origin != "" || doc.LegacyKind != "" {
			t.Errorf("built-in page %s changed identity: id=%q origin=%q legacyKind=%q", id, doc.ID, doc.Origin, doc.LegacyKind)
		}
	}
	for _, name := range names {
		id := strings.TrimSuffix(name, ".json")
		if !strings.HasPrefix(id, "classic_") || id == classicExplorerPage {
			continue
		}
		if !slices.Contains(classicPackIDs, id) {
			t.Errorf("%s is not a listed classic pack page", name)
		}
	}
	for _, id := range classicPackIDs {
		if !slices.Contains(names, id+".json") {
			t.Errorf("no classic page file %s.json", id)
		}
		if slices.Contains(builtinPageIDs, id) {
			t.Errorf("classic page %s shadows a built-in page", id)
		}
	}
}

// TestClassicPackContract checks each file as written against the shared
// classic contract: origin, legacyKind, defaultContainer and slots, over
// regions that use only registered views, decorators and sources.
func TestClassicPackContract(t *testing.T) {
	_, views, _, _ := setup(t)
	decorators := NewDecoratorRegistry()
	legacyKinds := []string{"space", "standalone", "page", "json", "modal", "picker"}
	regionKinds := []values.RegionKind{values.RegionList, values.RegionDetail, values.RegionNav, values.RegionTerminal, values.RegionMarkdown, values.RegionForm}
	for _, id := range classicPackIDs {
		doc := readClassicPage(t, id)
		if doc.ID != id {
			t.Errorf("%s: id = %q", id, doc.ID)
		}
		if doc.Origin != "classic" {
			t.Errorf("%s: origin = %q", id, doc.Origin)
		}
		if !slices.Contains(legacyKinds, doc.LegacyKind) {
			t.Errorf("%s: legacyKind = %q", id, doc.LegacyKind)
		}
		if doc.DefaultContainer != "tab" && doc.DefaultContainer != "overlay" {
			t.Errorf("%s: defaultContainer = %q", id, doc.DefaultContainer)
		}
		if doc.Presentation != "" {
			t.Errorf("%s: presentation %q pins the container; defaultContainer is only a hint", id, doc.Presentation)
		}
		if !strings.HasPrefix(doc.Title, "Classic · ") || doc.Description == "" {
			t.Errorf("%s: title %q or description is not set for the explorer", id, doc.Title)
		}
		if len(doc.Regions) == 0 || len(doc.Slots) == 0 {
			t.Errorf("%s: %d regions, %d slots", id, len(doc.Regions), len(doc.Slots))
		}
		regions := map[string]bool{}
		for _, region := range doc.Regions {
			if region.ID == "" || regions[region.ID] {
				t.Errorf("%s: region id %q is empty or repeated", id, region.ID)
			}
			regions[region.ID] = true
			if !slices.Contains(regionKinds, region.Kind) {
				t.Errorf("%s/%s: kind %q", id, region.ID, region.Kind)
			}
			if region.ViewKey != "" {
				if _, ok := views.Lookup(region.ViewKey); !ok {
					t.Errorf("%s/%s: no view %q", id, region.ID, region.ViewKey)
				}
			}
			if _, ok := sources[region.Source.From]; !ok {
				t.Errorf("%s/%s: no source %q", id, region.ID, region.Source.From)
			}
			for _, key := range region.Decorators {
				if _, ok := decorators.Lookup(key); !ok {
					t.Errorf("%s/%s: no decorator %q", id, region.ID, key)
				}
			}
		}
		slots := map[string]bool{}
		for _, region := range doc.Regions {
			if region.Follows != "" && !regions[region.Follows] {
				t.Errorf("%s/%s: follows unknown region %q", id, region.ID, region.Follows)
			}
		}
		for _, slot := range doc.Slots {
			if slot.ID == "" || slots[slot.ID] {
				t.Errorf("%s: slot id %q is empty or repeated", id, slot.ID)
			}
			slots[slot.ID] = true
			if !regions[slot.Region] {
				t.Errorf("%s: slot %q names unknown region %q", id, slot.ID, slot.Region)
			}
			if slot.Label == "" || len(slot.Accepts) == 0 {
				t.Errorf("%s: slot %q has no label or accepts", id, slot.ID)
			}
			for _, from := range slot.Accepts {
				if _, ok := sources[from]; !ok || from == values.SourceNone {
					t.Errorf("%s: slot %q accepts unknown source %q", id, slot.ID, from)
				}
			}
			if slot.DefaultViewKey != "" {
				if _, ok := views.Lookup(slot.DefaultViewKey); !ok {
					t.Errorf("%s: slot %q has no view %q", id, slot.ID, slot.DefaultViewKey)
				}
			}
			if _, ok := sources[slot.DefaultSource.From]; !ok {
				t.Errorf("%s: slot %q has no source %q", id, slot.ID, slot.DefaultSource.From)
			}
		}
	}
}

// classicRoute is the route a classic page opens with: its own view, and a
// record of the kind its record regions draw when it has any.
func classicRoute(doc classicPageDoc) values.Route {
	route := values.Route{View: doc.ID}
	for _, region := range doc.Regions {
		if region.Follows != "" {
			continue
		}
		switch region.Source.From {
		case values.SourceRecord, values.SourceRelated:
			ref := values.Ref{Kind: "task", ID: "t1"}
			switch region.Source.Kind {
			case "pane":
				ref = values.Ref{Kind: "pane", ID: "p1"}
			case "queue":
				ref = values.Ref{Kind: "queue", ID: "q1"}
			}
			route.Ref = &ref
			return route
		}
	}
	return route
}

// TestClassicPackOpensAsTabAndOverlay proves every classic page opens through
// the one Loader, as an instant shell and with its data, and projects both as
// the base tab (Z=0) and as an overlay (Z>0) from the same definition.
func TestClassicPackOpensAsTabAndOverlay(t *testing.T) {
	g, _, loader, proj := setup(t)
	g.add("queue", "q1", values.Map{"title": "main queue"})
	g.add("template", "dir.list", values.Map{"scopeRef": "dir.list", "root": values.Map{"leaf": values.Map{"viewKey": "dir.list"}}})
	g.add("view.scope", "dir.list", values.Map{"source": values.Map{"from": "query", "kind": "file"}})
	g.add("setting", "theme", values.Map{"key": "theme", "value": "default", "group": "screen"})
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range classicPackIDs {
		doc := readClassicPage(t, id)
		route := classicRoute(doc)
		shell, err := loader.OpenShell(route)
		if err != nil {
			t.Errorf("%s: OpenShell: %v", id, err)
			continue
		}
		if len(shell.Regions()) != len(doc.Regions) {
			t.Errorf("%s: shell has %d regions, file has %d", id, len(shell.Regions()), len(doc.Regions))
		}
		for i, region := range shell.Regions() {
			if want := "/" + doc.Regions[i].ID; !strings.HasSuffix(region.ID(), want) {
				t.Errorf("%s: shell region %d = %s, want suffix %s", id, i, region.ID(), want)
			}
		}
		page, err := loader.Open(route)
		if err != nil {
			t.Errorf("%s: Open: %v", id, err)
			continue
		}
		if len(page.Warnings()) > 0 {
			t.Errorf("%s: warnings %v", id, page.Warnings())
		}
		for name, screen := range map[string]values.Screen{
			"shell":   loader.Mount(shell),
			"tab":     loader.Mount(page),
			"overlay": loader.Mount(base).Push(page),
		} {
			tree := proj.Project(screen)
			if len(tree.Warnings()) > 0 {
				t.Errorf("%s as %s: warnings %v", id, name, tree.Warnings())
			}
			if _, err := json.Marshal(tree.Root()); err != nil {
				t.Errorf("%s as %s: tree does not marshal: %v", id, name, err)
			}
			if name != "overlay" {
				continue
			}
			overlay, ok := findNode(tree.Root(), "z1")
			if !ok || overlay.Kind != ochazukeui.KindOverlay || !strings.HasPrefix(tree.FocusID(), "z1/") {
				t.Errorf("%s as overlay: z1 = %v, focus %s", id, overlay.Kind, tree.FocusID())
			}
		}
	}
}
