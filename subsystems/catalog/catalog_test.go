package catalog

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func newEngine(t *testing.T) *engine {
	t.Helper()
	e, err := load()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return e
}

// bound lists "keys->verb" (or "class:NAME->verb") for a set of rules, in order.
func bound(rules []values.BindingRule) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		key := strings.Join(r.Keys, " ")
		if r.Class != "" {
			key = "class:" + r.Class
		} else if r.KeysFrom != "" {
			key = "from:" + r.KeysFrom
		}
		out = append(out, key+"->"+r.Verb)
	}
	return out
}

func wantBound(t *testing.T, got []values.BindingRule, want ...string) {
	t.Helper()
	if g := bound(got); !slices.Equal(g, want) {
		t.Errorf("bindings:\n got %v\nwant %v", g, want)
	}
}

func TestBundledVerbsLoad(t *testing.T) {
	e := newEngine(t)
	if e.Rev() != 0 {
		t.Errorf("a fresh engine is at revision %d, want 0", e.Rev())
	}
	cat := e.Open()
	all := cat.AllVerbs()
	if len(all) < 300 {
		t.Fatalf("loaded %d verbs, want the whole bundle", len(all))
	}
	for _, v := range all {
		noun, method := SplitVerbID(v.ID)
		if v.NounKind != noun || v.Method != method {
			t.Errorf("%s: NounKind %q Method %q, want %q %q", v.ID, v.NounKind, v.Method, noun, method)
		}
	}

	archive, ok := cat.Verb("record.archive")
	if !ok || archive.NounKind != "record" || archive.Method != "archive" || archive.Description == "" {
		t.Errorf("record.archive = %+v, %v", archive, ok)
	}

	add, ok := cat.Verb("record.list.add")
	if !ok {
		t.Fatal("record.list.add is not in the catalog")
	}
	if add.NounKind != "record" || add.Method != "list.add" || !add.IsComposed() {
		t.Errorf("record.list.add = %+v", add)
	}
	if len(add.Params) != 2 || add.Params[0].Name != "list" || add.Params[0].Type != "ref" || !add.Params[0].Required || add.Params[0].Description == "" {
		t.Errorf("record.list.add params = %+v", add.Params)
	}
	step := add.ComposedOf[0]
	if step.Verb != "record.relation.toggle" || step.Args["relation"] != "member" || step.Args["state"] != "on" {
		t.Errorf("record.list.add step = %+v", step)
	}

	if v, ok := e.ForNoun("record").Verb("list.add"); !ok || v.ID != "record.list.add" {
		t.Errorf(`ForNoun("record").Verb("list.add") = %+v, %v`, v, ok)
	}
	if v, ok := cat.Verb("toggle"); !ok || v.NounKind != "" || v.Method != "toggle" {
		t.Errorf("a verb with no dot = %+v, %v", v, ok)
	}
}

func TestComposedStepKeepsItsTarget(t *testing.T) {
	var withTarget int
	for _, v := range newEngine(t).Open().AllVerbs() {
		for _, step := range v.ComposedOf {
			if _, ok := step.Args["target"]; ok {
				withTarget++
			}
		}
	}
	if withTarget == 0 {
		t.Error("no bundled composed step kept its target")
	}
}

func TestEveryDefaultBindingRunsAKnownVerb(t *testing.T) {
	e := newEngine(t)
	cat := e.Open()
	rules, err := seedBindings()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if _, ok := cat.Verb(r.Verb); !ok {
			t.Errorf("%v runs %q, which is not in the catalog", r.Keys, r.Verb)
		}
	}
}

func TestBundledRoutesLoad(t *testing.T) {
	e := newEngine(t)
	any := e.ForNoun("*").Routes()
	if len(any) != 3 {
		t.Fatalf(`ForNoun("*") has %d routes, want 3`, len(any))
	}
	show := any[0]
	if show.Path != "*.show" || show.Name != "show" || show.PageTemplate != "show:{{ref}}" || !show.IsDefault || show.Priority != 100 {
		t.Errorf("*.show = %+v", show)
	}
	index := any[1]
	if index.FocusRef != "{{ref}}" || index.When != "!facts.archived" || !slices.Equal(index.Fallback, []string{"archived", "show"}) {
		t.Errorf("*.index = %+v", index)
	}
	for _, kind := range []string{"app", "lane", "task", "ui.page"} {
		for _, r := range e.ForNoun(kind).Routes() {
			if r.SubjectKind != kind || r.Path == "" || r.Name == "" || r.PageTemplate == "" {
				t.Errorf("%s route = %+v", kind, r)
			}
		}
		if len(e.ForNoun(kind).Routes()) == 0 {
			t.Errorf("%s has no routes", kind)
		}
	}
}

func TestDefaultBindings(t *testing.T) {
	e := newEngine(t)
	wantBound(t, e.ForNoun("text").Bindings("insert"),
		"class:printable->text.insert",
		"class:paste->text.insert",
		"enter->text.submit",
		"esc->text.enterNormal",
		"tab->text.cycleFilterMode",
		"shift+tab->text.toggleSearchMode",
		"ctrl+a->text.lineStart",
		"home->text.lineStart",
		"ctrl+e->text.lineEnd",
		"end->text.lineEnd",
		"ctrl+b->text.charBack",
		"left->text.charBack",
		"ctrl+f->text.charForward",
		"right->text.charForward",
		"alt+b->text.wordBack",
		"ctrl+left->text.wordBack",
		"alt+f->text.wordForward",
		"ctrl+right->text.wordForward",
		"ctrl+h->text.backspace",
		"backspace->text.backspace",
		"ctrl+d->text.deleteForward",
		"delete->text.deleteForward",
		"ctrl+w->text.killWordBack",
		"alt+backspace->text.killWordBack",
		"alt+d->text.killWordForward",
		"ctrl+u->text.killToStart",
		"ctrl+k->text.killToEnd",
		"ctrl+y->text.yank",
		"ctrl+t->text.transpose",
		"ctrl+_->text.undo",
		"ctrl+p->text.historyPrev",
		"up->text.historyPrev",
		"ctrl+n->text.historyNext",
		"down->text.historyNext",
		"ctrl+g->text.enterNormal",
		"alt+esc->text.enterNormal",
	)
	wantBound(t, e.ForNoun("list").Bindings("browse"),
		"j->list.down",
		"down->list.down",
		"k->list.up",
		"up->list.up",
		"g g->list.top",
		"G->list.bottom",
		"C->crossref.pick",
		"/->list.filter",
		"g /->list.search",
		"n->list.nextMatch",
		"N->list.prevMatch",
		"g f->query.filter",
		"g F->list.clearFilter",
		"g R->list.clearQuery",
		"g b->query.group",
		"g s->query.sort",
		">->list.nextPage",
		"<->list.prevPage",
		"pgdown->list.nextPage",
		"pgup->list.prevPage",
		"g v->query.visibility",
		"g V->view.cycle", "g S->style.cycle",
		"enter->list.accept",
		"ctrl+d->list.halfDown",
		"ctrl+u->list.halfUp",
		"ctrl+f->list.pageDown",
		"ctrl+b->list.pageUp",
		"ctrl+e->list.scrollDown",
		"ctrl+y->list.scrollUp",
		"M->list.viewMid",
		",->list.repeatFindReverse",
		"^->list.lineStart",
		"0->list.lineStart",
		"$->list.lineEnd",
		"{->list.prevBlock",
		"}->list.nextBlock",
		"h->list.left",
		"l->list.right",
		"g H->list.viewTop",
		"g L->list.viewBottom",
		"z z->list.center",
		"z t->list.scrollTop",
		"z b->list.scrollBottom",
		"left->table.prevColumn", "right->table.nextColumn",
		"m->table.cycleFocusMode",
		"f->table.pickFilter", "F->table.cycleFilter",
		"B->table.toggleGroup", "V->table.pickColumns", "X->table.clearColumn",
		"t->list.findChar",
		"T->list.findChar",
	)
	wantBound(t, e.ForNoun("page").Bindings("normal"),
		"tab->page.focusNext", "shift+tab->page.focusPrev", "h->page.focusLeft", "l->page.focusRight", "esc->page.close")
	wantBound(t, e.ForNoun("page").Bindings("open-page"), "enter->page.openEntry")
	wantBound(t, e.ForNoun("screen").Bindings(""),
		"[->screen.prevTab", "]->screen.nextTab", "H->screen.prevTab", "L->screen.nextTab",
		"g T->screen.prevTab", "g t->screen.nextTab", "ctrl+o->screen.jumpBack", "ctrl+i->screen.jumpForward")
	wantBound(t, e.ForNoun("file").Bindings(""),
		"enter->file.open", "l->file.moveRight", "-->filesystem.parentDir", "backspace->filesystem.parentDir",
		"~->filesystem.homeDir", "g r->filesystem.rootDir", ".->filesystem.toggleHidden",
		"o->file.open", "O->file.openWith", "e->filesystem.handleFile",
		"b->files.pickBookmarkDir", "B->files.bookmarkDir")
	wantBound(t, e.ForNoun("*").Bindings("normal"),
		"D->record.archive", "p->record.pin", "s->record.star", "@->route.open", "enter->route.open", "g i->ui.openDetails")
	wantBound(t, e.ForNoun("app").Bindings("normal"),
		":->app.palette", ";->app.actPicker", "g p->app.openPagePicker", "ctrl+p->app.openPagePicker",
		"1->app.openTasks", "2->app.openPortal", "3->app.openExplorer", "4->route.open",
		"5->route.open", "6->route.open", "7->route.open", "8->app.openSkillRunner", "9->app.openRich",
		"c->app.clearToasts", "u->record.undo", "?->app.help", "ctrl+q->app.confirmQuit", "g n->terminal.spawn", "g C->app.openThemePicker")
	wantBound(t, e.ForNoun("theme").Bindings("theme-picker"), "enter->theme.apply", "f->theme.cycleFocus")
	wantBound(t, e.ForNoun("verb").Bindings("choose-command"), "enter->ui.commands.choose", "tab->ui.commands.choose")
	wantBound(t, e.ForNoun("verb").Bindings("invoke-command"), "enter->ui.commands.choose")

	wantBound(t, e.ForNoun("text").Bindings("normal"),
		"enter->text.submit",
		"esc->text.cancel",
		"h->text.charBack",
		"l->text.charForward",
		"0->text.lineStart",
		"^->text.firstNonBlank",
		"$->text.lineEnd",
		"w->text.wordForward",
		"b->text.wordBack",
		"e->text.wordEnd",
		";->text.repeatFind",
		",->text.repeatFindReverse",
		"x->text.deleteForward",
		"D->text.killToEnd",
		"C->text.changeToEnd",
		"u->text.undo",
		"i->text.enterInsert",
		"a->text.append",
		"I->text.insertStart",
		"A->text.appendEnd",
		"f->text.findChar",
		"t->text.findChar",
		"F->text.findChar",
		"T->text.findChar",
	)
	wantBound(t, e.ForNoun("region").Bindings("browse"),
		"g V->view.cycle", "g S->style.cycle",
		"j->list.down",
		"down->list.down",
		"k->list.up",
		"up->list.up",
		"g g->list.top",
		"G->list.bottom",
		"ctrl+d->list.halfDown",
		"ctrl+u->list.halfUp",
		"ctrl+f->list.pageDown",
		"ctrl+b->list.pageUp",
		"ctrl+e->list.scrollDown",
		"ctrl+y->list.scrollUp",
		"M->list.viewMid",
		"^->list.lineStart",
		"0->list.lineStart",
		"$->list.lineEnd",
		"{->list.prevBlock",
		"}->list.nextBlock",
		"g H->list.viewTop",
		"g L->list.viewBottom",
		"z z->list.center",
		"z t->list.scrollTop",
		"z b->list.scrollBottom",
		"j->form.nextField", "down->form.nextField", "k->form.previousField", "up->form.previousField",
		"left->details.previousColumn", "right->details.nextColumn",
		"enter->details.activate", "e->form.editField", "space->form.cycleField", "c->form.cycleField", "C->form.cycleField", "backspace->details.back",
	)
	wantBound(t, e.ForNoun("form").Bindings("browse"),
		"k->form.previousField", "j->form.nextField", "up->form.previousField", "down->form.nextField",
		"enter->form.editField", "e->form.editField",
		"space->form.cycleField", "c->form.cycleField", "C->form.cycleField",
	)
	wantBound(t, e.ForNoun("setting").Bindings(""),
		"space->record.cycle", "c->record.cycle", "C->record.cycle",
	)
	wantBound(t, e.ForNoun("list").Bindings("insert"))
	wantBound(t, e.ForNoun("text").Bindings("filter-insert"), "ctrl+n->list.down", "ctrl+p->list.up")
	if e.ForNoun("text").Kind() != "text" {
		t.Errorf("kind = %q", e.ForNoun("text").Kind())
	}
}

func TestCaptureBindings(t *testing.T) {
	e := newEngine(t)
	captures := e.Open().CaptureBindings()
	wantBound(t, captures, "enter->region.openTab",
		"ctrl+c->text.cancel", "ctrl+c->text.cancel", "esc->text.commit",
		"shift+enter->text.linebreak", "alt+enter->text.linebreak", "tab->text.adjust", "shift+tab->text.adjust",
		"enter->region.openTab", "t->portal.toggleLive",
		"tab->outline.demote", "shift+tab->outline.promote",
		"r->outline.rename", "i->outline.rename", "a->outline.rename",
		"o->outline.createInline", "O->outline.createInline", "A->outline.createInline",
		"space->outline.cycleStatus", "x->outline.cycleStatus", "D->outline.archive",
		"esc->ui.commands.dismiss", "esc->ui.commands.dismiss",
		"enter->ui.commands.focusNext", "enter->ui.commands.choose", "from:badgeKeys->ui.commands.choose",
		"ctrl+n->list.down", "ctrl+p->list.up", "down->list.down", "up->list.up",
		"g ,->ui.openContextSettings", "ctrl+c->app.cancel", "class:graphic->picker.search", "class:paste->picker.search",
		"/->list.filter", "class:printable->picker.search", "class:paste->picker.search",
		"ctrl+s->text.submitAccept", "ctrl+enter->text.submitAccept",
		"h->table.prevColumn", "l->table.nextColumn",
		"enter->table.interactCell", "e->table.editCell", "space->table.toggleCell", "c->table.cycleCell", "y->table.copyCell",
		"S->table.cycleSort",
		"ctrl+a->terminal.leader", "enter->settings.focusValue", "e->settings.focusValue")
	for _, c := range captures {
		if !c.Capture {
			t.Errorf("%v is not a capture rule", c.Keys)
		}
	}
	// A capture rule is not one of its noun's local bindings.
	for _, b := range e.ForNoun("app").Bindings("normal") {
		if slices.Equal(b.Keys, []string{"ctrl+c"}) {
			t.Error("ctrl+c is among app's local bindings")
		}
	}
}

func TestBindAndUnbind(t *testing.T) {
	e := newEngine(t)
	open := e.Open() // a snapshot: later changes do not reach it
	original := bound(open.Noun("list").Bindings("browse"))
	wantRules := len(original)

	rule := values.BindingRule{Mode: "browse", Keys: []string{"x"}, Verb: "list.clear", Args: values.Args{"confirm": true}, AwaitChar: true}
	res, err := e.ForNoun("list").Bind(rule) // the profile fills in its own kind
	if err != nil {
		t.Fatal(err)
	}
	if res.Rev() != 1 || e.Rev() != 1 {
		t.Errorf("revision after Bind = %d (engine %d), want 1", res.Rev(), e.Rev())
	}
	rec := res.Record()
	if rec.Kind() != BindingKind || rec.Raw()["nounKind"] != "list" || rec.Raw()["verb"] != "list.clear" || rec.Raw()["awaitChar"] != true {
		t.Errorf("saved record = %v %v", rec.Ref(), rec.Raw())
	}
	if !slices.Contains(res.ChangedFields(), "verb") {
		t.Errorf("changed fields = %v", res.ChangedFields())
	}

	last := func(rules []values.BindingRule) values.BindingRule { return rules[len(rules)-1] }
	if got := last(e.ForNoun("list").Bindings("browse")); got.Verb != "list.clear" || got.Args["confirm"] != true || !got.AwaitChar {
		t.Errorf("ForNoun does not see the new rule: %+v", got)
	}
	if got := last(e.Open().Noun("list").Bindings("browse")); got.Verb != "list.clear" {
		t.Errorf("Open does not see the new rule: %+v", got)
	}
	if got := bound(open.Noun("list").Bindings("browse")); !slices.Equal(got, original) {
		t.Errorf("the earlier snapshot changed: %v", got)
	}

	// Binding the same keys again replaces the rule.
	rule.NounKind, rule.Verb = "list", "list.new"
	if res, err = e.Bind(rule); err != nil || res.Rev() != 2 {
		t.Fatalf("rebind = rev %d, %v", res.Rev(), err)
	}
	browse := e.ForNoun("list").Bindings("browse")
	if len(browse) != wantRules+1 || last(browse).Verb != "list.new" {
		t.Errorf("rebind: %v", bound(browse))
	}

	if res, err = e.ForNoun("list").Unbind(values.BindingRule{Mode: "browse", Keys: []string{"x"}}); err != nil || res.Rev() != 3 {
		t.Fatalf("unbind = rev %d, %v", res.Rev(), err)
	}
	if n := len(e.ForNoun("list").Bindings("browse")); n != wantRules {
		t.Errorf("after Unbind: %d rules, want %d", n, wantRules)
	}
	if res, err = e.Unbind(rule); err != nil || res.Rev() != 3 || len(res.ChangedFields()) != 0 {
		t.Errorf("unbinding an absent rule = rev %d changed %v, %v", res.Rev(), res.ChangedFields(), err)
	}

	// A default rule can be unbound, and a capture rule bound, live.
	if _, err = e.Unbind(values.BindingRule{NounKind: "list", Mode: "browse", Keys: []string{"g", "g"}}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(bound(e.ForNoun("list").Bindings("browse")), "g g->list.top") {
		t.Error("g g is still bound")
	}
	if _, err = e.Bind(values.BindingRule{NounKind: "app", Keys: []string{"ctrl+z"}, Verb: "app.wake", Capture: true}); err != nil {
		t.Fatal(err)
	}
	if got := bound(e.Open().CaptureBindings()); !slices.Contains(got, "ctrl+z->app.wake") {
		t.Errorf("captures = %v", got)
	}
}

func TestBindRefusesARuleThatCannotFire(t *testing.T) {
	e := newEngine(t)
	if _, err := e.Bind(values.BindingRule{Keys: []string{"x"}, Verb: "list.up"}); err == nil {
		t.Error("a rule with no nounKind was bound")
	}
	if _, err := e.Bind(values.BindingRule{NounKind: "list", Verb: "list.up"}); err == nil {
		t.Error("a rule with no keys and no class was bound")
	}
	if e.Rev() != 0 {
		t.Errorf("a refused rule moved the revision to %d", e.Rev())
	}
}

func TestRegisterVerbAndExpand(t *testing.T) {
	e := newEngine(t)
	if _, err := e.RegisterVerb(values.VerbSpec{}); err == nil {
		t.Error("a verb with no id was registered")
	}
	_, err := e.RegisterVerb(values.VerbSpec{
		ID:          "note.fileAway",
		Description: "Star the note, then archive it",
		ComposedOf: []values.StepSpec{
			{Verb: "record.star", Args: values.Args{"state": "on"}, As: "starred"},
			{Verb: "record.archive", When: "!facts.archived"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if e.Rev() != 1 {
		t.Errorf("revision after RegisterVerb = %d, want 1", e.Rev())
	}

	composed, ok := e.ForNoun("note").Verb("fileAway")
	if !ok || composed.ID != "note.fileAway" || !composed.IsComposed() {
		t.Fatalf("note.fileAway = %+v, %v", composed, ok)
	}
	steps := composed.Expand(values.Args{"state": "off", "reason": "done"})
	if len(steps) != 2 {
		t.Fatalf("expanded to %d steps, want 2", len(steps))
	}
	// A step's own arg wins; the caller's other args reach every step.
	if steps[0].Verb != "record.star" || steps[0].Args["state"] != "on" || steps[0].Args["reason"] != "done" || steps[0].As != "starred" {
		t.Errorf("step 0 = %+v", steps[0])
	}
	if steps[1].Verb != "record.archive" || steps[1].Args["state"] != "off" || steps[1].When != "!facts.archived" {
		t.Errorf("step 1 = %+v", steps[1])
	}
	if _, leaked := composed.ComposedOf[1].Args["state"]; leaked {
		t.Error("Expand wrote into the verb's own step args")
	}

	atomic, ok := e.Open().Verb("list.down")
	if !ok || atomic.IsComposed() {
		t.Fatalf("list.down = %+v, %v", atomic, ok)
	}
	args := values.Args{"count": 3}
	steps = atomic.Expand(args)
	if len(steps) != 1 || steps[0].Verb != "list.down" || steps[0].Args["count"] != 3 {
		t.Errorf("atomic expand = %+v", steps)
	}
	steps[0].Args["count"] = 9
	if args["count"] != 3 {
		t.Error("Expand shares the caller's args")
	}

	// A bundled composed verb expands too.
	add, _ := e.Open().Verb("record.list.add")
	steps = add.Expand(values.Args{"list": "list:pinned"})
	if len(steps) != 1 || steps[0].Verb != "record.relation.toggle" || steps[0].Args["list"] != "list:pinned" || steps[0].Args["relation"] != "member" {
		t.Errorf("record.list.add expand = %+v", steps)
	}

	// Registering an ID again replaces the verb in place.
	before := len(e.Open().AllVerbs())
	if _, err := e.RegisterVerb(values.VerbSpec{ID: "note.fileAway", Description: "atomic now"}); err != nil {
		t.Fatal(err)
	}
	again, _ := e.Open().Verb("note.fileAway")
	if again.IsComposed() || len(e.Open().AllVerbs()) != before {
		t.Errorf("re-register: %+v, %d verbs (was %d)", again, len(e.Open().AllVerbs()), before)
	}
}

func TestOpenNounOfAnUnknownKindCanStillBind(t *testing.T) {
	e := newEngine(t)
	np := e.Open().Noun("gadget")
	if np.Kind() != "gadget" || len(np.Verbs()) != 0 {
		t.Errorf("unknown kind profile = %q with %d verbs", np.Kind(), len(np.Verbs()))
	}
	if _, err := np.Bind(values.BindingRule{Keys: []string{"z"}, Verb: "app.help"}); err != nil {
		t.Fatal(err)
	}
	wantBound(t, e.ForNoun("gadget").Bindings("normal"), "z->app.help")
}

func TestBindingGuardsAndRegionHints(t *testing.T) {
	rules, err := seedBindings()
	if err != nil {
		t.Fatal(err)
	}
	var foundSort, foundUndo bool
	wantRegionHints := map[string]string{
		"j:form.nextField":       "next field",
		"down:form.nextField":    "next field",
		"k:form.previousField":   "previous field",
		"up:form.previousField":  "previous field",
		"enter:details.activate": "open",
		"e:form.editField":       "edit field",
		"space:form.cycleField":  "toggle or cycle field",
		"c:form.cycleField":      "next option",
		"C:form.cycleField":      "previous option",
		"backspace:details.back": "back",
	}
	seenRegionHints := map[string]string{}
	for _, r := range rules {
		if r.NounKind == "list" && r.Mode == "browse" && slices.Equal(r.Keys, []string{"S"}) && r.Verb == "table.cycleSort" {
			foundSort = true
			if !r.Capture || !slices.Contains(r.ExceptModes, "insert") || !slices.Contains(r.ExceptModes, "normal") {
				t.Errorf("table.cycleSort rule = %+v, want capture with insert/normal exceptModes", r)
			}
		}
		if r.NounKind == "app" && slices.Equal(r.Keys, []string{"u"}) && r.Verb == "record.undo" {
			foundUndo = true
			if !slices.Contains(r.ExceptModes, "multi-select-browse") {
				t.Errorf("record.undo exceptModes = %v, want multi-select-browse", r.ExceptModes)
			}
		}
		if r.NounKind == "region" && r.Mode == "" && len(r.Keys) == 1 {
			key := r.Keys[0] + ":" + r.Verb
			if _, ok := wantRegionHints[key]; ok {
				seenRegionHints[key] = r.Hint
			}
		}
	}
	if !foundSort {
		t.Error("missing list/browse S -> table.cycleSort rule")
	}
	if !foundUndo {
		t.Error("missing app u -> record.undo rule")
	}
	for k, want := range wantRegionHints {
		if got := seenRegionHints[k]; got != want {
			t.Errorf("region binding %s hint = %q, want %q", k, got, want)
		}
	}
}
