package values

import (
	"fmt"
	"slices"
	"strings"
)

// ConfiguredGroups assembles labelled groups over the set and independently
// configured collections. Related sources provide their current subject as
// the route ref so relative items can use that subject.
func (s SourceConfig) ConfiguredGroups(set RecordSet, route Route, reader GraphReader, settings ...SettingsReader) ([]Group, error) {
	var current SettingsReader
	if len(settings) > 0 {
		current = settings[0]
	}
	return s.configuredGroups(set, route, reader, 1, nil, nil, current)
}

func (s SourceConfig) configuredGroups(set RecordSet, route Route, reader GraphReader, subjectCount int, paneFilter map[Ref]bool, targetRecords []Record, settings SettingsReader) ([]Group, error) {
	var groups []Group
	specs := slices.Clone(s.Groups)
	if s.IncludeOtherRelated && reader != nil && !set.Empty() {
		nouns, err := reader.Query(QuerySpec{Kind: "noun", SortBy: "id"})
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, spec := range specs {
			if len(spec.Related) > 0 {
				seen[spec.Related[len(spec.Related)-1]] = true
			}
		}
		for _, noun := range nouns.Items() {
			kind := noun.NamedKind()
			if kind == "" || seen[kind] {
				continue
			}
			label := noun.Field("plural").DisplayText()
			if label == "" {
				label = noun.Title()
			}
			specs = append(specs, GroupConfig{Label: label, Related: []string{kind}, Recent: "updatedAt", Limit: s.OtherRelatedLimit, LimitSetting: s.OtherRelatedLimitSetting})
			seen[kind] = true
		}
	}
	relatedScope := set
	if len(s.ScopeKinds) > 0 && reader != nil && !set.Empty() {
		var err error
		relatedScope, err = relatedScopeGraph(set.WithReader(reader), s.ScopeKinds, s.ScopeFields)
		if err != nil {
			return nil, err
		}
	}
	if len(s.Via) > 0 {
		relatedScope = s.relatedThrough(relatedScope)
	}
	for i, spec := range specs {
		scope := set
		if !spec.SubjectOnly && len(spec.Related) > 0 {
			scope = relatedScope
		}
		rows, err := s.groupRowsScoped(spec, scope, route, reader, subjectCount, paneFilter, targetRecords)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", spec.Label, err)
		}
		if s.IncludeOtherRelated && route.Ref != nil {
			rows = excludeRef(rows, *route.Ref)
		}
		if spec.Recent != "" {
			rows = rows.SortBy(spec.Recent, true)
		}
		rows = s.CollapseDuplicates(rows, settings)
		dedupe := spec.Dedupe
		if spec.DedupeSetting != "" && settings != nil {
			dedupe = settings.Bool(spec.DedupeSetting, spec.Dedupe)
		}
		if dedupe {
			rows = dedupeConsecutiveTurns(rows)
		}
		limit := spec.Limit
		if settings != nil && spec.LimitSetting != "" {
			limit = settings.Int(spec.LimitSetting, limit)
		}
		if limit > 0 {
			rows = rows.window(0, limit).WithFields(rows.AllFields())
		}
		if spec.GroupBy != "" {
			for _, group := range rows.GroupBy(spec.GroupBy) {
				group.tone = spec.Tone
				if group.Label == "(none)" && spec.EmptyGroupLabel != "" {
					group = group.Rename(spec.EmptyGroupLabel)
				}
				groups = append(groups, group.Rename(strings.TrimPrefix(spec.Label+" · "+group.Label, " · ")))
			}
		} else if !rows.Empty() || (i < len(s.Groups) && (s.From != SourceRelated || s.Sections != nil)) {
			group := NewGroup(spec.Label, rows)
			group.tone = spec.Tone
			groups = append(groups, group)
		}
	}
	return groups, nil
}

func (s SourceConfig) groupRows(spec GroupConfig, set RecordSet, route Route, reader GraphReader) (RecordSet, error) {
	return s.groupRowsScoped(spec, set, route, reader, 1, nil, nil)
}

func (s SourceConfig) groupRowsScoped(spec GroupConfig, set RecordSet, route Route, reader GraphReader, subjectCount int, paneFilter map[Ref]bool, targetRecords []Record) (RecordSet, error) {
	if len(paneFilter) > 0 && slices.Contains(spec.Related, "pane") && spec.ScopeProperty == "" && spec.Query == nil && len(spec.Items) == 0 {
		rows := NewRecordSet(targetRecords, reader)
		rows = spec.refine(rows)
		if s.From == SourceRelated {
			rows = s.Refine(rows)
		}
		return rows, nil
	}
	source := set
	if spec.SubjectOnly {
		source = set.window(0, max(1, subjectCount))
	}
	rows, err := spec.rows(source, route, reader)
	if err != nil {
		return RecordSet{}, err
	}
	if s.From == SourceRelated {
		rows = s.Refine(rows)
	}
	if len(paneFilter) > 0 {
		rows = filterByTargetedPanes(rows, paneFilter, spec.ScopeProperty)
	} else if spec.ScopeProperty != "" && route.Ref != nil {
		rows = rows.Where(spec.ScopeProperty, *route.Ref)
	}
	if route.Ref != nil && route.Ref.Kind == "task" && slices.Contains(spec.Related, "task") {
		rows = excludeRef(rows, *route.Ref)
	}
	return rows, nil
}

func excludeRef(set RecordSet, excluded Ref) RecordSet {
	var out []Record
	for _, rec := range set.Items() {
		if rec.Ref() != excluded {
			out = append(out, rec)
		}
	}
	return NewRecordSet(out, set.reader).WithFields(set.AllFields())
}

func filterByTargetedPanes(set RecordSet, paneFilter map[Ref]bool, scopeProperty string) RecordSet {
	var out []Record
	for _, rec := range set.Items() {
		if scopeProperty != "" {
			ref, ok := rec.Field(scopeProperty).AsRef()
			if !ok || !paneFilter[ref] {
				continue
			}
		} else if paneRef, ok := rec.Field("pane").AsRef(); ok && !paneFilter[paneRef] {
			continue
		}
		out = append(out, rec)
	}
	return NewRecordSet(out, set.reader).WithFields(set.AllFields())
}

// HasRelatedRecords reports whether subject has any related records in this
// source's configured relation groups or target kind.
func (s SourceConfig) HasRelatedRecords(subject Record, route Route, reader GraphReader) bool {
	if reader == nil || subject.Ref().IsZero() {
		return false
	}
	records := []Record{subject}
	if len(s.ScopeKinds) == 0 {
		records = s.scopeRecords(subject, reader)
	}
	set := NewRecordSet(records, reader)
	if len(s.Groups) > 0 || s.IncludeOtherRelated {
		ref := subject.Ref()
		route.Ref = &ref
		if len(s.ScopeKinds) > 0 || len(s.Via) > 0 || s.IncludeOtherRelated {
			groups, err := s.configuredGroups(set, route, reader, 1, nil, nil, nil)
			return err == nil && slices.ContainsFunc(groups, func(group Group) bool { return !group.Items.Empty() })
		}
		for _, spec := range s.Groups {
			if len(spec.Related) == 0 {
				continue
			}
			rows, err := s.groupRows(spec, set, route, reader)
			if err == nil && !rows.Empty() {
				return true
			}
		}
		return false
	}
	if s.Kind == "" {
		return false
	}
	if len(s.Via) > 0 && len(s.ViaWhere) > 0 {
		return !s.relatedRows(set).Empty()
	}
	related, err := reader.Related(subject.Ref(), s.Kind)
	return err == nil && len(related) > 0
}

func (g GroupConfig) rows(set RecordSet, route Route, reader GraphReader) (RecordSet, error) {
	var err error
	switch {
	case g.Query != nil:
		set, err = reader.Query(*g.Query)
	case len(g.Items) != 0:
		set = NewRecordSet(g.routeItems(route), reader)
	case len(g.Related) != 0:
		set = set.Related(g.Related...)
	}
	return g.refine(set), err
}

func (s SourceConfig) relatedThrough(set RecordSet) RecordSet {
	records := set.Items()
	seen := make(map[Ref]bool, len(records))
	for _, rec := range records {
		seen[rec.Ref()] = true
	}
	for _, rec := range set.Related(s.Via...).Items() {
		if !seen[rec.Ref()] {
			records = append(records, rec)
			seen[rec.Ref()] = true
		}
	}
	return NewRecordSet(records, set.reader)
}

func (s SourceConfig) relatedRows(set RecordSet) RecordSet {
	if len(s.ViaWhere) == 0 {
		return s.relatedThrough(set).Related(s.Kind)
	}
	direct := set.Related(s.Kind)
	rows := direct.Items()
	seen := make(map[Ref]bool, len(rows))
	for _, row := range rows {
		seen[row.Ref()] = true
	}
	through := refineWhere(set.Related(s.Via...).Related(s.Kind), s.ViaWhere)
	for _, row := range through.Items() {
		if !seen[row.Ref()] {
			rows = append(rows, row)
		}
	}
	return NewRecordSet(rows, set.reader)
}

func (g GroupConfig) refine(set RecordSet) RecordSet {
	set = refineWhere(set, g.Where)
	if len(g.WhereNot) == 0 {
		return set
	}
	excluded := map[Ref]bool{}
	for _, rec := range refineWhere(set, g.WhereNot).Items() {
		excluded[rec.Ref()] = true
	}
	rows := slices.DeleteFunc(set.Items(), func(rec Record) bool { return excluded[rec.Ref()] })
	return NewRecordSet(rows, set.reader).WithFields(set.AllFields())
}

func (g GroupConfig) routeItems(route Route) []Record {
	items := make([]Record, 0, len(g.Items))
	for i, item := range g.Items {
		if len(item.ScopeKinds) > 0 && (route.Ref == nil || !slices.Contains(item.ScopeKinds, route.Ref.Kind)) {
			continue
		}
		target := item.Route
		if item.ScopeRef {
			if route.Ref == nil || route.Ref.IsZero() {
				continue
			}
			target.Ref = route.Ref
			if view := item.RouteViews[route.Ref.Kind]; view != "" {
				target.View = view
			}
		}
		id := item.ID
		if id == "" {
			id = fmt.Sprint(i + 1)
		}
		ref := Ref{Kind: item.Kind, ID: route.Key() + "/" + g.Label + "/" + id}
		props := Map{"title": item.Title, "route": target, "tone": item.Tone, "gapBefore": item.GapBefore, "depthControl": item.DepthControl, "initialFocus": item.InitialFocus}
		if item.Action != nil {
			props["action"] = *item.Action
		}
		items = append(items, NewRecord(ref, Schema{}, props, nil, nil).WithDefaultRoute(target))
	}
	return items
}

// RelatedNav builds the collection around a subject and any declared reference
// fields. Pagination and filtering operate on the complete scoped set.
func (s SourceConfig) RelatedNav(title string, subject Record, route Route, reader GraphReader) (Nav, error) {
	return s.RelatedNavWithSettings(title, subject, route, reader, nil, nil)
}

// RelatedNavForTargets builds the collection around a subject, optionally
// restricting project-scoped groups to the given targeted panes.
func (s SourceConfig) RelatedNavForTargets(title string, subject Record, route Route, reader GraphReader, targetPanes []Ref) (Nav, error) {
	return s.RelatedNavWithSettings(title, subject, route, reader, targetPanes, nil)
}

// RelatedNavWithSettings builds the collection around a subject using live
// settings for declarative filtering and deduplication rules.
func (s SourceConfig) RelatedNavWithSettings(title string, subject Record, route Route, reader GraphReader, targetPanes []Ref, settings SettingsReader) (Nav, error) {
	if s.activityEnabled(reader) && !subject.Ref().IsZero() {
		return s.activityNav(title, subject, route, reader)
	}
	scopeRecords, subjectCount, paneFilter, targetRecords := s.buildRelatedScope(subject, reader, targetPanes)
	set := NewRecordSet(scopeRecords, reader)
	if len(s.Groups) > 0 || s.IncludeOtherRelated {
		ref := subject.Ref()
		route.Ref = &ref
		groups, err := s.configuredGroups(set, route, reader, subjectCount, paneFilter, targetRecords, settings)
		nav := s.sectionNav(NewGroupedNav(title, groups...), route).withRelationCounts(s.RelationCounts)
		if ref.IsZero() && s.Seed != nil {
			seed, queryErr := reader.Query(*s.Seed)
			if queryErr != nil {
				return Nav{}, queryErr
			}
			if seed.Empty() && s.Seed.Kind != "pane" {
				fallback := *s.Seed
				fallback.Kind = "pane"
				if fbSeed, fbErr := reader.Query(fallback); fbErr == nil && !fbSeed.Empty() {
					seed = fbSeed
				}
			}
			nav.items = seed
		}
		return nav, err
	}

	var rows RecordSet
	paneTargetHandled := false
	if s.Kind == "pane" && isRootScopeSubject(subject) && reader != nil {
		paneTargetHandled = true
		showDead := s.ShowDeadSetting == "" || (settings != nil && settings.Bool(s.ShowDeadSetting, false))
		panes, isFallback := scopePanesOrFallbackWithArchived(subject, reader, s.IncludeArchived && showDead)
		if isFallback {
			if !s.FallbackAll {
				panes = nil
			} else if len(panes) > 0 {
				title = title + " (all panes — none linked to " + subject.Kind() + ")"
			}
		}
		rows = refineWhere(NewRecordSet(panes, reader), s.Where)
		sorted := sortTargetPanes(rows.Items())
		if s.ShowDeadSetting != "" {
			if !showDead && slices.ContainsFunc(sorted, isLiveTargetPane) {
				sorted = slices.DeleteFunc(slices.Clone(sorted), func(rec Record) bool {
					return !isLiveTargetPane(rec)
				})
			}
			title = targetPanesTitle(title, showDead)
		}
		rows = NewRecordSet(sorted, reader)
	} else if s.ClosestScope && !subject.Ref().IsZero() && reader != nil {
		rows = NewRecordSet(s.closestRelated(subject, reader), reader)
	} else if len(s.Via) > 0 {
		rows = s.relatedRows(set)
	} else if !subject.Ref().IsZero() && len(s.ScopeFields) == 0 {
		related, err := reader.Related(subject.Ref(), s.Kind)
		if err != nil {
			return Nav{}, err
		}
		rows = NewRecordSet(related, reader)
	} else {
		rows = set.Related(s.Kind)
	}
	if !paneTargetHandled && rows.Empty() && s.FallbackAll && s.Kind != "" && reader != nil {
		spec := QuerySpec{Kind: s.Kind, SortBy: s.SortBy, Desc: s.SortBy == "updatedAt" || s.SortBy == "createdAt", IncludeArchived: s.IncludeArchived}
		if all, err := reader.Query(spec); err == nil && !all.Empty() {
			rows = all
			title = title + " (all panes)"
		}
	}
	if !paneTargetHandled {
		rows = s.Refine(s.RollUpRoots(rows, reader, settings))
	}
	rows = s.CollapseDuplicates(rows, settings)
	if len(s.TreeParentFields) > 0 {
		rows = NewRecordSet(ExpandRecordTrees(rows.Items(), s.TreeParentFields, reader), reader).WithFields(rows.AllFields())
	}
	if s.PageSize > 0 {
		var err error
		rows, err = rows.Page(1, s.PageSize)
		if err != nil {
			return Nav{}, err
		}
	}
	nav := NewNav(title, rows)
	if s.QueryFilter {
		nav = nav.WithQueryFilter()
	}
	return nav, nil
}

func (s SourceConfig) buildRelatedScope(subject Record, reader GraphReader, targetPanes []Ref) (records []Record, subjectCount int, paneFilter map[Ref]bool, targetRecords []Record) {
	if subject.Ref().IsZero() || reader == nil {
		return nil, 1, nil, nil
	}
	if len(s.ScopeKinds) > 0 || (subject.Kind() == "pane" && s.ScopeFrom != "") {
		return []Record{subject}, 1, nil, nil
	}
	if subject.Kind() != "project" && (s.ScopeFrom == "" || !isRootScopeSubject(subject)) {
		return s.scopeRecords(subject, reader), 1, nil, nil
	}
	allPanes, isFallback := scopePanesOrFallback(subject, reader)
	restricted := len(targetPanes) > 0 && (isFallback || !containsAllRefs(targetPanes, allPanes))
	if restricted {
		paneFilter = make(map[Ref]bool, len(targetPanes))
		seen := make(map[Ref]bool, len(targetPanes))
		var taskRecords []Record
		for _, ref := range targetPanes {
			rec, err := reader.Load(ref)
			if err != nil {
				continue
			}
			paneFilter[ref] = true
			seen[ref] = true
			targetRecords = append(targetRecords, rec)
			records = append(records, rec)
			if taskRef, ok := rec.Field("task").AsRef(); ok && !seen[taskRef] {
				seen[taskRef] = true
				if taskRec, err := reader.Load(taskRef); err == nil {
					taskRecords = append(taskRecords, taskRec)
				}
			}
		}
		subjectCount = len(records)
		records = append(records, taskRecords...)
		return records, subjectCount, paneFilter, targetRecords
	}
	records = []Record{subject}
	seen := map[Ref]bool{subject.Ref(): true}
	var paneRecords []Record
	for _, pane := range allPanes {
		if isFallback && !slices.Contains(targetPanes, pane.Ref()) {
			continue
		}
		if !seen[pane.Ref()] {
			seen[pane.Ref()] = true
			paneRecords = append(paneRecords, pane)
		}
	}
	for _, ref := range targetPanes {
		if !seen[ref] {
			if rec, err := reader.Load(ref); err == nil {
				seen[ref] = true
				paneRecords = append(paneRecords, rec)
			}
		}
	}
	records = append(records, paneRecords...)
	subjectCount = len(records)
	for _, task := range scopeTasks(subject, reader) {
		if !seen[task.Ref()] {
			seen[task.Ref()] = true
			records = append(records, task)
		}
	}
	return records, subjectCount, nil, targetRecords
}

func isRootScopeSubject(subject Record) bool {
	return subject.Kind() == "project" || (subject.Kind() == "task" && subject.Field("parent").isEmpty())
}

func scopeTasks(subject Record, reader GraphReader) []Record {
	if subject.Ref().IsZero() || reader == nil {
		return nil
	}
	seen := map[Ref]bool{subject.Ref(): true}
	var tasks []Record
	enqueue := func(parent Ref, candidates []Record, requireParent bool) {
		for _, rec := range candidates {
			if rec.Kind() != "task" || seen[rec.Ref()] {
				continue
			}
			if requireParent {
				pRef, ok := rec.Field("parent").AsRef()
				if !ok || pRef != parent {
					continue
				}
			}
			seen[rec.Ref()] = true
			tasks = append(tasks, rec)
		}
	}
	if initial, err := reader.Related(subject.Ref(), "task"); err == nil {
		enqueue(subject.Ref(), initial, subject.Kind() == "task")
	}
	for i := 0; i < len(tasks); i++ {
		if children, err := reader.Related(tasks[i].Ref(), "task"); err == nil {
			enqueue(tasks[i].Ref(), children, true)
		}
	}
	return tasks
}

func scopePanes(subject Record, reader GraphReader) []Record {
	if subject.Ref().IsZero() || reader == nil {
		return nil
	}
	seen := make(map[Ref]bool)
	var panes []Record
	add := func(recs []Record) {
		for _, rec := range recs {
			if rec.Kind() == "pane" && !seen[rec.Ref()] {
				seen[rec.Ref()] = true
				panes = append(panes, rec)
			}
		}
	}
	addFrom := func(ref Ref) {
		if linked, err := reader.Related(ref, "pane"); err == nil {
			add(linked)
		}
		if lanes, err := reader.Related(ref, "lane"); err == nil {
			for _, lane := range lanes {
				if linked, err := reader.Related(lane.Ref(), "pane"); err == nil {
					add(linked)
				}
			}
		}
	}
	addFrom(subject.Ref())
	for _, task := range scopeTasks(subject, reader) {
		addFrom(task.Ref())
	}
	return sortTargetPanes(NewRecordSet(panes, reader).SortBy("updatedAt", true).Items())
}

func scopePanesOrFallback(subject Record, reader GraphReader) ([]Record, bool) {
	return scopePanesOrFallbackWithArchived(subject, reader, false)
}

func scopePanesOrFallbackWithArchived(subject Record, reader GraphReader, includeArchived bool) ([]Record, bool) {
	if panes := scopePanes(subject, reader); len(panes) > 0 {
		return panes, false
	}
	if subject.Ref().IsZero() || reader == nil {
		return nil, false
	}
	all, err := reader.Query(QuerySpec{Kind: "pane", SortBy: "updatedAt", Desc: true, IncludeArchived: includeArchived})
	if err != nil {
		return nil, false
	}
	return sortTargetPanes(all.Items()), true
}

func isLiveTargetPane(rec Record) bool {
	arch := strings.ToLower(strings.TrimSpace(rec.Field("archiveStatus").DisplayText()))
	if arch != "" && arch != "active" {
		return false
	}
	status := strings.ToLower(strings.TrimSpace(rec.Field("runStatus").DisplayText()))
	switch status {
	case "needs_you", "running", "waiting", "idle":
		return true
	default:
		return false
	}
}

func paneLiveRank(rec Record) int {
	if !isLiveTargetPane(rec) {
		return 2
	}
	switch strings.ToLower(strings.TrimSpace(rec.Field("runStatus").DisplayText())) {
	case "needs_you", "running":
		return 0
	default:
		return 1
	}
}

func sortTargetPanes(panes []Record) []Record {
	out := slices.Clone(panes)
	slices.SortStableFunc(out, func(a, b Record) int {
		liveA, liveB := isLiveTargetPane(a), isLiveTargetPane(b)
		if liveA != liveB {
			if liveA {
				return -1
			}
			return 1
		}
		pa := strings.TrimSpace(a.Field("promptedAt").DisplayText())
		pb := strings.TrimSpace(b.Field("promptedAt").DisplayText())
		if (pa != "") != (pb != "") {
			if pa != "" {
				return -1
			}
			return 1
		}
		if pa != pb {
			return strings.Compare(pb, pa)
		}
		if rankDiff := paneLiveRank(a) - paneLiveRank(b); rankDiff != 0 {
			return rankDiff
		}
		ua := strings.TrimSpace(a.Field("updatedAt").DisplayText())
		ub := strings.TrimSpace(b.Field("updatedAt").DisplayText())
		return strings.Compare(ub, ua)
	})
	return out
}

func targetPanesTitle(baseTitle string, showDead bool) string {
	state := "OFF"
	if showDead {
		state = "ON"
	}
	return fmt.Sprintf("%s [Dead panes: %s · f:toggle]", baseTitle, state)
}

func dedupeConsecutiveTurns(set RecordSet) RecordSet {
	items := set.Items()
	if len(items) <= 1 {
		return set
	}
	out := make([]Record, 0, len(items))
	var prevTitle, prevPrompt string
	hasPrev := false
	for _, rec := range items {
		title := rec.Title()
		prompt := rec.Field("prompt").DisplayText()
		if rec.Kind() == "turn" && hasPrev && title == prevTitle && prompt == prevPrompt {
			continue
		}
		out = append(out, rec)
		if rec.Kind() == "turn" {
			prevTitle, prevPrompt = title, prompt
			hasPrev = true
		} else {
			hasPrev = false
		}
	}
	return NewRecordSet(out, set.reader).WithFields(set.AllFields())
}

func containsAllRefs(selected []Ref, all []Record) bool {
	if len(all) == 0 {
		return false
	}
	have := make(map[Ref]bool, len(selected))
	for _, ref := range selected {
		have[ref] = true
	}
	for _, rec := range all {
		if !have[rec.Ref()] {
			return false
		}
	}
	return true
}

// ScopeSubject walks subject up the scope fields to the first record of the
// declared scopeAncestor kind; with none declared or found it is subject.
func (s SourceConfig) ScopeSubject(subject Record, reader GraphReader) Record {
	if s.ScopeAncestor == "" || subject.Kind() == s.ScopeAncestor {
		return subject
	}
	for _, rec := range s.scopeRecords(subject, reader) {
		if rec.Kind() == s.ScopeAncestor {
			return rec
		}
	}
	return subject
}

func (s SourceConfig) scopeRecords(subject Record, reader GraphReader) []Record {
	if subject.Ref().IsZero() {
		return nil
	}
	records := []Record{subject}
	seen := map[Ref]bool{subject.Ref(): true}
	for i := 0; i < len(records); i++ {
		for _, name := range s.ScopeFields {
			ref, ok := records[i].Field(name).AsRef()
			if !ok || seen[ref] {
				continue
			}
			seen[ref] = true
			related, err := reader.Load(ref)
			if err == nil {
				records = append(records, related)
			}
		}
	}
	return records
}
