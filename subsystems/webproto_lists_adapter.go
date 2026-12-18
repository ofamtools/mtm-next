package subsystems

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/checklists"
	"ofam.dev/mtm-next/subsystems/pipeline"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/steps"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/webproto"
)

// --- ChecklistsPort adapter --------------------------------------------------

type checklistsPortAdapter struct {
	checklists *checklists.Checklists
	records    *records.Records
	searcher   *recordsPortAdapter
}

func (a *checklistsPortAdapter) ListAll(ctx context.Context) ([]webproto.ListSummary, error) {
	out := make([]webproto.ListSummary, 0)

	if set, err := a.checklists.Query(values.QuerySpec{Kind: checklists.Kind}); err == nil {
		for _, rec := range set.Items() {
			if rec.Field("archiveStatus").DisplayText() == "archived" {
				continue
			}
			cl, openErr := a.checklists.Open(rec.Ref())
			if openErr != nil {
				continue
			}
			detail := checklistDetailSnapshot(cl, rec.Field("updatedAt").DisplayText())
			out = append(out, webproto.ListSummary{
				ID:          detail.ID,
				Kind:        "checklist",
				Title:       detail.Title,
				Description: detail.Description,
				States:      detail.States,
				StateCounts: detail.StateCounts,
				TotalCount:  countActiveListItems(detail.Items),
				UpdatedAt:   detail.UpdatedAt,
			})
		}
	}

	if set, err := a.records.Query(values.QuerySpec{Kind: "search.query"}); err == nil {
		for _, rec := range set.Items() {
			if rec.Field("archiveStatus").DisplayText() == "archived" {
				continue
			}
			rawQuery := rec.Field("queryText").DisplayText()
			freeText, filters := parseSmartListQuery(rawQuery)
			total := 0
			if a.searcher != nil {
				if res, serr := a.searcher.Search(ctx, searchQueryFromSmartList(freeText, filters)); serr == nil {
					total = res.TotalCount
				}
			}
			out = append(out, webproto.ListSummary{
				ID:          rec.Ref().ID,
				Kind:        "smart",
				Title:       rec.Field("title").DisplayText(),
				Description: rec.Field("description").DisplayText(),
				TotalCount:  total,
				QueryText:   freeText,
				Filters:     filters,
				UpdatedAt:   rec.Field("updatedAt").DisplayText(),
			})
		}
	}

	return out, nil
}

func (a *checklistsPortAdapter) CreateList(ctx context.Context, input webproto.ListCreateInput) (webproto.ListDetail, error) {
	if strings.EqualFold(strings.TrimSpace(input.Kind), "smart") {
		fields := values.Map{
			"title":       input.Title,
			"description": input.Description,
			"queryText":   formatSmartListQuery(input.QueryText, input.Filters),
		}
		if kind := strings.TrimSpace(input.Filters["kind"]); kind != "" {
			fields["kinds"] = []string{kind}
		}
		rec, err := a.records.Create("search.query", fields)
		if err != nil {
			return webproto.ListDetail{}, mapWebprotoError(err)
		}
		return a.smartListDetail(ctx, rec)
	}

	states := slices.Clone(input.States)
	if len(states) == 0 {
		states = []string{"not_started", "started", "completed"}
	}
	cl, err := a.checklists.Create(checklists.ChecklistSpec{
		Title:       input.Title,
		Description: input.Description,
		States:      states,
	})
	if err != nil {
		return webproto.ListDetail{}, mapWebprotoError(err)
	}
	return checklistDetailSnapshot(cl, ""), nil
}

func (a *checklistsPortAdapter) GetList(ctx context.Context, id string) (webproto.ListDetail, error) {
	trimmed := strings.TrimSpace(id)
	if cl, err := a.checklists.Open(values.Ref{Kind: checklists.Kind, ID: trimmed}); err == nil {
		updatedAt := ""
		if rec, lerr := a.records.Load(cl.Ref()); lerr == nil {
			updatedAt = rec.Field("updatedAt").DisplayText()
		}
		return checklistDetailSnapshot(cl, updatedAt), nil
	}
	if rec, err := a.records.Load(values.Ref{Kind: "search.query", ID: trimmed}); err == nil {
		return a.smartListDetail(ctx, rec)
	}
	return webproto.ListDetail{}, fmt.Errorf("%w: list %q", webproto.ErrNotFound, trimmed)
}

func (a *checklistsPortAdapter) AddItem(_ context.Context, listID string, input webproto.ListItemCreateInput) (webproto.ListItemSnapshot, error) {
	cl, err := a.checklists.Open(values.Ref{Kind: checklists.Kind, ID: strings.TrimSpace(listID)})
	if err != nil {
		return webproto.ListItemSnapshot{}, mapWebprotoError(err)
	}
	status := strings.TrimSpace(input.ItemStatus)
	if status == "" {
		if states := cl.States(); len(states) > 0 {
			status = states[0]
		}
	}
	_, item, err := cl.AddItem(checklists.ItemSpec{
		Title:      input.Title,
		Assignee:   input.Assignee,
		Notes:      input.Notes,
		ItemStatus: status,
	})
	if err != nil {
		return webproto.ListItemSnapshot{}, mapWebprotoError(err)
	}
	return listItemSnapshot(cl.Ref().ID, item, false), nil
}

func (a *checklistsPortAdapter) UpdateItem(_ context.Context, listID, itemID string, patch webproto.ListItemPatch) (webproto.ListItemSnapshot, error) {
	cl, err := a.checklists.Open(values.Ref{Kind: checklists.Kind, ID: strings.TrimSpace(listID)})
	if err != nil {
		return webproto.ListItemSnapshot{}, mapWebprotoError(err)
	}
	item, ok := cl.Item(strings.TrimSpace(itemID))
	if !ok {
		return webproto.ListItemSnapshot{}, fmt.Errorf("%w: item %q", webproto.ErrNotFound, itemID)
	}
	if patch.Title != nil {
		item, err = item.Rename(*patch.Title)
		if err != nil {
			return webproto.ListItemSnapshot{}, mapWebprotoError(err)
		}
	}
	if patch.ItemStatus != nil {
		item, err = item.SetStatus(*patch.ItemStatus)
		if err != nil {
			return webproto.ListItemSnapshot{}, mapWebprotoError(err)
		}
	}
	if patch.Assignee != nil {
		item, err = item.Assign(*patch.Assignee)
		if err != nil {
			return webproto.ListItemSnapshot{}, mapWebprotoError(err)
		}
	}
	if patch.Notes != nil {
		item, err = item.Annotate(*patch.Notes)
		if err != nil {
			return webproto.ListItemSnapshot{}, mapWebprotoError(err)
		}
	}
	archived := false
	if patch.Archive != nil && *patch.Archive {
		if _, err := cl.RemoveItem(item.ID()); err != nil {
			return webproto.ListItemSnapshot{}, mapWebprotoError(err)
		}
		archived = true
	}
	return listItemSnapshot(cl.Ref().ID, item, archived), nil
}

func (a *checklistsPortAdapter) UpdateStates(_ context.Context, listID string, input webproto.StatesUpdateInput) (webproto.ListDetail, error) {
	cl, err := a.checklists.Open(values.Ref{Kind: checklists.Kind, ID: strings.TrimSpace(listID)})
	if err != nil {
		return webproto.ListDetail{}, mapWebprotoError(err)
	}
	if len(input.Renames) > 0 {
		for _, item := range cl.Items() {
			if nextState, ok := input.Renames[item.ItemStatus()]; ok && strings.TrimSpace(nextState) != "" {
				if _, err := item.SetStatus(nextState); err != nil {
					return webproto.ListDetail{}, mapWebprotoError(err)
				}
			}
		}
	}
	cl, err = cl.SetStates(input.States)
	if err != nil {
		return webproto.ListDetail{}, mapWebprotoError(err)
	}
	cl, err = a.checklists.Open(cl.Ref())
	if err != nil {
		return webproto.ListDetail{}, mapWebprotoError(err)
	}
	return checklistDetailSnapshot(cl, ""), nil
}

func (a *checklistsPortAdapter) smartListDetail(ctx context.Context, rec values.Record) (webproto.ListDetail, error) {
	freeText, filters := parseSmartListQuery(rec.Field("queryText").DisplayText())
	items := make([]webproto.ListItemSnapshot, 0)
	if a.searcher != nil {
		res, err := a.searcher.Search(ctx, searchQueryFromSmartList(freeText, filters))
		if err == nil {
			for i, match := range res.Items {
				items = append(items, webproto.ListItemSnapshot{
					ID:         match.ID,
					ListID:     rec.Ref().ID,
					Title:      match.Title,
					ItemStatus: match.Status,
					Assignee:   match.Assignee,
					Notes:      match.Notes,
					Order:      i + 1,
				})
			}
		}
	}
	return webproto.ListDetail{
		ID:          rec.Ref().ID,
		Kind:        "smart",
		Title:       rec.Field("title").DisplayText(),
		Description: rec.Field("description").DisplayText(),
		Items:       items,
		QueryText:   freeText,
		Filters:     filters,
		UpdatedAt:   rec.Field("updatedAt").DisplayText(),
	}, nil
}

func checklistDetailSnapshot(cl checklists.Checklist, updatedAt string) webproto.ListDetail {
	states := cl.States()
	if len(states) == 0 {
		states = []string{"not_started", "completed"}
	}
	counts := make(map[string]int, len(states))
	for _, st := range states {
		counts[st] = 0
	}
	clItems := cl.Items()
	items := make([]webproto.ListItemSnapshot, 0, len(clItems))
	for _, item := range clItems {
		snap := listItemSnapshot(cl.Ref().ID, item, false)
		items = append(items, snap)
		if !snap.IsBlank {
			counts[snap.ItemStatus]++
		}
	}
	return webproto.ListDetail{
		ID:          cl.Ref().ID,
		Kind:        "checklist",
		Title:       cl.Title(),
		Description: cl.Description(),
		States:      states,
		StateCounts: counts,
		Items:       items,
		UpdatedAt:   updatedAt,
	}
}

func listItemSnapshot(listID string, item checklists.ChecklistItem, archived bool) webproto.ListItemSnapshot {
	title := item.Title()
	return webproto.ListItemSnapshot{
		ID:         item.ID(),
		ListID:     listID,
		Title:      title,
		ItemStatus: item.ItemStatus(),
		Assignee:   item.Assignee(),
		Notes:      item.Notes(),
		Archived:   archived,
		IsBlank:    strings.TrimSpace(title) == "",
		Order:      item.Order(),
	}
}

func countActiveListItems(items []webproto.ListItemSnapshot) int {
	total := 0
	for _, item := range items {
		if !item.Archived && !item.IsBlank {
			total++
		}
	}
	return total
}

func formatSmartListQuery(queryText string, filters map[string]string) string {
	var parts []string
	if len(filters) > 0 {
		keys := make([]string, 0, len(filters))
		for k := range filters {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			v := strings.TrimSpace(filters[k])
			if v != "" {
				parts = append(parts, k+":"+v)
			}
		}
	}
	if q := strings.TrimSpace(queryText); q != "" {
		parts = append(parts, q)
	}
	return strings.Join(parts, " ")
}

func parseSmartListQuery(raw string) (string, map[string]string) {
	filters := map[string]string{}
	var textParts []string
	for _, tok := range strings.Fields(raw) {
		k, v, ok := strings.Cut(tok, ":")
		if ok && v != "" {
			switch k {
			case "status", "tag", "assignee", "aiCapable", "kind", "groupBy":
				filters[k] = v
				continue
			}
		}
		textParts = append(textParts, tok)
	}
	if len(filters) == 0 {
		filters = nil
	}
	return strings.Join(textParts, " "), filters
}

func searchQueryFromSmartList(freeText string, filters map[string]string) webproto.SearchQuery {
	q := webproto.SearchQuery{Query: freeText}
	if filters == nil {
		return q
	}
	q.Status = filters["status"]
	q.Tag = filters["tag"]
	q.Assignee = filters["assignee"]
	q.Kind = filters["kind"]
	q.GroupBy = filters["groupBy"]
	if rawAI := strings.TrimSpace(filters["aiCapable"]); rawAI != "" {
		if parsed, err := strconv.ParseBool(rawAI); err == nil {
			q.AICapable = &parsed
		}
	}
	return q
}

// --- RecordsPort adapter -----------------------------------------------------

var searchKinds = []string{
	"task",
	"step",
	"checklist",
	"lane",
	"document",
	pipeline.KindPipeline,
	pipeline.KindRun,
}

type recordsPortAdapter struct {
	records *records.Records
}

func (a *recordsPortAdapter) Search(_ context.Context, query webproto.SearchQuery) (webproto.SearchResult, error) {
	corpus := make([]webproto.SearchRecordSnapshot, 0)
	for _, kind := range searchKinds {
		if !a.records.HasSchema(kind) {
			continue
		}
		set, err := a.records.Query(values.QuerySpec{Kind: kind})
		if err != nil {
			continue
		}
		for _, rec := range set.Items() {
			if rec.Field("archiveStatus").DisplayText() == "archived" {
				continue
			}
			snap := projectSearchRecord(rec)
			if strings.TrimSpace(snap.Title) == "" && strings.TrimSpace(snap.Notes) == "" {
				continue
			}
			corpus = append(corpus, snap)
		}
	}

	normKind := normalizeSearchKind(query.Kind)
	var textFiltered []webproto.SearchRecordSnapshot
	for _, item := range corpus {
		if matchesSearchText(item, query.Query) {
			textFiltered = append(textFiltered, item)
		}
	}

	statusCounts := map[string]int{}
	kindCounts := map[string]int{}
	assigneeCounts := map[string]int{}
	tagCounts := map[string]int{}
	aiCounts := map[string]int{}

	matched := make([]webproto.SearchRecordSnapshot, 0)
	for _, item := range textFiltered {
		if matchesFacetFilters(item, query, normKind, "") {
			matched = append(matched, item)
		}
		if matchesFacetFilters(item, query, normKind, "status") && item.Status != "" {
			statusCounts[item.Status]++
		}
		if matchesFacetFilters(item, query, normKind, "kind") && item.Kind != "" {
			kindCounts[item.Kind]++
		}
		if matchesFacetFilters(item, query, normKind, "assignee") && item.Assignee != "" {
			assigneeCounts[item.Assignee]++
		}
		if matchesFacetFilters(item, query, normKind, "tag") {
			seen := map[string]bool{}
			if item.QueueName != "" {
				seen[item.QueueName] = true
				tagCounts[item.QueueName]++
			}
			for _, tag := range item.Tags {
				if tag != "" && !seen[tag] {
					seen[tag] = true
					tagCounts[tag]++
				}
			}
		}
		if matchesFacetFilters(item, query, normKind, "aiCapable") {
			aiCounts[strconv.FormatBool(item.AICapable)]++
		}
	}

	activeAI := ""
	if query.AICapable != nil {
		activeAI = strconv.FormatBool(*query.AICapable)
	}
	facets := []webproto.FacetGroup{
		{Field: "status", Label: "Status", Values: buildFacetValues(statusCounts, query.Status)},
		{Field: "kind", Label: "Kind", Values: buildFacetValues(kindCounts, normKind)},
		{Field: "assignee", Label: "Assignee", Values: buildFacetValues(assigneeCounts, query.Assignee)},
		{Field: "tag", Label: "Tag / Queue", Values: buildFacetValues(tagCounts, query.Tag)},
		{Field: "aiCapable", Label: "AI Capable", Values: buildFacetValues(aiCounts, activeAI)},
	}
	nonEmptyFacets := make([]webproto.FacetGroup, 0, len(facets))
	for _, fg := range facets {
		if len(fg.Values) > 0 {
			nonEmptyFacets = append(nonEmptyFacets, fg)
		}
	}

	return webproto.SearchResult{
		Query:      query,
		GroupBy:    query.GroupBy,
		TotalCount: len(matched),
		Items:      matched,
		Facets:     nonEmptyFacets,
	}, nil
}

func projectSearchRecord(rec values.Record) webproto.SearchRecordSnapshot {
	kind := rec.Kind()
	status := ""
	switch kind {
	case "task":
		status = cmp.Or(strings.TrimSpace(rec.Field("workStatus").DisplayText()), "todo")
	case "step":
		status = cmp.Or(strings.TrimSpace(rec.Field("stepStatus").DisplayText()), steps.StatusPending)
	case "lane":
		status = cmp.Or(strings.TrimSpace(rec.Field("laneStatus").DisplayText()), "planned")
	case pipeline.KindRun:
		status = cmp.Or(strings.TrimSpace(rec.Field("runStatus").DisplayText()), pipeline.RunStatusRunning)
	default:
		status = cmp.Or(strings.TrimSpace(rec.Field("status").DisplayText()), "active")
	}
	assignee := cmp.Or(
		strings.TrimSpace(rec.Field("assignee").DisplayText()),
		strings.TrimSpace(rec.Field("agentAssignee").DisplayText()),
	)
	aiCapable, _ := rec.Field("aiCapable").AsBool()
	if !aiCapable && kind == "task" {
		aiCapable, _ = rec.Field("forAgent").AsBool()
	}
	parentID := ""
	if pref, ok := rec.Field("parent").AsRef(); ok && !pref.IsZero() {
		parentID = pref.ID
	} else if tref, ok := rec.Field("task").AsRef(); ok && !tref.IsZero() {
		parentID = tref.ID
	}
	notes := cmp.Or(
		rec.Field("notes").DisplayText(),
		rec.Field("description").DisplayText(),
		rec.Field("summary").DisplayText(),
	)
	queueName := strings.TrimSpace(rec.Field("queueName").DisplayText())
	tags := recordStringListField(rec, "tags")
	return webproto.SearchRecordSnapshot{
		ID:         rec.Ref().ID,
		Kind:       kind,
		Title:      rec.Field("title").DisplayText(),
		Status:     status,
		Priority:   strings.TrimSpace(rec.Field("priority").DisplayText()),
		QueueName:  queueName,
		Tags:       tags,
		Assignee:   assignee,
		AICapable:  aiCapable,
		ParentID:   parentID,
		BucketDate: strings.TrimSpace(rec.Field("todoDate").DisplayText()),
		Notes:      notes,
	}
}

func normalizeSearchKind(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "pipeline_run" {
		return pipeline.KindRun
	}
	return trimmed
}

func matchesSearchText(item webproto.SearchRecordSnapshot, raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{
		item.ID, item.Kind, item.Title, item.Status, item.Priority,
		item.QueueName, strings.Join(item.Tags, " "), item.Assignee, item.Notes,
	}, " "))
	for _, term := range strings.Fields(strings.ToLower(trimmed)) {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

func matchesFacetFilters(item webproto.SearchRecordSnapshot, q webproto.SearchQuery, normKind, excludeField string) bool {
	if excludeField != "status" && q.Status != "" && !strings.EqualFold(item.Status, q.Status) {
		return false
	}
	if excludeField != "kind" && normKind != "" && !strings.EqualFold(item.Kind, normKind) {
		return false
	}
	if excludeField != "assignee" && q.Assignee != "" && !strings.EqualFold(item.Assignee, q.Assignee) {
		return false
	}
	if excludeField != "tag" && q.Tag != "" {
		tagMatch := strings.EqualFold(item.QueueName, q.Tag) || slices.ContainsFunc(item.Tags, func(t string) bool {
			return strings.EqualFold(t, q.Tag)
		})
		if !tagMatch {
			return false
		}
	}
	if excludeField != "aiCapable" && q.AICapable != nil && item.AICapable != *q.AICapable {
		return false
	}
	return true
}

func buildFacetValues(counts map[string]int, active string) []webproto.FacetValue {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]webproto.FacetValue, 0, len(keys))
	for _, k := range keys {
		out = append(out, webproto.FacetValue{
			Value:  k,
			Label:  k,
			Count:  counts[k],
			Active: active != "" && strings.EqualFold(k, active),
		})
	}
	return out
}
