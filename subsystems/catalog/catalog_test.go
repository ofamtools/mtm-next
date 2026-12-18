package catalog

import (
	"fmt"
	"slices"
	"strings"
	"sync"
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

func TestActiveProjectBindingsHaveNoCollisions(t *testing.T) {
	rules, err := seedBindings()
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range []struct {
		key  string
		verb string
	}{
		{"m", "app.pinProject"},
		{"M", "app.unpinProject"},
	} {
		var owners []string
		for _, rule := range rules {
			if slices.Equal(rule.Keys, []string{"g", binding.key}) {
				owners = append(owners, rule.Verb)
			}
			if rule.Verb == binding.verb && !slices.Equal(rule.Keys, []string{"g", binding.key}) {
				t.Errorf("%s also uses %v", binding.verb, rule.Keys)
			}
		}
		if !slices.Equal(owners, []string{binding.verb}) {
			t.Errorf("g %s binds %v, want only %s", binding.key, owners, binding.verb)
		}
	}
}

func TestPaneArchiveBinding(t *testing.T) {
	e := newEngine(t)
	var overlays []values.BindingRule
	for _, rule := range e.ForNoun("pane").BindingRules() {
		if rule.Verb == "pane.confirmArchiveLive" || slices.Equal(rule.Keys, []string{"a"}) {
			overlays = append(overlays, rule)
		}
	}
	if len(overlays) != 1 {
		t.Fatalf("pane archive bindings = %+v", overlays)
	}
	pane := overlays[0]
	if !slices.Equal(pane.Keys, []string{"a"}) || pane.Verb != "pane.confirmArchiveLive" ||
		pane.IfSetting != "record.confirmArchive" || pane.When != "facts.liveProcess" {
		t.Fatalf("pane archive binding = %+v", pane)
	}
	for _, rule := range e.ForNoun("*").BindingRules() {
		if slices.Equal(rule.Keys, pane.Keys) && !slices.Equal(rule.ExceptModes, pane.ExceptModes) {
			t.Errorf("archive mode exclusions differ for %s and %s", pane.Verb, rule.Verb)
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

func TestQueryBrowseBindingPrefixes(t *testing.T) {
	rules, err := seedBindings()
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		if len(rule.Keys) < 2 || rule.Keys[0] != "g" {
			continue
		}
		if rule.Verb == "view.switches" && slices.Equal(rule.Keys, []string{"g", "e"}) {
			continue
		}
		if rule.OverlayIfSetting == "modal.universalIntrospection" &&
			(rule.Verb == "ui.openDetails" || rule.Verb == "list.top") {
			continue
		}
		for _, mode := range []string{"query-badges", "query-config"} {
			if !slices.Contains(rule.ExceptModes, mode) {
				t.Errorf("%v for %s can share the g prefix in %s", rule.Keys, rule.Verb, mode)
			}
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
		"ctrl+[->text.enterNormal",
		"tab->text.cycleFilterMode",
		"shift+tab->text.toggleSearchMode",
		"alt+y->text.yank", "alt+y->paste.after",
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
		"ctrl+r->register.insert",
		"ctrl+p->text.historyPrev",
		"up->text.historyPrev",
		"ctrl+n->text.historyNext",
		"down->text.historyNext",
		"ctrl+g->text.enterNormal",
		"alt+esc->text.enterNormal",
	)
	wantBound(t, e.ForNoun("list").Bindings("browse"),
		"alt+d->record.compareVariants", "alt+i->record.inspectVariant",
		"j->list.down",
		"down->list.down",
		"k->list.up",
		"up->list.up",
		"g g->list.top",
		"G->list.bottom",
		"C->crossref.pick",
		"/->query.filter",
		"g /->list.search",
		"n->list.nextMatch",
		"N->list.prevMatch",
		"g q->query.presets",
		"g Q->query.preset.save",
		"g f->query.filter",
		"g K->records.confirmMarkAllRead",
		"g F->list.clearFilter",
		"g R->list.clearQuery",
		"g b->query.group",
		"g s->query.sort",
		">->list.nextPage",
		"<->list.prevPage",
		"g v->query.visibility",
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
		"l->list.toggleGroup",
		"l->list.right",
		"g H->list.viewTop",
		"g L->list.viewBottom",
		"z z->list.center",
		"z t->list.scrollTop",
		"z b->list.scrollBottom",
		"z c->list.collapseGroup",
		"z o->list.expandGroups",
		"t->list.findChar",
		"g u->list.findChar",
		"g c->collection.create",
	)
	wantBound(t, e.ForNoun("list").Bindings("picker"), "ctrl+t->list.toggleDefaultFilter", "class:graphic->picker.search", "/->list.filter", "g c->collection.create")
	wantBound(t, e.ForNoun("page").Bindings("normal"),
		"alt+tab->page.focusNext", "tab->page.focusNext", "shift+tab->page.focusPrev", "h->page.focusLeft", "l->page.focusRight", "esc->page.close",
		"ctrl+w h->page.focusLeft", "ctrl+w left->page.focusLeft", "ctrl+w l->page.focusRight", "ctrl+w right->page.focusRight",
		"ctrl+w j->page.focusNext", "ctrl+w down->page.focusNext", "ctrl+w k->page.focusPrev", "ctrl+w up->page.focusPrev", "ctrl+w w->page.focusNext")
	wantBound(t, e.ForNoun("page").Bindings("open-page"), "enter->page.openEntry")
	wantBound(t, e.ForNoun("screen").Bindings(""),
		"g E->app.openOfam",
		"!->shell.open",
		"|->shell.open",
		"g !->shell.open",
		"[->screen.prevTab", "]->screen.nextTab", "H->screen.prevTab", "L->screen.nextTab",
		"g h->hints.content",
		"g T->screen.prevTab", "g t->screen.nextTab",
		"ctrl+w q->screen.closeTab", "ctrl+w c->screen.closeTab", "ctrl+w->screen.closeTab", "g w->screen.closeTab", "g x->screen.closeTab",
		"ctrl+o->screen.jumpBack", "ctrl+i->screen.jumpForward", "u->records.confirmUndo", "u->records.undo")
	wantBound(t, e.ForNoun("file").Bindings(""),
		"enter->file.open", "g o->record.pickAction", "y->file.yankPath", "l->file.moveRight", "-->filesystem.parentDir", "backspace->filesystem.parentDir",
		"~->filesystem.homeDir", "g r->filesystem.rootDir", ".->filesystem.toggleHidden",
		"o->file.open", "O->file.openWith", "e->filesystem.handleFile",
		"b->files.pickBookmarkDir", "B->files.bookmarkDir")
	wantBound(t, e.ForNoun("*").Bindings("normal"),
		"a->record.confirmArchive", "a->record.archive", "p->record.pin", "#->record.pin", "p->paste.after", "P->paste.before", "g I->paste.into",
		"g a->attachment.list", "g @->attachment.fromFile", "g #->tag.pick", "alt+a->attachment.fromClipboard",
		"y->yank.primary", "Y->yank.pick", "g X->yank.cut", "s->record.star", "r->record.rename", "m->record.toggleRead", "@->route.open", "enter->route.open", "g i->ui.openDetails", "g G->graph.open", "R->record.pickRelate")
	wantBound(t, e.ForNoun("app").Bindings("normal"),
		"g +->app.quickAdd", "z T->app.openTopics", "z A->app.openActivity",
		"alt+p->paste.pick", "g \"->paste.pick", "g y->clipboard.open", "g Y->clipboard.push",
		":->app.palette", ";->app.actPicker", "alt+n->reflist.next", "alt+N->reflist.prev",
		"g ' a->reflist.add", "g ' r->reflist.remove", "g ' c->reflist.clear", "g ' s->reflist.use", "g ' p->reflist.pick",
		"g p->app.openPagePicker", "g ,->app.openContextualSettings", "ctrl+p->app.openPagePicker", "g O->app.openClassicPages", "g N->checklist.openModal", "T->outline.openModal", "g l->app.openPanes",
		"c->app.clearToasts", "?->app.help", "ctrl+q->app.confirmQuit", "g n->terminal.spawn", "g m->app.pinProject", "g M->app.unpinProject",
		"g C->app.openThemePicker", "g U->app.upgrade", "g B->binding.reload", "g i->ui.openDetails", "g A->route.open", "g W->app.openWork", "g D->app.openStudio", "z Q->app.openPromptFeed")
	wantBound(t, e.ForNoun("trait.overlay").Bindings(""),
		"j->list.down", "k->list.up", "down->list.down", "up->list.up", "g g->list.top", "G->list.bottom",
		"ctrl+d->list.halfDown", "ctrl+u->list.halfUp", "pgup->list.pageUp", "pgdn->list.pageDown", "pgdown->list.pageDown")
	wantBound(t, e.ForNoun("theme").Bindings("theme-picker"), "ctrl+g->theme.apply", "enter->theme.apply")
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
		"alt+d->record.compareVariants", "alt+i->record.inspectVariant",
		"v->view.cycle", "g V->view.pick", "g z->scope.cycle", "g Z->scope.pick",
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
		"g ;->ui.nodeActions",
		"j->form.nextField", "down->form.nextField", "k->form.previousField", "up->form.previousField",
		"g g->form.firstField", "G->form.lastField",
		"enter->details.activate", "e->form.editField", "space->form.editField", "backspace->details.back",
		"enter->property.enter", "l->property.enter", "backspace->property.back", "h->property.back", "esc->property.back",
		"a->property.add", "d->property.remove", "y->property.duplicate", "K->property.moveUp", "J->property.moveDown", "E->property.editRaw", "f->card.flip", "alt+c->form.captureChord", "alt+e->form.editText",
	)
	// Catalog enumeration includes mode-independent declarations. Dispatch
	// applies the binding's guard and exceptModes to the focused surface.
	wantBound(t, e.ForNoun("list").Bindings("insert"), "g c->collection.create")
	if e.ForNoun("text").Kind() != "text" {
		t.Errorf("kind = %q", e.ForNoun("text").Kind())
	}
}

func TestCaptureBindings(t *testing.T) {
	e := newEngine(t)
	captures := e.Open().CaptureBindings()
	readline := []string{
		"ctrl+a->text.lineStart", "home->text.lineStart", "ctrl+e->text.lineEnd", "end->text.lineEnd",
		"ctrl+b->text.charBack", "left->text.charBack", "ctrl+f->text.charForward", "right->text.charForward",
		"alt+b->text.wordBack", "ctrl+left->text.wordBack", "alt+f->text.wordForward", "ctrl+right->text.wordForward",
		"ctrl+h->text.backspace", "ctrl+d->text.deleteForward", "delete->text.deleteForward",
		"ctrl+w->text.killWordBack", "alt+backspace->text.killWordBack", "alt+d->text.killWordForward",
		"ctrl+u->text.killToStart", "ctrl+k->text.killToEnd", "ctrl+y->text.yank", "ctrl+t->text.transpose", "ctrl+_->text.undo",
	}
	lineBreaks := []string{"shift+enter->text.linebreak", "alt+enter->text.linebreak"}
	before := []string{
		"/->view.filter", "/->view.filter", "g /->library.man.promptSearch", "g e->view.switches",
		"enter->list.accept", "space->list.accept", "q->ui.run", "esc->ui.run",
		"enter->text.enterInsert", "space->text.enterInsert", "enter->query.activateControl", "space->query.activateControl",
		"l->list.down", "right->list.down", "h->list.up", "left->list.up", "tab->list.down", "shift+tab->list.up", "enter->ui.openDetails",
		"g ^->noun.configureHere", "g ^->noun.configureHere", "g ^->noun.configureHere",
		"g g->grid.top", "G->grid.bottom", "h->grid.left", "left->grid.left", "l->grid.right", "right->grid.right", "j->grid.down", "down->grid.down", "k->grid.up", "up->grid.up", "space->ui.openDetails", "enter->ui.openDetails",
		"ctrl+s->quickAdd.submit", "esc->ui.run",
		"/->list.filter", "y->yank.copy", "enter->route.open",
		"enter->library.man.select", "/->library.man.promptSearch", "R->library.man.refresh",
		"enter->library.cli.select", "/->markdown.search", "y->markdown.yank",
		"/->list.filter", "/->list.filter", "/->list.filter",
		"y->yank.copy", "y->yank.copy", "y->yank.copy", "enter->page.focusFollower",
		"enter->scope.follow",
		"enter->db.pickSwitch", "s->db.pickSwitch", "e->db.explore", "o->db.openInSqlite",
		"d->db.pickCompare", "c->db.pickCompare", "m->db.pickMerge",
		"ctrl+h->picker.toggleHintKeys", "ctrl+h->picker.toggleHintKeys",
		"enter->hints.act", "j->list.down", "k->list.up", "/->list.filter", "class:graphic->picker.search",
		"alt+y->hints.act", "alt+o->hints.act", "alt+i->hints.act", "alt+r->hints.act",
		"l->picker.drill", "right->picker.drill", "tab->picker.drill",
		"esc->picker.back", "h->picker.back", "left->picker.back", "backspace->picker.back", "shift+tab->picker.back",
		"ctrl+h->picker.toggleHintKeys", "ctrl+h->picker.toggleHintKeys", "ctrl+h->picker.toggleHintKeys",
		"ctrl+h->picker.toggleHintKeys", "ctrl+h->picker.toggleHintKeys",
		"ctrl+k->binding.promptSet", "ctrl+k->binding.promptSet", "ctrl+k->binding.promptSet",
		"from:badgeKeys->picker.chooseHint",
		"from:badgeKeys->picker.chooseHint",
		"enter->region.openTab",
		"enter->text.submit", "esc->text.cancel", "tab->view.filterControl", "alt+s->view.filterControl",
		"alt+o->view.filterControl", "alt+g->view.filterControl", "alt+v->view.filterControl", "alt+f->view.filterControl", "alt+a->attachment.fromClipboard", "alt+f->attachment.fromFile", "alt+m->text.cycleFilterMode",
		"up->text.completionPrevious", "ctrl+p->text.completionPrevious",
		"down->text.completionNext", "ctrl+n->text.completionNext", "tab->text.completionAccept", "enter->text.completionAccept",
		"ctrl+c->text.cancel", "ctrl+c->text.cancel", "esc->text.commit",
	}
	after := []string{
		"tab->text.adjust", "shift+tab->text.adjust", "backspace->text.adjust",
		"M->nounExplorer.toggleMode", "T->nounExplorer.pickScope", "enter->nounExplorer.openTarget",
		"space->nounExplorer.toggleBehavior", "C->nounExplorer.compare", "P->noun.shortestPath", "o->nounExplorer.overrideBehavior",
		"from:badgeKeys->picker.chooseHint",
		"from:badgeKeys->picker.chooseHint",
		"from:badgeKeys->picker.chooseHint",
		"enter->list.focusFollower",
		"l->list.focusFollower", "right->list.focusFollower",
		"g->query.edit", "g->query.edit",
		"enter->region.openTab", "t->portal.toggleLive",
		"enter->scope.follow", "enter->list.focusFollower",
		"a->checklist.promptAddItem", "space->checklist.toggleItem", "x->checklist.toggleItem",
		"tab->outline.demote", "shift+tab->outline.promote",
		"r->outline.rename", "i->outline.rename", "a->outline.rename",
		"o->outline.createInline", "O->outline.createInline", "A->outline.createInline",
		"space->outline.cycleStatus", "x->outline.cycleStatus", "D->outline.archive",
		"q->ui.run", "ctrl+w->ui.run",
		"t->outline.toggleDrawer", "enter->route.open", "enter->route.open", "enter->lane.openClaimedPane", "enter->lane.openClaimedPane",
		"t->outline.toggleDrawer", "r->region.focusDown", "i->region.focusDown", "ctrl+k->region.focusUp",
		"r->task.replyFollowUp", "a->task.answerThreadDecision",
		"alt+a->attachment.fromClipboard", "g @->attachment.fromFile", "o->attachment.open", "y->yank.primary", "t->tag.pick", "x->attachment.remove", "X->attachment.remove",
		"ctrl+s->yank.share", "alt+y->ui.run",
		"esc->ui.commands.dismiss", "esc->ui.commands.dismiss",
		"enter->ui.commands.focusNext", "enter->ui.commands.choose", "from:badgeKeys->ui.commands.choose",
		"ctrl+n->list.down", "ctrl+p->list.up", "down->list.down", "up->list.up",
		"ctrl+c->app.cancel", "ctrl+c->page.close", "/->list.filter", "class:graphic->picker.search", "class:paste->picker.search",
		"ctrl+n->list.down", "ctrl+p->list.up", "ctrl+s->text.submitAccept", "ctrl+enter->text.submitAccept",
		"ctrl+a->terminal.leader", "f->theme.cycleFocus",
		"l->graph.moveRight", "right->graph.moveRight", "h->graph.moveLeft", "left->graph.moveLeft",
		"j->graph.moveDown", "down->graph.moveDown", "k->graph.moveUp", "up->graph.moveUp",
		"+->graph.depthInc", "=->graph.depthInc", "-->graph.depthDec", "_->graph.depthDec",
		"enter->graph.activate", "backspace->graph.back", "u->graph.unpin", "x->graph.unpin",
		"0->graph.resetFocus", "o->graph.openFocused", "S->graph.openFocused", "R->graph.relate", "e->graph.openFocused",
		"y->approval.allowOnce", "a->approval.allowAlways", "d->approval.deny", "n->approval.deny",
		"f->approval.feedback", "c->approval.feedback",
		"1->approval.chooseOption", "2->approval.chooseOption", "3->approval.chooseOption", "4->approval.chooseOption",
		"o->approval.jumpPane", "H->approval.cycleScope",
		"y->approval.allowOnce", "a->approval.allowAlways", "d->approval.deny", "n->approval.deny",
		"f->approval.feedback", "c->approval.feedback",
		"1->approval.chooseOption", "2->approval.chooseOption", "3->approval.chooseOption", "4->approval.chooseOption",
		"o->approval.jumpPane", "H->approval.cycleScope",
		"P->work.pickScope", "g P->work.toggleLanesScope", "enter->outline.createInline",
		"ctrl+k->region.focusUp", "ctrl+j->region.focusDown", "ctrl+h->region.focusLeft", "ctrl+l->region.focusRight",
		"m->collection.toggleSelect", "V->collection.toggleSelectAll", "Q->work.dispatch",
		"ctrl+s->text.submit", "esc->text.cancel", "class:any->text.captureKey",
		"class:any->bindingMatrix.change", "esc->bindingMatrix.change",
		"class:any->bindingMatrix.change", "esc->bindingMatrix.change",
		"i->text.enterInsert", "a->text.append", "I->text.insertStart", "A->text.appendEnd",
		"j->promptFeed.stepDown", "down->promptFeed.stepDown",
		"k->promptFeed.stepUp", "up->promptFeed.stepUp",
		"h->text.charBack", "left->text.charBack", "l->text.charForward", "right->text.charForward",
		"w->text.wordForward", "b->text.wordBack", "0->text.lineStart", "$->text.lineEnd",
		"g g->promptFeed.top", "G->promptFeed.bottom", "x->text.deleteForward", "u->text.undo",
		"enter->text.submit", "tab->page.focusNext", "shift+tab->page.focusPrev", "ctrl+s->promptFeed.submit",
		"alt+a->attachment.fromClipboard", "alt+f->attachment.fromFile", "g @->attachment.fromFile",
		"enter->query.activateControl", "space->query.activateControl",
		"l->list.down", "right->list.down", "h->list.up", "left->list.up",
		"j->promptFeed.stepDown", "down->promptFeed.stepDown", "k->promptFeed.stepUp", "up->promptFeed.stepUp",
		"g g->promptFeed.top", "G->promptFeed.bottom",
		"tab->list.down", "shift+tab->list.up", "X->promptFeed.clearFilters", "M->promptFeed.toggleViewMode",
		"h->list.up", "left->list.up", "l->list.down", "right->list.down",
		"space->promptFeed.removeActiveFilter", "enter->promptFeed.removeActiveFilter", "x->promptFeed.removeActiveFilter", "backspace->promptFeed.removeActiveFilter",
		"k->promptFeed.stepUp", "up->promptFeed.stepUp", "j->promptFeed.stepDown", "down->promptFeed.stepDown",
		"g g->promptFeed.top", "G->promptFeed.bottom", "X->promptFeed.clearFilters",
		"k->list.up", "k->promptFeed.stepUp", "up->list.up", "up->promptFeed.stepUp",
		"j->list.down", "j->promptFeed.stepDown", "down->list.down", "down->promptFeed.stepDown",
		"g g->promptFeed.top", "G->promptFeed.bottom", "*->record.star", "i->promptFeed.enterDotMode",
		"space->promptFeed.flipCard", "f->promptFeed.flipCard", "enter->promptFeed.flipCard",
		"r->turn.continue", "c->turn.continue", "s->turn.steer", "v->turn.viewTerminal",
		"e->turn.renamePane", "t->turn.tag", "A->turn.assignTask", "a->turn.archive", "m->turn.mark", "u->turn.toggleRead",
		"<->promptFeed.prevPage", ">->promptFeed.nextPage", "M->promptFeed.toggleViewMode",
		"h->promptFeed.paneTurnStep", "left->promptFeed.paneTurnStep", "l->promptFeed.paneTurnStep", "right->promptFeed.paneTurnStep",
		"h->promptFeed.paneTurnStep", "left->promptFeed.paneTurnStep", "l->promptFeed.paneTurnStep", "right->promptFeed.paneTurnStep", "0->promptFeed.paneTurnStep",
		"esc->promptFeed.exitDotMode", "ctrl+[->promptFeed.exitDotMode",
		"l->promptFeed.nextDot", "right->promptFeed.nextDot", "j->promptFeed.nextDot", "down->promptFeed.nextDot", "tab->promptFeed.nextDot",
		"h->promptFeed.prevDot", "left->promptFeed.prevDot", "k->promptFeed.prevDot", "up->promptFeed.prevDot", "shift+tab->promptFeed.prevDot",
		".->dot.pickAction", "enter->dot.open", "o->dot.open", "O->dot.openBrowser", "R->dot.reveal", "y->dot.copyTarget", "u->dot.toggleRead",
		"space->promptFeed.flipCard", "f->promptFeed.flipCard",
		"enter->promptFeed.activatePagination", "space->promptFeed.activatePagination",
		"h->list.up", "left->list.up", "l->list.down", "right->list.down",
		"<->promptFeed.prevPage", ">->promptFeed.nextPage",
		"k->promptFeed.stepUp", "up->promptFeed.stepUp", "j->promptFeed.stepDown", "down->promptFeed.stepDown",
		"g g->promptFeed.top", "G->promptFeed.bottom",
		"shift+tab->page.focusPrev", "tab->page.focusNext",
		"esc->ui.run", "ctrl+[->ui.run", "f->ui.run",
		"j->promptCard.scroll", "down->promptCard.scroll", "k->promptCard.scroll", "up->promptCard.scroll",
		"ctrl+d->promptCard.scroll", "pgdn->promptCard.scroll", "pgdown->promptCard.scroll",
		"ctrl+u->promptCard.scroll", "pgup->promptCard.scroll",
		"g g->promptCard.scroll", "G->promptCard.scroll",
		"tab->promptCard.nextDot", "l->promptCard.nextDot", "right->promptCard.nextDot", "n->promptCard.nextDot",
		"shift+tab->promptCard.prevDot", "h->promptCard.prevDot", "left->promptCard.prevDot", "p->promptCard.prevDot",
		"enter->dot.open", "o->dot.open", ".->dot.pickAction", "O->dot.openBrowser", "R->dot.reveal", "y->dot.copyTarget", "*->turn.star",
		"c->turn.continue", "r->turn.continue", "s->turn.steer", "v->turn.viewTerminal",
		"e->turn.renamePane", "t->turn.tag", "A->turn.assignTask", "a->turn.archive", "m->turn.mark", "u->dot.toggleRead",
		"H->promptFeed.paneTurnStep", "L->promptFeed.paneTurnStep", "H->promptFeed.paneTurnStep", "L->promptFeed.paneTurnStep", "0->promptFeed.paneTurnStep",
		"i->text.enterInsert", "a->text.append", "I->text.insertStart", "A->text.appendEnd",
		"h->text.charBack", "left->text.charBack", "l->text.charForward", "right->text.charForward",
		"j->text.lineDown", "down->text.lineDown", "k->text.lineUp", "up->text.lineUp",
		"w->text.wordForward", "b->text.wordBack", "0->text.lineStart", "$->text.lineEnd",
		"x->text.deleteForward", "u->text.undo", "enter->text.submit", "ctrl+s->promptReply.submit",
		"alt+a->attachment.fromClipboard", "alt+f->attachment.fromFile", "g @->attachment.fromFile",
		"esc->page.close", "ctrl+[->page.close",
	}
	wantBound(t, captures, slices.Concat(before,
		readline, lineBreaks, // Query terms.
		readline, lineBreaks, // Query pattern.
		readline, []string{"alt+y->text.yank"}, lineBreaks, // Option filter.
		lineBreaks, after)...)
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

	rule := values.BindingRule{
		Mode: "browse", Keys: []string{"x"}, Verb: "list.clear", Args: values.Args{"confirm": true},
		AwaitChar: true, Priority: 10, OverlayIfSetting: "custom.overlayKeys",
	}
	res, err := e.ForNoun("list").Bind(rule) // the profile fills in its own kind
	if err != nil {
		t.Fatal(err)
	}
	if res.Rev() != 1 || e.Rev() != 1 {
		t.Errorf("revision after Bind = %d (engine %d), want 1", res.Rev(), e.Rev())
	}
	rec := res.Record()
	if rec.Kind() != BindingKind || rec.Raw()["nounKind"] != "list" || rec.Raw()["verb"] != "list.clear" || rec.Raw()["awaitChar"] != true || rec.Raw()["priority"] != 10 {
		t.Errorf("saved record = %v %v", rec.Ref(), rec.Raw())
	}
	if !slices.Contains(res.ChangedFields(), "verb") {
		t.Errorf("changed fields = %v", res.ChangedFields())
	}
	if rec.Field("overlayIfSetting").DisplayText() != rule.OverlayIfSetting || !slices.Contains(res.ChangedFields(), "overlayIfSetting") {
		t.Errorf("overlay setting property = %v, changed fields = %v", rec.Raw()["overlayIfSetting"], res.ChangedFields())
	}

	last := func(rules []values.BindingRule) values.BindingRule { return rules[len(rules)-1] }
	if got := last(e.ForNoun("list").Bindings("browse")); got.Verb != "list.clear" || got.Args["confirm"] != true || !got.AwaitChar || got.Priority != 10 {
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

func TestOFAMBindingsHaveNoCollisions(t *testing.T) {
	rules, err := seedBindings()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		mode string
		keys []string
		verb string
	}{
		{"", []string{"g", "E"}, "app.openOfam"},
		{"ofam-tools", []string{"I"}, "ofam.install"},
		{"ofam-tools", []string{"r"}, "ofam.refresh"},
	} {
		var found []string
		for _, rule := range rules {
			if !slices.Equal(rule.Keys, want.keys) {
				continue
			}
			if want.mode == "" || rule.Mode == want.mode || rule.Mode == "browse" || rule.NounKind == "screen" {
				found = append(found, rule.Verb)
			}
		}
		if !slices.Equal(found, []string{want.verb}) {
			t.Errorf("%s %v has owners %v", want.mode, want.keys, found)
		}
	}
}

func TestOpenMemoizationAndConcurrentAccess(t *testing.T) {
	t.Parallel()
	e := newEngine(t)

	// First Open populates the memoized snapshot for rev 0.
	snap0 := e.Open()
	if !e.openValid || e.openRev != 0 {
		t.Fatalf("expected Open to memoize rev 0, got valid=%v rev=%d", e.openValid, e.openRev)
	}
	if _, ok := snap0.Verb("widget.ping"); ok {
		t.Fatal("unexpected widget.ping in rev 0")
	}

	// RegisterVerb invalidates the memoized snapshot while leaving snap0 isolated.
	if _, err := e.RegisterVerb(values.VerbSpec{ID: "widget.ping", Description: "ping"}); err != nil {
		t.Fatal(err)
	}
	if e.openValid {
		t.Fatal("RegisterVerb did not invalidate memoized snapshot")
	}
	if _, ok := snap0.Verb("widget.ping"); ok {
		t.Fatal("rev 0 snapshot saw verb added at rev 1")
	}
	snap1 := e.Open()
	if _, ok := snap1.Verb("widget.ping"); !ok {
		t.Fatal("rev 1 Open did not see widget.ping")
	}
	if v, ok := e.ForNoun("widget").Verb("ping"); !ok || v.ID != "widget.ping" {
		t.Fatalf("ForNoun(widget).Verb(ping) = %+v, %v", v, ok)
	}

	// A forked engine and a freshly created engine stay completely isolated.
	forked := e.fork()
	if _, err := forked.Bind(values.BindingRule{NounKind: "widget", Mode: "normal", Keys: []string{"p"}, Verb: "widget.ping"}); err != nil {
		t.Fatal(err)
	}
	if got := bound(e.Open().Noun("widget").Bindings("normal")); len(got) != 0 {
		t.Fatalf("forked Bind leaked into parent: %v", got)
	}
	fresh := New()
	if _, ok := fresh.Open().Verb("widget.ping"); ok {
		t.Fatal("RegisterVerb leaked into cached default engine")
	}

	// Concurrent Open/ForNoun readers alongside Bind/Unbind/RegisterVerb writers under -race.
	var wg sync.WaitGroup
	for r := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 80 {
				c := e.Open()
				_ = c.Noun("widget").Bindings("normal")
				_ = c.CaptureBindings()
				_ = e.ForNoun("widget").Bindings("normal")
				_ = fmt.Sprintf("%d-%d", id, i)
			}
		}(r)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 40 {
			rule := values.BindingRule{NounKind: "widget", Mode: "normal", Keys: []string{"k", fmt.Sprint(i % 5)}, Verb: "widget.ping"}
			_, _ = e.Bind(rule)
			if i%3 == 0 {
				_, _ = e.Unbind(rule)
			}
		}
	}()
	wg.Wait()
}

func TestBindUnbindOrderAndIndexConsistency(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	r1 := values.BindingRule{NounKind: "widget", Mode: "normal", Keys: []string{"a"}, Verb: "widget.one"}
	r2 := values.BindingRule{NounKind: "widget", Mode: "normal", Keys: []string{"b"}, Verb: "widget.two"}
	r3 := values.BindingRule{NounKind: "widget", Mode: "normal", Keys: []string{"c"}, Verb: "widget.three"}
	for _, r := range []values.BindingRule{r1, r2, r3} {
		if _, err := e.Bind(r); err != nil {
			t.Fatal(err)
		}
	}
	wantBound(t, e.ForNoun("widget").Bindings("normal"), "a->widget.one", "b->widget.two", "c->widget.three")

	// Unbind middle rule and verify trailing indices shift cleanly.
	if _, err := e.Unbind(r2); err != nil {
		t.Fatal(err)
	}
	wantBound(t, e.ForNoun("widget").Bindings("normal"), "a->widget.one", "c->widget.three")

	// Rebind r3 in place after shift.
	r3Updated := r3
	r3Updated.Verb = "widget.three.v2"
	if _, err := e.Bind(r3Updated); err != nil {
		t.Fatal(err)
	}
	wantBound(t, e.ForNoun("widget").Bindings("normal"), "a->widget.one", "c->widget.three.v2")

	// Unbind remaining rules and re-add r2.
	if _, err := e.Unbind(r1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Bind(r2); err != nil {
		t.Fatal(err)
	}
	wantBound(t, e.ForNoun("widget").Bindings("normal"), "c->widget.three.v2", "b->widget.two")
}
