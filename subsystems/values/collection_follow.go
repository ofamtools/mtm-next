package values

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// CollectionProjection supplies the records of a named items source.
type CollectionProjection func(Route, Record) (RecordSet, error)

// IsCollectionFollower identifies a region whose own collection derives from
// a sibling's selected record.
func (r Region) IsCollectionFollower() bool {
	return (r.source.From == SourceRelated && r.source.ScopeFrom != "") ||
		(r.Follows() != "" && (r.projection != nil || r.source.From == SourceRelated || r.source.From == SourceProperty || r.source.From == SourceQuery || r.source.From == SourceRecord))
}

// ScopeForRegion returns the record scope supplied to a region by its source.
func (p Page) ScopeForRegion(region Region) Ref {
	source, _ := p.RegionByID(region.source.ScopeFrom)
	return source.ScopeRef()
}

// SeedInnerTabs builds declared fixed inner tabs without running follower queries.
func (p Page) SeedInnerTabs() (Page, error) {
	if p.reader == nil {
		return p, nil
	}
	return p.seedInnerTabs()
}

// SyncCollections updates declared collection followers before projection.
func (p Page) SyncCollections() (Page, error) {
	if p.reader == nil {
		return p, nil
	}
	p, err := p.seedInnerTabs()
	if err != nil {
		return p, err
	}
	rev := p.reader.Rev()
	for _, follower := range p.regions {
		if follower.Follows() != "" && follower.FollowMode() == "route" {
			p, err = p.syncPageFollower(follower)
			if err != nil {
				return p, err
			}
			continue
		}
		if !follower.IsCollectionFollower() {
			continue
		}
		p, err = p.syncCollectionFollower(follower, rev)
		if err != nil {
			return p, err
		}
		reader := p.reader
		p = p.UpdateRegion(follower.ID(), func(cur Region) Region { return cur.addressDraft(reader) })
	}
	return p.syncInnerCollections()
}

func (p Page) syncCollectionFollower(follower Region, rev int64) (Page, error) {
	sourceID := follower.Follows()
	if follower.source.ScopeFrom != "" {
		sourceID = follower.source.ScopeFrom
	}
	source, _ := p.RegionByID(sourceID)
	selected, _ := source.followedBy(follower)
	ref := selected.Ref()
	var targets []Ref
	if follower.source.ScopeFrom != "" {
		ref = source.ScopeRef()
		if ref.Kind == "project" || (!ref.IsZero() && ref == source.ProjectRef()) {
			targets = source.TargetPanes()
		}
	}
	if follower.followRef == ref && slices.Equal(follower.followTargets, targets) {
		if follower.followRev == rev {
			return p, nil
		}
		if next, unchanged := follower.acceptUnchangedCollection(p.reader, rev); unchanged {
			return p.UpdateRegion(follower.ID(), func(Region) Region { return next }), nil
		}
	}
	if entry, valid := follower.cachedCollectionNav(ref, rev, targets, p.reader); valid && follower.kind != RegionForm {
		return p.UpdateRegion(follower.ID(), func(cur Region) Region {
			return cur.restoreCachedCollection(ref, entry)
		}), nil
	}
	if ref.IsZero() {
		selected = Record{}
	} else if ref != selected.Ref() || follower.source.From == SourceRecord && !selected.transient {
		var err error
		selected, err = p.reader.Load(ref)
		if err != nil {
			return p, err
		}
	}
	next, err := follower.followCollectionTargets(selected, p.route, p.reader, rev, targets, p.settings)
	if err != nil {
		return p, err
	}
	return p.UpdateRegion(follower.ID(), func(Region) Region { return next }), nil
}

// SyncCollections keeps the mounted page's dependent collections in step.
func (s Screen) SyncCollections() (Screen, error) {
	page, err := s.Top().Page().SyncCollections()
	if err != nil {
		return s, err
	}
	return s.withTop(page), nil
}

func (r Region) followCollection(record Record, route Route, reader GraphReader, rev int64) (Region, error) {
	return r.followCollectionTargets(record, route, reader, rev, nil, nil)
}

const maxScopedNavs = 64

func (r Region) followCollectionTargets(record Record, route Route, reader GraphReader, rev int64, targets []Ref, settings SettingsReader) (Region, error) {
	ref := record.Ref()
	var revision queryRevision
	if r.source.From == SourceQuery && !ref.IsZero() {
		revision = readQueryRevision(reader, rev)
	}
	if ref == r.followRef && len(r.detailTrail) > 0 {
		current, _ := r.Selected()
		fresh, err := reader.Load(current.Ref())
		if err != nil {
			return r, err
		}
		r.nav = NewNav(r.title, NewRecordSet([]Record{fresh}, reader))
		r.followRev = rev
		return r, nil
	}
	if ref != r.followRef {
		r.detailTrail = nil
		r.formField = 0
	}
	nav, err := r.collectionForTargets(record, route, reader, targets, settings)
	if err != nil {
		return r, fmt.Errorf("region %s: %w", r.ID(), err)
	}
	fresh := r
	fresh.nav = nav
	defaults, _ := route.Params["presetDefaults"].(Map)
	nav = fresh.WithCollectionPresets(reader, settings, nil, defaults).Nav()
	switch {
	case r.followRef == ref:
		nav = r.nav.refresh(nav)
	case r.kind == RegionForm:
		r.formField = 0
		r = r.CloseInput()
	case r.kind != RegionForm:
		r, nav = r.swapScopedNav(ref, nav, true)
	}
	r.nav, r.followRef, r.followRev, r.followTargets = nav, ref, rev, slices.Clone(targets)
	r.followQueryRevision = revision
	return r, nil
}

func (r Region) swapScopedNav(next Ref, fresh Nav, refresh bool) (Region, Nav) {
	cache := make(map[Ref]scopedNavEntry, len(r.scopedNav)+1)
	maps.Copy(cache, r.scopedNav)
	order := slices.Clone(r.scopedNavOrder)
	if !r.followRef.IsZero() {
		cache[r.followRef] = scopedNavEntry{
			nav:      r.nav,
			rev:      r.followRev,
			revision: r.followQueryRevision,
			targets:  slices.Clone(r.followTargets),
			draft:    r.addressedDraft(),
		}
		order = touchScopedNavOrder(order, r.followRef, cache)
	}
	var draft *TextInput
	if prior, ok := cache[next]; ok {
		if refresh {
			fresh = prior.nav.refresh(fresh)
		}
		draft = prior.draft
		delete(cache, next)
		order = removeScopedCacheOrder(order, next)
	}
	r.input = r.nextDraft(next, draft)
	r.scopedNav = cache
	r.scopedNavOrder = order
	return r, fresh
}

// touchScopedNavOrder marks key as the newest cached record and evicts the
// oldest entries past maxScopedNavs, keeping every entry that holds unsent text.
func touchScopedNavOrder(order []Ref, key Ref, cache map[Ref]scopedNavEntry) []Ref {
	order = append(removeScopedCacheOrder(order, key), key)
	for i := 0; len(order) > maxScopedNavs && i < len(order); {
		if cache[order[i]].holdsDraft() {
			i++
			continue
		}
		delete(cache, order[i])
		order = slices.Delete(order, i, i+1)
	}
	return order
}

func (e scopedNavEntry) holdsDraft() bool { return e.draft != nil && e.draft.Value() != "" }

// Draft properties: the record an addressed input writes to, the line that
// names it, and the view parameters that phrase that line.
const (
	draftRecipient      = "recipient"
	draftRecipientLabel = "recipientLabel"
)

// RecipientOptions are the view parameters an addressed input keeps to name
// its recipient: recipientFormat, recipientNewAgent, recipientAgentField,
// recipientAgentFields, recipientAgentStatusField and recipientAgentDeadValues.
var RecipientOptions = []string{"recipientFormat", "recipientNewAgent", "recipientAgentField", "recipientAgentFields", "recipientAgentStatusField", "recipientAgentDeadValues"}

// Addressable marks t as a draft written to one record, keeping the view
// parameters that phrase its recipient line. A follower keeps one such draft
// per followed record.
func (t TextInput) Addressable(options Map) TextInput {
	patch := Map{draftRecipient: "", draftRecipientLabel: ""}
	for _, name := range RecipientOptions {
		if value, ok := options[name]; ok {
			patch[name] = value
		}
	}
	t.properties = patchProperties(t.properties, patch)
	return t
}

// IsAddressable reports whether t is a draft written to one record.
func (t TextInput) IsAddressable() bool {
	_, ok := t.properties[draftRecipient]
	return ok
}

// Recipient is the record this draft is written to, fixed when the draft was
// mounted for it.
func (t TextInput) Recipient() Ref {
	ref, _ := ParseRef(Args(t.properties).String(draftRecipient, ""))
	return ref
}

// RecipientLabel names the recipient, as "To <agent> on <record>".
func (t TextInput) RecipientLabel() string {
	return Args(t.properties).String(draftRecipientLabel, "")
}

// AddressedTo writes t to record and names its agent: the live record its
// recipientAgentField refers to, or a new agent. reader may be nil.
func (t TextInput) AddressedTo(record Record, reader GraphReader) TextInput {
	if !t.IsAddressable() || record.Ref().IsZero() {
		return t
	}
	opts := Args(t.properties)
	agent := cmp.Or(recipientAgent(record, reader, opts), opts.String("recipientNewAgent", "a new agent"))
	label := fmt.Sprintf(opts.String("recipientFormat", "To %s on %s"), agent, record.HumanTitle())
	t.properties = patchProperties(t.properties, Map{draftRecipient: record.Ref().String(), draftRecipientLabel: label})
	return t
}

// recipientSelf, in recipientAgentFields, names the record itself as its
// agent: a pane row is written to that pane.
const recipientSelf = "$self"

// recipientAgentFieldsFor lists the fields that may name record's agent:
// recipientAgentField, then recipientAgentFields for the record's kind (a
// map of kind to fields, "*" for any kind).
func recipientAgentFieldsFor(record Record, opts Args) []string {
	var fields []string
	if field := opts.String("recipientAgentField", ""); field != "" {
		fields = append(fields, field)
	}
	byKind, _ := opts["recipientAgentFields"].(Map)
	for _, key := range []string{record.Kind(), "*"} {
		fields = append(fields, Args(Map{"f": byKind[key]}).Strings("f")...)
	}
	return fields
}

// recipientAgent names the first live agent record's agent fields refer to.
func recipientAgent(record Record, reader GraphReader, opts Args) string {
	if reader == nil {
		return ""
	}
	for _, field := range recipientAgentFieldsFor(record, opts) {
		ref, ok := record.Ref(), field == recipientSelf
		if !ok {
			ref, ok = record.Field(field).AsRef()
		}
		if !ok || ref.IsZero() {
			continue
		}
		agent, err := reader.Load(ref)
		if err != nil {
			continue
		}
		if status := opts.String("recipientAgentStatusField", ""); status != "" &&
			slices.Contains(opts.Strings("recipientAgentDeadValues"), agent.Field(status).DisplayText()) {
			continue
		}
		return agent.HumanTitle()
	}
	return ""
}

// addressedTo returns t with no text, written to ref. Its line is named by
// addressDraft once the record is at hand.
func (t TextInput) addressedTo(ref Ref) TextInput {
	t.value, t.cursor, t.undo = "", 0, nil
	t.selectedValue = nil
	t.properties = patchProperties(t.properties, Map{draftRecipient: ref.String(), draftRecipientLabel: ""})
	return t.resetCompletion()
}

func (r Region) addressedDraft() *TextInput {
	if r.input == nil || !r.input.IsAddressable() {
		return nil
	}
	draft := *r.input
	return &draft
}

// nextDraft is the input shown when the follower moves to next: the draft
// left there before, or an empty one written to next. Text typed before any
// record was followed is written to the first one.
func (r Region) nextDraft(next Ref, cached *TextInput) *TextInput {
	if r.input == nil || !r.input.IsAddressable() {
		return r.input
	}
	if cached != nil {
		draft := *cached
		return &draft
	}
	if r.input.Recipient() == next {
		return r.input
	}
	draft := r.input.addressedTo(next)
	if r.followRef.IsZero() && r.input.Recipient().IsZero() {
		draft.value, draft.cursor, draft.undo = r.input.value, r.input.cursor, r.input.undo
	}
	return &draft
}

// addressDraft names the recipient of the region's draft. It writes a draft
// with no recipient to the followed record, and reads only when the draft's
// line has not been named yet.
func (r Region) addressDraft(reader GraphReader) Region {
	if r.input == nil || !r.input.IsAddressable() || r.input.RecipientLabel() != "" {
		return r
	}
	ref := r.input.Recipient()
	if ref.IsZero() {
		ref = r.followRef
	}
	if ref.IsZero() || reader == nil {
		return r
	}
	record, ok := r.Selected()
	if !ok || record.Ref() != ref {
		loaded, err := reader.Load(ref)
		if err != nil {
			return r
		}
		record = loaded
	}
	draft := r.input.AddressedTo(record, reader)
	r.input = &draft
	return r
}

// FocusedRecipient is the record the focused input's draft is written to.
func (s Screen) FocusedRecipient() (Ref, bool) {
	_, region := s.Top().Page().FocusedLeaf()
	input, ok := region.Input()
	if !ok {
		return Ref{}, false
	}
	ref := input.Recipient()
	return ref, !ref.IsZero()
}

func touchScopedCacheOrder[K comparable, V any](order []K, key K, limit int, cache map[K]V) []K {
	order = removeScopedCacheOrder(order, key)
	order = append(order, key)
	for len(order) > limit {
		evict := order[0]
		order = order[1:]
		delete(cache, evict)
	}
	return order
}

func removeScopedCacheOrder[K comparable](order []K, key K) []K {
	return slices.DeleteFunc(order, func(existing K) bool { return existing == key })
}

func (r Region) collectionFor(record Record, route Route, reader GraphReader) (Nav, error) {
	return r.collectionForTargets(record, route, reader, nil, nil)
}

// LoadCollection resolves a collection follower's fresh Nav off the UI thread
// for targetRef (falling back to reader.Load when needed).
func (r Region) LoadCollection(targetRef Ref, selected Record, route Route, reader GraphReader, targets []Ref, settings SettingsReader) (Nav, error) {
	if targetRef.IsZero() {
		selected = Record{}
	} else if targetRef != selected.Ref() || r.source.From == SourceRecord && !selected.transient {
		if reader == nil {
			return Nav{}, fmt.Errorf("region %s: no graph reader", r.ID())
		}
		var err error
		selected, err = reader.Load(targetRef)
		if err != nil {
			return Nav{}, err
		}
	}
	if targetRef == r.followRef && len(r.detailTrail) > 0 {
		current, _ := r.Selected()
		if !current.Ref().IsZero() && reader != nil {
			fresh, err := reader.Load(current.Ref())
			if err != nil {
				return Nav{}, err
			}
			return NewNav(r.title, NewRecordSet([]Record{fresh}, reader)), nil
		}
	}
	nav, err := r.collectionForTargets(selected, route, reader, targets, settings)
	if err != nil {
		return Nav{}, fmt.Errorf("region %s: %w", r.ID(), err)
	}
	r.nav = nav
	defaults, _ := route.Params["presetDefaults"].(Map)
	return r.WithCollectionPresets(reader, settings, nil, defaults).Nav(), nil
}

func (r Region) collectionForTargets(record Record, route Route, reader GraphReader, targets []Ref, settings SettingsReader) (Nav, error) {
	nav, err := r.rawCollectionForTargets(record, route, reader, targets, settings)
	if err != nil {
		return nav, err
	}
	if r.nav.outline != nil && nav.outline == nil {
		nav = nav.WithOutline(r.nav.outline.config)
	}
	return nav, nil
}

func (r Region) rawCollectionForTargets(record Record, route Route, reader GraphReader, targets []Ref, settings SettingsReader) (Nav, error) {
	if r.projection != nil {
		rows, err := r.projection(route, record)
		return NewNav(r.title, r.source.Refine(rows)), err
	}
	if r.source.From == SourceRecord {
		var records []Record
		if !record.Ref().IsZero() {
			records = append(records, record)
		}
		return NewNav(r.title, NewRecordSet(records, reader)), nil
	}
	if r.source.From == SourceProperty {
		if record.Ref().IsZero() {
			return NewNav(r.title, NewRecordSet(nil, reader)), nil
		}
		rows, err := r.source.PropertyRows(record, route, reader, nil)
		nav := NewNav(r.title, NewRecordSet(rows, reader))
		if alt, ok := route.Params[r.source.FilterItemsParam].(RecordSet); ok && r.source.FilterItemsParam != "" {
			nav.filterItems = &alt
		}
		if r.source.GroupBy != "" {
			nav = nav.GroupBy(r.source.GroupBy)
		}
		return nav, err
	}
	if r.source.From == SourceQuery {
		return r.source.followQuery(r.title, record, reader)
	}
	return r.source.RelatedNavWithSettings(r.title, record, route, reader, targets, settings)
}

// PropertyRows projects the items of a record property as collection rows.
// Optional metadata fills missing fields for items with matching IDs.
func (s SourceConfig) PropertyRows(record Record, route Route, reader GraphReader, metadata map[string]Map) ([]Record, error) {
	rows, err := propertyItems(record, s.Property)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 && s.Fallback != "" && route.Ref != nil {
		fallback, err := reader.Load(*route.Ref)
		if err != nil {
			return nil, err
		}
		rows, err = propertyItems(fallback, s.Fallback)
		if err != nil {
			return nil, err
		}
	}
	rows = slices.Concat(rows, s.Items)
	out := make([]Record, 0, len(rows))
	for i, item := range rows {
		id := Args(item).String("id", "")
		raw := Map{}
		maps.Copy(raw, metadata[id])
		maps.Copy(raw, item)
		raw["parentRecord"] = record.Ref()
		if s.Selection != "" {
			raw["selected"] = id != "" && id == record.Field(s.Selection).DisplayText()
		}
		if Args(raw).String("title", "") == "" {
			raw["title"] = Args(raw).String("label", id)
		}
		ref := Ref{Kind: s.Kind, ID: fmt.Sprintf("%s/%s/%d", record.Ref().ID, s.Property, i+1)}
		out = append(out, NewRecord(ref, Schema{}, raw, reader, nil).withTransient(true))
	}
	return out, nil
}

func propertyItems(record Record, field string) ([]Map, error) {
	if field == "" {
		return nil, nil
	}
	value := record.Field(field).Value
	if value == nil || value == "" {
		return nil, nil
	}
	if items, ok := value.([]Map); ok {
		return items, nil
	}
	payload, ok := value.(string)
	if !ok {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		payload = string(encoded)
	}
	var items []Map
	if err := json.Unmarshal([]byte(payload), &items); err == nil {
		return items, nil
	}
	var names []string
	if err := json.Unmarshal([]byte(payload), &names); err != nil {
		return nil, err
	}
	items = make([]Map, 0, len(names))
	for _, name := range names {
		items = append(items, Map{"id": name, "value": name})
	}
	return items, nil
}

// followQuery pages through the noun named by the selection of a sibling.
func (s SourceConfig) followQuery(title string, noun Record, reader GraphReader) (Nav, error) {
	if noun.Ref().IsZero() {
		return NewNav(title, NewRecordSet(nil, reader)), nil
	}
	spec := QuerySpec{Kind: noun.NamedKind(), Where: s.Where, SortBy: s.SortBy, Sort: s.Sort, IncludeArchived: s.IncludeArchived}
	if s.Kind != "" {
		spec.Kind = s.Kind
	}
	if !s.Unpaged {
		spec.Page = NewPagination(1, s.PageSize)
	}
	return s.NewQueryNav(title, spec, Route{}, reader, reader.Query)
}
