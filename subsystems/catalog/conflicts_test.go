package catalog

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func hasConflict(conflicts []BindingConflict, kind ConflictKind, peerID string) bool {
	for _, c := range conflicts {
		if c.Kind == kind && (peerID == "" || c.PeerRuleID == peerID) {
			return true
		}
	}
	return false
}

func TestAnalyzeRulesExactCollisionsAndGuards(t *testing.T) {
	t.Parallel()
	verbs := []values.VerbSpec{
		{ID: "task.archive", NounKind: "task", Method: "archive"},
		{ID: "task.assign", NounKind: "task", Method: "assign"},
		{ID: "task.confirmArchive", NounKind: "task", Method: "confirmArchive"},
		{ID: "task.edit", NounKind: "task", Method: "edit"},
	}

	// Duplicate exact rules collide.
	r1 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"a"}, Verb: "task.archive"}
	r2 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"a"}, Verb: "task.assign"}

	// Overlapping non-complementary when guards on same slot collide.
	w1 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"e"}, Verb: "task.edit", When: "facts.focused"}
	w2 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"e"}, Verb: "task.assign", When: "facts.selected"}

	// Complementary when guards do NOT collide.
	cw1 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"t"}, Verb: "task.edit", When: "facts.ready"}
	cw2 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"t"}, Verb: "task.assign", When: "!facts.ready"}

	// Complementary ifSetting guards do NOT collide.
	cs1 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"d"}, Verb: "task.confirmArchive", IfSetting: "record.confirmArchive"}
	cs2 := values.BindingRule{NounKind: "task", Mode: "browse", Keys: []string{"d"}, Verb: "task.archive", IfSetting: "!record.confirmArchive"}

	got := AnalyzeRules([]values.BindingRule{r1, r2, w1, w2, cw1, cw2, cs1, cs2}, verbs)

	if !hasConflict(got[RuleID(r1)], ConflictExactCollision, RuleID(r2)) {
		t.Errorf("expected exact collision on r1, got %+v", got[RuleID(r1)])
	}
	if !hasConflict(got[RuleID(w1)], ConflictExactCollision, RuleID(w2)) {
		t.Errorf("expected exact collision on w1, got %+v", got[RuleID(w1)])
	}
	if !hasConflict(got[RuleID(w2)], ConflictExactCollision, RuleID(w1)) {
		t.Errorf("expected exact collision on w2, got %+v", got[RuleID(w2)])
	}
	if len(got[RuleID(cw1)]) != 0 || len(got[RuleID(cw2)]) != 0 {
		t.Errorf("complementary when guards should not collide: %+v / %+v", got[RuleID(cw1)], got[RuleID(cw2)])
	}
	if len(got[RuleID(cs1)]) != 0 || len(got[RuleID(cs2)]) != 0 {
		t.Errorf("complementary ifSetting guards should not collide: %+v / %+v", got[RuleID(cs1)], got[RuleID(cs2)])
	}
}

func TestAnalyzeRulesShadowing(t *testing.T) {
	t.Parallel()
	verbs := []values.VerbSpec{
		{ID: "region.next", NounKind: "region", Method: "next"},
		{ID: "list.down", NounKind: "list", Method: "down"},
		{ID: "text.historyNext", NounKind: "text", Method: "historyNext"},
		{ID: "text.adjust", NounKind: "text", Method: "adjust"},
		{ID: "text.backspace", NounKind: "text", Method: "backspace"},
		{ID: "record.open", NounKind: "record", Method: "open"},
		{ID: "file.open", NounKind: "file", Method: "open"},
		{ID: "pane.archiveLive", NounKind: "pane", Method: "archiveLive"},
		{ID: "record.archive", NounKind: "record", Method: "archive"},
	}

	// Mode-specific shadows mode-agnostic on same noun.
	modeAgnostic := values.BindingRule{NounKind: "region", Mode: "", Keys: []string{"j"}, Verb: "region.next"}
	modeSpecific := values.BindingRule{NounKind: "region", Mode: "browse", Keys: []string{"j"}, Verb: "list.down"}

	// Capture shadows non-capture on same noun+mode when winner has no when guard.
	nonCap := values.BindingRule{NounKind: "text", Mode: "insert", Keys: []string{"ctrl+n"}, Verb: "text.historyNext"}
	capRule := values.BindingRule{NounKind: "text", Mode: "insert", Keys: []string{"ctrl+n"}, Verb: "list.down", Capture: true}

	// Guarded capture rule does NOT unconditionally shadow unguarded non-capture rule.
	guardedCap := values.BindingRule{NounKind: "text", Mode: "insert", Keys: []string{"backspace"}, Verb: "text.adjust", When: "facts.inputEmpty", Capture: true}
	baseBS := values.BindingRule{NounKind: "text", Mode: "insert", Keys: []string{"backspace"}, Verb: "text.backspace"}

	// Specific noun shadows wildcard "*" without when differentiation.
	wildOpen := values.BindingRule{NounKind: "*", Mode: "", Keys: []string{"enter"}, Verb: "record.open"}
	fileOpen := values.BindingRule{NounKind: "file", Mode: "", Keys: []string{"enter"}, Verb: "file.open"}

	// Specific noun WITH when guard does NOT unconditionally shadow wildcard "*".
	wildArchive := values.BindingRule{NounKind: "*", Mode: "", Keys: []string{"a"}, Verb: "record.archive"}
	paneArchive := values.BindingRule{NounKind: "pane", Mode: "", Keys: []string{"a"}, Verb: "pane.archiveLive", When: "facts.liveProcess"}

	// Mode-agnostic rule with exceptModes excluding winner's mode is NOT shadowed.
	exemptBase := values.BindingRule{NounKind: "region", Mode: "", Keys: []string{"k"}, Verb: "region.next", ExceptModes: []string{"paint"}}
	paintRule := values.BindingRule{NounKind: "region", Mode: "paint", Keys: []string{"k"}, Verb: "list.down"}

	got := AnalyzeRules([]values.BindingRule{
		modeAgnostic, modeSpecific,
		nonCap, capRule,
		guardedCap, baseBS,
		wildOpen, fileOpen,
		wildArchive, paneArchive,
		exemptBase, paintRule,
	}, verbs)

	if !hasConflict(got[RuleID(modeAgnostic)], ConflictShadowed, RuleID(modeSpecific)) {
		t.Errorf("expected mode-agnostic rule to be shadowed by mode-specific rule, got %+v", got[RuleID(modeAgnostic)])
	}
	if !hasConflict(got[RuleID(nonCap)], ConflictShadowed, RuleID(capRule)) {
		t.Errorf("expected non-capture rule to be shadowed by capture rule, got %+v", got[RuleID(nonCap)])
	}
	if hasConflict(got[RuleID(baseBS)], ConflictShadowed, RuleID(guardedCap)) {
		t.Errorf("when-guarded capture rule should not shadow unguarded rule, got %+v", got[RuleID(baseBS)])
	}
	if !hasConflict(got[RuleID(wildOpen)], ConflictShadowed, RuleID(fileOpen)) {
		t.Errorf("expected wildcard rule to be shadowed by specific noun rule, got %+v", got[RuleID(wildOpen)])
	}
	if hasConflict(got[RuleID(wildArchive)], ConflictShadowed, RuleID(paneArchive)) {
		t.Errorf("when-guarded specific noun rule should not shadow wildcard rule, got %+v", got[RuleID(wildArchive)])
	}
	if len(got[RuleID(exemptBase)]) != 0 {
		t.Errorf("exceptModes-excluded rule should not be shadowed, got %+v", got[RuleID(exemptBase)])
	}
}

func TestAnalyzeRulesReservedDanglingAndUnbound(t *testing.T) {
	t.Parallel()
	verbs := []values.VerbSpec{
		{ID: "screen.prevTab", NounKind: "screen", Method: "prevTab"},
		{ID: "screen.nextTab", NounKind: "screen", Method: "nextTab"},
		{ID: "page.prev", NounKind: "page", Method: "prev"},
		{ID: "page.next", NounKind: "page", Method: "next"},
		{ID: "app.help", NounKind: "app", Method: "help"},
		{ID: "custom.action", NounKind: "custom", Method: "action"},
	}

	validPrev := values.BindingRule{NounKind: "screen", Keys: []string{"["}, Verb: "screen.prevTab"}
	validNext := values.BindingRule{NounKind: "screen", Keys: []string{"]"}, Verb: "screen.nextTab"}
	validGPrev := values.BindingRule{NounKind: "screen", Keys: []string{"g", "["}, Verb: "page.prev"}
	validGNext := values.BindingRule{NounKind: "screen", Keys: []string{"g", "]"}, Verb: "page.next"}
	validHelp := values.BindingRule{NounKind: "app", Keys: []string{"?"}, Verb: "app.help"}

	badLBracket := values.BindingRule{NounKind: "region", Mode: "bad", Keys: []string{"["}, Verb: "custom.action"}
	badRBracket := values.BindingRule{NounKind: "region", Mode: "bad", Keys: []string{"]"}, Verb: "custom.action"}
	badGBracket := values.BindingRule{NounKind: "region", Mode: "bad", Keys: []string{"g", "["}, Verb: "custom.action"}
	badQuestion := values.BindingRule{NounKind: "region", Mode: "bad", Keys: []string{"?"}, Verb: "custom.action"}

	dangling := values.BindingRule{NounKind: "region", Mode: "bad", Keys: []string{"Z"}, Verb: "no.suchVerb"}
	unbound := values.BindingRule{NounKind: "region", Mode: "unbind-test", Keys: []string{"?"}, Verb: "no.suchVerb", Unbind: true}

	got := AnalyzeRules([]values.BindingRule{
		validPrev, validNext, validGPrev, validGNext, validHelp,
		badLBracket, badRBracket, badGBracket, badQuestion,
		dangling, unbound,
	}, verbs)

	for _, okRule := range []values.BindingRule{validPrev, validNext, validGPrev, validGNext, validHelp} {
		if hasConflict(got[RuleID(okRule)], ConflictReservedKey, "") {
			t.Errorf("valid reserved binding %+v flagged as reserved_key: %+v", okRule, got[RuleID(okRule)])
		}
		if hasConflict(got[RuleID(okRule)], ConflictDanglingVerb, "") {
			t.Errorf("valid verb on %+v flagged as dangling: %+v", okRule, got[RuleID(okRule)])
		}
	}

	for _, bad := range []values.BindingRule{badLBracket, badRBracket, badGBracket, badQuestion} {
		cs := got[RuleID(bad)]
		if !hasConflict(cs, ConflictReservedKey, "") {
			t.Errorf("expected reserved_key on %+v, got %+v", bad, cs)
		}
		if HighestSeverity(cs) != SeverityError {
			t.Errorf("HighestSeverity(%+v) = %q, want %q", bad.Keys, HighestSeverity(cs), SeverityError)
		}
	}

	if !hasConflict(got[RuleID(dangling)], ConflictDanglingVerb, "") {
		t.Errorf("expected dangling_verb on %+v, got %+v", dangling, got[RuleID(dangling)])
	}

	ub := got[RuleID(unbound)]
	if !hasConflict(ub, ConflictUnbound, "") {
		t.Errorf("expected unbound info on %+v, got %+v", unbound, ub)
	}
	if hasConflict(ub, ConflictReservedKey, "") || hasConflict(ub, ConflictDanglingVerb, "") {
		t.Errorf("unbind rule should not trigger reserved_key or dangling_verb: %+v", ub)
	}
	if HighestSeverity(ub) != SeverityInfo {
		t.Errorf("HighestSeverity(unbound) = %q, want %q", HighestSeverity(ub), SeverityInfo)
	}
}

func TestHighestSeverity(t *testing.T) {
	t.Parallel()
	if got := HighestSeverity(nil); got != "" {
		t.Errorf("empty = %q, want empty", got)
	}
	if got := HighestSeverity([]BindingConflict{{Severity: SeverityInfo}}); got != SeverityInfo {
		t.Errorf("info = %q, want info", got)
	}
	if got := HighestSeverity([]BindingConflict{{Severity: SeverityInfo}, {Severity: SeverityWarning}}); got != SeverityWarning {
		t.Errorf("info+warning = %q, want warning", got)
	}
	if got := HighestSeverity([]BindingConflict{{Severity: SeverityWarning}, {Severity: SeverityError}, {Severity: SeverityInfo}}); got != SeverityError {
		t.Errorf("mixed = %q, want error", got)
	}
}

func TestAnalyzeConflictsOnCatalogSnapshotAndLiveCatalog(t *testing.T) {
	t.Parallel()
	cat := New()
	if _, err := cat.Writer().Bind(values.BindingRule{
		NounKind: "widget",
		Mode:     "browse",
		Keys:     []string{"Q"},
		Verb:     "widget.missing",
	}); err != nil {
		t.Fatal(err)
	}

	live := cat.AnalyzeConflicts()
	danglingID := RuleID(values.BindingRule{NounKind: "widget", Mode: "browse", Keys: []string{"Q"}})
	if !hasConflict(live[danglingID], ConflictDanglingVerb, "") {
		t.Errorf("live AnalyzeConflicts missed custom-noun dangling verb %q: %+v", danglingID, live[danglingID])
	}

	// Default catalog snapshot must analyze cleanly with zero exact collisions and zero dangling verbs.
	snap := New().Open()
	diag := AnalyzeConflicts(snap)
	var exact, dangling, unbound []string
	for id, list := range diag {
		for _, c := range list {
			switch c.Kind {
			case ConflictExactCollision:
				exact = append(exact, id+": "+c.Summary)
			case ConflictDanglingVerb:
				dangling = append(dangling, id+": "+c.Summary)
			case ConflictUnbound:
				unbound = append(unbound, id)
			}
		}
	}
	if len(exact) != 0 {
		t.Errorf("default catalog has unexpected exact collisions: %v", exact)
	}
	if len(dangling) != 0 {
		t.Errorf("default catalog has unexpected dangling verbs: %v", dangling)
	}
	if len(unbound) < 2 {
		t.Errorf("expected default catalog unbound markers, got %v", unbound)
	}
	for _, keys := range [][]string{{"?"}, {"["}, {"]"}} {
		id := RuleID(values.BindingRule{NounKind: "region", Mode: "designer", Keys: keys})
		if slices.ContainsFunc(diag[id], func(c BindingConflict) bool { return c.Kind == ConflictReservedKey }) {
			t.Errorf("legacy designer %v reserved-key binding should be removed: %+v", keys, diag[id])
		}
	}
	if _, err := cat.Writer().Bind(values.BindingRule{
		NounKind: "region",
		Mode:     "custom-probe",
		Keys:     []string{"?"},
		Verb:     "designer.probe",
	}); err != nil {
		t.Fatal(err)
	}
	reservedDiag := AnalyzeConflicts(cat.Open())
	if !slices.ContainsFunc(reservedDiag[RuleID(values.BindingRule{NounKind: "region", Mode: "custom-probe", Keys: []string{"?"}})], func(c BindingConflict) bool {
		return c.Kind == ConflictReservedKey
	}) {
		t.Error("snapshot AnalyzeConflicts did not flag reserved ? key")
	}
}

func TestAnalyzeRulesPriority(t *testing.T) {
	high := values.BindingRule{NounKind: "list", Mode: "browse", Keys: []string{"j"}, Verb: "list.down", Priority: 10}
	low := values.BindingRule{NounKind: "list", Mode: "browse", Keys: []string{"j"}, Verb: "list.up", When: "facts.ready"}
	verbs := []values.VerbSpec{{ID: "list.down"}, {ID: "list.up"}}
	got := AnalyzeRules([]values.BindingRule{low, high}, verbs)
	if hasConflict(got[RuleID(low)], ConflictExactCollision, RuleID(high)) || !hasConflict(got[RuleID(low)], ConflictShadowed, RuleID(high)) {
		t.Fatalf("priority diagnostic=%+v", got)
	}
}
