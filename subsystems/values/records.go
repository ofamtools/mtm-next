package values

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Map is a convenience alias for untyped field maps.
type Map = map[string]any

// Args carries named parameters to verbs and capabilities.
type Args map[string]any

// String returns key as string or fallback when absent.
func (a Args) String(key, fallback string) string {
	if a == nil {
		return fallback
	}
	if s, ok := a[key].(string); ok {
		return s
	}
	return fallback
}

// Int returns key as int or fallback when absent.
func (a Args) Int(key string, fallback int) int {
	if a == nil {
		return fallback
	}
	switch v := a[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return fallback
}

// Bool returns key as bool or fallback when absent.
func (a Args) Bool(key string, fallback bool) bool {
	if a == nil {
		return fallback
	}
	if b, ok := a[key].(bool); ok {
		return b
	}
	return fallback
}

// Strings returns key as []string.
func (a Args) Strings(key string) []string {
	return stringList(a[key])
}

func stringList(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Ref returns a typed ref, a record's ref, or a ref expressed as a string or fields.
func (a Args) Ref(key string) (Ref, bool) {
	if a == nil {
		return Ref{}, false
	}
	switch v := a[key].(type) {
	case Ref:
		return v, !v.IsZero()
	case Record:
		return v.Ref(), !v.Ref().IsZero()
	case string:
		return ParseRef(v)
	case Map:
		ref := Ref{Kind: Args(v).String("kind", ""), ID: Args(v).String("id", "")}
		return ref, ref.Kind != "" && ref.ID != ""
	}
	return Ref{}, false
}

// Ref uniquely identifies one domain record ("kind:id").
type Ref struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// String formats Ref as "kind:id".
func (r Ref) String() string {
	if r.Kind == "" && r.ID == "" {
		return ""
	}
	return r.Kind + ":" + r.ID
}

// IsZero reports whether Ref is empty.
func (r Ref) IsZero() bool { return r.Kind == "" && r.ID == "" }

// ParseRef parses "kind:id" into Ref.
func ParseRef(s string) (Ref, bool) {
	kind, id, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok || kind == "" || id == "" {
		return Ref{}, false
	}
	return Ref{Kind: kind, ID: id}, true
}

// FieldKind classifies a Field's value type.
type FieldKind string

const (
	FieldText   FieldKind = "text"
	FieldChoice FieldKind = "choice"
	FieldBool   FieldKind = "bool"
	FieldRef    FieldKind = "ref"
	FieldNumber FieldKind = "number"
	FieldInt    FieldKind = "int"
	FieldAny    FieldKind = "any"
	FieldTime   FieldKind = "time"
	FieldDate   FieldKind = "date"
	FieldList   FieldKind = "list"
	FieldMulti  FieldKind = "multi"
	FieldObject FieldKind = "object"
)

// ChoiceOption is one valid option for a choice/enum field.
type ChoiceOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Tone  string `json:"tone,omitempty"`
	Count int    `json:"count,omitempty"`
}

// Field unifies schema metadata and record value (no Prop vs PropValue split).
type Field struct {
	Name           string             `json:"name"`
	Label          string             `json:"label"`
	Description    string             `json:"description,omitempty"`
	Kind           FieldKind          `json:"kind"`
	Value          any                `json:"value,omitempty"`
	Tone           string             `json:"tone,omitempty"`
	Choices        []ChoiceOption     `json:"choices,omitempty"`
	RefKind        string             `json:"refKind,omitempty"`
	ItemKind       FieldKind          `json:"itemKind,omitempty"`
	ItemFields     []Field            `json:"itemFields,omitempty"`
	ItemSchemaRef  string             `json:"itemSchemaRef,omitempty"`
	Variants       map[string][]Field `json:"variants,omitempty"`
	KeyChoices     []ChoiceOption     `json:"keyChoices,omitempty"`
	KeyChoicesFrom string             `json:"keyChoicesFrom,omitempty"`

	presentation Map
	optionsField string
}

// Schema describes one noun kind's complete field & display contract (zero omitted fields).
type Schema struct {
	Kind           string             `json:"kind"`
	Title          string             `json:"title"`
	Plural         string             `json:"plural"`
	Icon           string             `json:"icon,omitempty"`
	SummaryField   string             `json:"summaryField,omitempty"`
	SummaryFields  []string           `json:"summaryFields,omitempty"`
	DefaultColumns []string           `json:"defaultColumns,omitempty"`
	Fields         []Field            `json:"fields"`
	Relations      []RelationSpec     `json:"relations,omitempty"`
	Defs           map[string][]Field `json:"defs,omitempty"`
	// Parent, Refs and Paths are the noun's place in the implicit graph
	// (see HierarchySpec): its immediate parent kind, the 1-to-1 refs it
	// originates, and named shortcut paths.
	Parent       string              `json:"parent,omitempty"`
	Refs         []string            `json:"refs,omitempty"`
	Paths        map[string][]string `json:"paths,omitempty"`
	Presentation *NounPresentation   `json:"presentation,omitempty"`
}

// QuerySpec describes a record query across the records subsystem.
type QuerySpec struct {
	Kind   string      `json:"kind,omitempty"`
	Query  string      `json:"query,omitempty"`
	Filter *FilterSpec `json:"filter,omitempty"`
	Where  Map         `json:"where,omitempty"`
	SortBy string      `json:"sortBy,omitempty"`
	Sort   []SortRule  `json:"sort,omitempty"`
	Desc   bool        `json:"desc,omitempty"`
	Limit  int         `json:"limit,omitempty"`
	Hops   []string    `json:"hops,omitempty"`
	// Page asks for one page of the result, cut where the records are
	// stored. Nil means unpaged: every matching row. &Pagination{} is page 1
	// at the default size; NewPagination names another.
	Page *Pagination `json:"page,omitempty"`

	IncludeArchived bool `json:"includeArchived,omitempty"`
}

// GraphReader is the private read-only handle carried by Record & RecordSet.
type GraphReader interface {
	Load(ref Ref) (Record, error)
	Query(spec QuerySpec) (RecordSet, error)
	Related(from Ref, targetKind string) ([]Record, error)
	Schema(kind string) (Schema, bool)
	Rev() int64
}

// RecordWriter is the private mutation handle carried by Record so rec.Set/Relate/Archive work directly.
type RecordWriter interface {
	Patch(ref Ref, fields Map) (SaveResult, error)
	Relate(kind string, from, to Ref) (SaveResult, error)
	Unrelate(kind string, from, to Ref) (SaveResult, error)
	Archive(ref Ref) (SaveResult, error)
	Restore(ref Ref) (SaveResult, error)
}

// RecordCreator is the handle a subsystem creates records through, so it
// needs no import of the subsystem that stores them.
type RecordCreator interface {
	Create(kind string, fields Map) (Record, error)
}

// SaveResult is returned by Record mutations with the updated aggregate and store revision.
type SaveResult struct {
	record        Record
	rev           int64
	changedFields []string
	applyScreen   func(Screen) Screen
}

// NewSaveResult constructs a SaveResult value object.
func NewSaveResult(rec Record, rev int64, changed []string) SaveResult {
	return SaveResult{record: rec, rev: rev, changedFields: slices.Clone(changed)}
}

func (sr SaveResult) Record() Record          { return sr.record }
func (sr SaveResult) Rev() int64              { return sr.rev }
func (sr SaveResult) ChangedFields() []string { return slices.Clone(sr.changedFields) }

// Record is the central aggregate of the records subsystem (single noun instance).
type Record struct {
	ref          Ref
	schema       Schema
	raw          Map
	ancestry     map[string]Ref
	lineage      []LineageItem
	reader       GraphReader
	writer       RecordWriter
	mode         string
	defaultRoute *Route
	transient    bool
}

// NewRecord constructs an encapsulated Record aggregate.
func NewRecord(ref Ref, schema Schema, raw Map, reader GraphReader, writer RecordWriter) Record {
	copied := make(Map, len(raw))
	maps.Copy(copied, raw)
	return Record{
		ref:       ref,
		schema:    schema,
		raw:       copied,
		reader:    reader,
		writer:    writer,
		transient: reader == nil,
	}
}

// WithAncestry returns a copy carrying hop ancestry from Related().
func (r Record) WithAncestry(kind string, ancestor Ref) Record {
	next := r
	next.ancestry = make(map[string]Ref, len(r.ancestry)+1)
	maps.Copy(next.ancestry, r.ancestry)
	next.ancestry[kind] = ancestor
	return next
}

// InheritAncestry copies all recorded hop ancestors from prior onto r.
func (r Record) InheritAncestry(prior Record) Record {
	if len(prior.ancestry) == 0 {
		return r
	}
	next := r
	next.ancestry = make(map[string]Ref, len(r.ancestry)+len(prior.ancestry))
	maps.Copy(next.ancestry, prior.ancestry)
	maps.Copy(next.ancestry, r.ancestry)
	return next
}

func (r Record) Ref() Ref       { return r.ref }
func (r Record) Kind() string   { return r.ref.Kind }
func (r Record) Schema() Schema { return r.schema }

// Raw returns a cloned map of every stored property on this record (Law 1).
func (r Record) Raw() Map {
	out := make(Map, len(r.raw))
	maps.Copy(out, r.raw)
	return out
}

// WithProperties replaces a record's property projection without changing its identity.
func (r Record) WithProperties(properties Map) Record {
	r.raw = maps.Clone(properties)
	return r
}

// Field returns one populated Field (combining schema metadata and live value).
func (r Record) Field(name string) Field {
	def, ok := r.schema.FieldDef(name)
	if !ok {
		def = Field{Name: name, Label: name}
		if name == "archiveStatus" {
			def.Kind = FieldChoice
			def.Choices = []ChoiceOption{{Value: "active", Label: "Active"}, {Value: "archived", Label: "Archived", Tone: "muted"}}
		}
	}
	return r.populateField(def)
}

func (r Record) populateField(def Field) Field {
	def.Value = r.raw[def.Name]
	// Records from live sources can omit archiveStatus until it is set.
	// Their active status matches the collection's archive predicate.
	if def.Name == "archiveStatus" && (def.Value == nil || def.Value == "") {
		def.Value = "active"
	}
	if Args(def.presentation).Bool("status", false) && def.DisplayText() != "" {
		def.Tone = "status." + strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(def.DisplayText(), "-", "_"), " ", "_"))
	}
	if def.Kind == "" {
		def.Kind = inferFieldKind(def.Value)
	}
	if source := def.OptionsField(); source != "" {
		def = def.withOptions(stringList(r.raw[source]))
	}
	return def
}

// Fields returns EVERY property on this record — zero omitted (Law 1).
func (r Record) Fields() []Field {
	seen := make(map[string]bool, len(r.schema.Fields)+len(r.raw))
	out := make([]Field, 0, len(r.schema.Fields)+len(r.raw))
	for _, def := range r.schema.Fields {
		out = append(out, r.populateField(def))
		seen[def.Name] = true
	}
	extra := make([]string, 0)
	for k := range r.raw {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		out = append(out, r.Field(k))
	}
	return out
}

func inferFieldKind(v any) FieldKind {
	switch v.(type) {
	case bool:
		return FieldBool
	case int, int64, float64:
		return FieldNumber
	case Ref:
		return FieldRef
	case []string, []any, []Map:
		return FieldList
	case Map:
		return FieldObject
	default:
		return FieldText
	}
}

// FlagFields returns workspace status/flag properties present on the record.
func (r Record) FlagFields() []Field {
	names := []string{"starStatus", "pinStatus", "markStatus", "archiveStatus", "snoozedUntil"}
	out := make([]Field, 0, len(names))
	for _, name := range names {
		if _, ok := r.raw[name]; ok {
			out = append(out, r.Field(name))
		}
	}
	return out
}

// Ancestor returns the originating Ref recorded during Related() hops.
func (r Record) Ancestor(kind string) (Ref, bool) {
	ref, ok := r.ancestry[kind]
	return ref, ok
}

// Related traverses one or more relation hops (e.g. pane.Related("decision", "answer")).
func (r Record) Related(hops ...string) RecordSet {
	return NewRecordSet([]Record{r}, r.reader).Related(hops...)
}

// RouteAction returns the command declared by a navigation row.
func (r Record) RouteAction() (Command, bool) {
	action, ok := r.Field("action").Value.(Command)
	return action, ok
}

// WithDefaultRoute sets the destination of a configured navigation item.
func (r Record) WithDefaultRoute(route Route) Record {
	r.defaultRoute = &route
	return r
}

// DefaultRoute returns the default Route for this record.
func (r Record) DefaultRoute() Route {
	if r.defaultRoute != nil {
		return *r.defaultRoute
	}
	view := "show"
	if r.ref.Kind == "pane" {
		view = "screen"
	} else if r.ref.Kind == "noun" {
		// A noun opens the paged index of the records of the kind it names.
		return Route{View: "index", SetSpec: &QuerySpec{Kind: r.NamedKind()}}
	}
	ref := r.ref
	return Route{View: view, Ref: &ref}
}

// NamedKind returns the noun kind this record names: its "kind" property,
// else its own id (a noun record noun:task names "task").
func (r Record) NamedKind() string {
	if s, ok := r.raw["kind"].(string); ok && s != "" {
		return s
	}
	return r.ref.ID
}

// Route returns an explicit Route targeting this record.
func (r Record) Route(view string) Route {
	ref := r.ref
	return Route{View: view, Ref: &ref}
}

// Set updates one field through the record's writer handle.
func (r Record) Set(field string, value any) (SaveResult, error) {
	return r.Patch(Map{field: value})
}

// Patch updates multiple fields through the record's writer handle.
func (r Record) Patch(fields Map) (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	saved, err := r.writer.Patch(r.ref, fields)
	return saved.WithReader(r.reader), err
}

// Relate links this record to another record.
func (r Record) Relate(kind string, to Ref) (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Relate(kind, r.ref, to)
}

// Unrelate removes a relation from this record to another.
func (r Record) Unrelate(kind string, to Ref) (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Unrelate(kind, r.ref, to)
}

// Archive archives this record.
func (r Record) Archive() (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Archive(r.ref)
}

// Restore restores an archived record.
func (r Record) Restore() (SaveResult, error) {
	if r.writer == nil {
		return SaveResult{}, fmt.Errorf("record %s is read-only (no writer attached)", r.ref)
	}
	return r.writer.Restore(r.ref)
}

// NounKind implements Capable for Record.
func (r Record) NounKind() string { return r.ref.Kind }

// LocalMode implements Capable for Record.
func (r Record) LocalMode() string { return r.mode }

// InMode supplies the local binding mode of the surface presenting the record.
func (r Record) InMode(mode string) Record { r.mode = mode; return r }

// BindingFacts exposes runtime facts independently of editable properties.
func (r Record) BindingFacts() Map {
	facts := Map{"hasVariants": r.VariantCount() > 1}
	if source, ok := r.reader.(interface{ RecordBindingFacts(Record) Map }); ok {
		maps.Copy(facts, source.RecordBindingFacts(r))
	}
	return facts
}

// Capabilities returns live Noun.method actions valid for this Record.
func (r Record) Capabilities() []Capability {
	if r.writer == nil {
		return nil
	}
	kind := r.ref.Kind
	caps := []Capability{
		{
			Name:  kind + ".archive",
			Hint:  "archive " + kind,
			Owner: r.ref,
			Apply: func(rs RunState, _ Args) RunState {
				saved, err := r.Archive()
				return r.applyRecordChange(rs, saved, err)
			},
		},
		{
			Name:  "record.set",
			Hint:  "set field",
			Owner: r.ref,
			Apply: r.setProperty,
		},
		{
			Name:  "record.cycle",
			Hint:  "cycle property",
			Owner: r.ref,
			Apply: r.cycleProperty,
		},
		{
			Name:  "record.prop.cycle",
			Hint:  "cycle property",
			Owner: r.ref,
			Apply: r.cycleProperty,
		},
		{
			Name:  "record.prop.set",
			Hint:  "set property",
			Owner: r.ref,
			Apply: r.setProperty,
		},
		{
			Name:  "record.prop.toggle",
			Hint:  "toggle property",
			Owner: r.ref,
			Apply: r.toggleProperty,
		},
		{
			Name:  "record.archive",
			Hint:  "archive record",
			Owner: r.ref,
			Apply: func(rs RunState, _ Args) RunState {
				saved, err := r.Archive()
				return r.applyRecordChange(rs, saved, err)
			},
		},
		{
			Name:  "record.star",
			Hint:  "toggle star",
			Owner: r.ref,
			Apply: func(rs RunState, _ Args) RunState {
				next := "starred"
				if r.Field("starStatus").DisplayText() == "starred" {
					next = "unstarred"
				}
				saved, err := r.Set("starStatus", next)
				return r.applyRecordChange(rs, saved, err)
			},
		},
		{
			Name:  "record.markRead",
			Hint:  "mark read",
			Owner: r.ref,
			Apply: r.markRead,
		},
		{
			Name:  "record.markUnread",
			Hint:  "mark unread",
			Owner: r.ref,
			Apply: r.markUnread,
		},
		{
			Name:  "record.toggleRead",
			Hint:  "toggle read",
			Owner: r.ref,
			Apply: r.toggleRead,
		},
	}
	if r.hasTitleProperty() {
		caps = append(caps, Capability{
			Name:  "record.rename",
			Hint:  "rename record",
			Owner: r.ref,
			Apply: r.renameTitle,
		})
	}
	return caps
}

// Group pairs one label with a flat RecordSet.
type Group struct {
	header  Record
	tone    string
	total   int
	page    int
	section string
	Label   string
	Items   RecordSet
}

// NewGroup creates a Group value object.
func NewGroup(label string, items RecordSet) Group { return Group{Label: label, Items: items} }

func (g Group) Header() Record { return g.header }

func (g Group) Tone() string                    { return g.tone }
func (g Group) Total() int                      { return g.total }
func (g Group) Page() int                       { return g.page }
func (g Group) Section() string                 { return g.section }
func (g Group) withItems(items RecordSet) Group { g.Items = items; return g }

// Rename returns a copy with a new label.
func (g Group) Rename(label string) Group { g.Label = label; return g }

// RecordSet is a flat 1-D collection of Records supporting multi-hop traversal and pure transforms.
type RecordSet struct {
	fields []Field
	items  []Record
	reader GraphReader
	meta   Map

	// Pagination state (see pagination.go). page is nil on an unpaged set;
	// query is the spec that produced the set, so any page of it can be
	// asked of reader; allItems is the whole collection of a set that was
	// paged in memory.
	page            *Pagination
	defaultPageSize int
	query           *QuerySpec
	allItems        []Record
	hasTransient    bool
}

func (s RecordSet) refreshRecord(prior Ref, fresh Record) RecordSet {
	s.items = refreshRecordItems(s.items, prior, fresh)
	s.allItems = refreshRecordItems(s.allItems, prior, fresh)
	s.hasTransient = containsTransient(s.items)
	return s
}

func refreshRecordItems(items []Record, prior Ref, fresh Record) []Record {
	var next []Record
	for i, item := range items {
		if item.Ref() != prior {
			continue
		}
		if next == nil {
			next = slices.Clone(items)
		}
		next[i] = fresh.InheritAncestry(item).InMode(item.LocalMode())
	}
	if next != nil {
		return next
	}
	return items
}

// NewRecordSet constructs an unpaged in-memory RecordSet value object.
func NewRecordSet(items []Record, reader GraphReader) RecordSet {
	cloned := slices.Clone(items)
	return RecordSet{items: cloned, reader: reader, defaultPageSize: DefaultPageSize, hasTransient: containsTransient(cloned)}
}

// WithMeta returns a copy carrying query-level metadata.
func (s RecordSet) WithMeta(meta Map) RecordSet {
	s.meta = maps.Clone(meta)
	return s
}

// WithMetaOf returns a copy carrying other's query-level metadata.
func (s RecordSet) WithMetaOf(other RecordSet) RecordSet { return s.WithMeta(other.meta) }

// Meta returns a query-level metadata string for key.
func (s RecordSet) Meta(key string) string {
	return Args(s.meta).String(key, "")
}

func (s RecordSet) Len() int        { return len(s.items) }
func (s RecordSet) Empty() bool     { return len(s.items) == 0 }
func (s RecordSet) Items() []Record { return slices.Clone(s.items) }

// At returns the Record at index i when in bounds.
func (s RecordSet) At(i int) (Record, bool) {
	if i < 0 || i >= len(s.items) {
		return Record{}, false
	}
	return s.items[i], true
}

// First returns the first Record in the set.
func (s RecordSet) First() (Record, bool) { return s.At(0) }

// Related traverses one or more relation hops across the entire set, preserving hop ancestry.
func (s RecordSet) Related(hops ...string) RecordSet {
	if s.reader == nil || len(hops) == 0 {
		return NewRecordSet(nil, s.reader)
	}
	cur := s.items
	for _, hop := range hops {
		seen := map[Ref]bool{}
		var next []Record
		for _, item := range cur {
			linked, err := s.reader.Related(item.Ref(), hop)
			if err != nil {
				continue
			}
			for _, rec := range linked {
				if seen[rec.Ref()] {
					continue
				}
				seen[rec.Ref()] = true
				rec = rec.InheritAncestry(item).WithAncestry(item.Kind(), item.Ref())
				next = append(next, rec)
			}
		}
		cur = next
	}
	return NewRecordSet(cur, s.reader)
}

// Filter returns records matching spec.
func (s RecordSet) Filter(spec FilterSpec) RecordSet {
	if !spec.Active() {
		return s
	}
	match := spec.matcher(s.AllFields()...)
	out := make([]Record, 0, len(s.items))
	for _, rec := range s.items {
		if match(rec) {
			out = append(out, rec)
		}
	}
	return NewRecordSet(out, s.reader).WithFields(s.AllFields()).WithMeta(s.meta)
}

// Where filters records where field equals value (by DisplayText).
// A list value keeps the records matching any of its entries.
func (s RecordSet) Where(field string, value any) RecordSet {
	wants := map[string]bool{}
	switch list := value.(type) {
	case []any:
		for _, v := range list {
			wants[fmt.Sprint(v)] = true
		}
	case []string:
		for _, v := range list {
			wants[v] = true
		}
	default:
		wants[fmt.Sprint(value)] = true
	}
	out := make([]Record, 0, len(s.items))
	for _, rec := range s.items {
		prop := rec.Field(field)
		if wants[prop.DisplayText()] {
			out = append(out, rec)
			continue
		}
		if ref, ok := prop.AsRef(); ok && (wants[ref.String()] || wants[ref.ID]) {
			out = append(out, rec)
		}
	}
	return s.furtherProjection(out)
}

// furtherProjection retains traversal when a view selects and orders the
// records of a collection independently of its query pagination.
func (s RecordSet) furtherProjection(items []Record) RecordSet {
	return NewRecordSet(items, s.reader).WithMeta(s.meta)
}

// SortBy returns a new RecordSet sorted by field.
func (s RecordSet) SortBy(field string, desc bool) RecordSet {
	return s.OrderBy([]SortRule{{Field: field, Desc: desc}})
}

// OrderBy applies ordered property priorities with a stable tie break.
func (s RecordSet) OrderBy(rules []SortRule) RecordSet {
	if len(rules) == 0 {
		return s
	}
	out := s.Items()
	slices.SortStableFunc(out, func(a, b Record) int {
		for _, rule := range rules {
			x, y := a.Field(rule.Field), b.Field(rule.Field)
			order := compareProperty(x, y)
			if order == 0 {
				continue
			}
			if rule.Desc {
				return -order
			}
			return order
		}
		return 0
	})
	return s.furtherProjection(out).WithFields(s.fields)
}

func compareProperty(a, b Field) int {
	x, y := a.DisplayText(), b.DisplayText()
	if x == "" || y == "" {
		return strings.Compare(x, y)
	}
	left, leftErr := strconv.ParseFloat(x, 64)
	right, rightErr := strconv.ParseFloat(y, 64)
	leftNumber := a.Kind == FieldNumber && leftErr == nil
	rightNumber := b.Kind == FieldNumber && rightErr == nil
	switch {
	case leftNumber && rightNumber:
		return cmp.Compare(left, right)
	case leftNumber:
		return -1
	case rightNumber:
		return 1
	default:
		return strings.Compare(strings.ToLower(x), strings.ToLower(y))
	}
}

// Limit caps the set to at most n items.
func (s RecordSet) Limit(n int) RecordSet {
	if n <= 0 || n >= len(s.items) {
		return s
	}
	return NewRecordSet(s.items[:n], s.reader).WithFields(s.fields).WithMeta(s.meta)
}

// AllFields returns the union of every Field definition across the set.
func (s RecordSet) AllFields() []Field {
	seen := map[string]bool{}
	var out []Field
	for _, field := range s.fields {
		if seen[field.Name] {
			continue
		}
		field.Value = nil
		field.Choices = slices.Clone(field.Choices)
		out = append(out, field)
		seen[field.Name] = true
	}
	for _, rec := range s.items {
		for _, f := range rec.Fields() {
			if seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			f.Value = nil
			f.Choices = slices.Clone(f.Choices)
			out = append(out, f)
		}
	}
	return out
}

// WithFields retains the source property vocabulary even when a projection has no rows.
func (s RecordSet) WithFields(fields []Field) RecordSet {
	s.fields = slices.Clone(fields)
	for i := range s.fields {
		s.fields[i].Value = nil
		s.fields[i].Choices = slices.Clone(s.fields[i].Choices)
	}
	return s
}

// PossibleValues returns schema choices + observed values with counts for field.
func (s RecordSet) PossibleValues(field string) []ChoiceOption {
	var declared []ChoiceOption
	for _, definition := range s.AllFields() {
		if definition.Name == field {
			declared = definition.Choices
			break
		}
	}
	return s.possibleValues(field, declared)
}

func (s RecordSet) possibleValues(field string, declared []ChoiceOption) []ChoiceOption {
	labels := map[string]string{}
	tones := map[string]string{}
	var order []string
	add := func(val, label, tone string) {
		if _, ok := labels[val]; !ok {
			order = append(order, val)
			labels[val] = label
			tones[val] = tone
		}
	}
	for _, choice := range declared {
		add(choice.Value, choice.Label, choice.Tone)
	}
	for _, rec := range s.items {
		f := rec.Field(field)
		for _, ch := range f.Choices {
			add(ch.Value, ch.Label, ch.Tone)
		}
		val := f.DisplayText()
		if val != "" {
			add(val, val, f.Tone)
		}
	}
	out := make([]ChoiceOption, 0, len(order))
	for _, val := range order {
		count := 0
		predicate := PropertyPredicate{Field: field, Op: "eq", Value: val}
		for _, record := range s.items {
			if predicate.matches(record.Field(field)) {
				count++
			}
		}
		out = append(out, ChoiceOption{Value: val, Label: labels[val], Tone: tones[val], Count: count})
	}
	return out
}

// PossibleValuesWithEmpty includes the zero-valued records alongside concrete choices.
func (s RecordSet) PossibleValuesWithEmpty(field string) []ChoiceOption {
	return s.withEmptyOption(field, s.PossibleValues(field))
}

func (s RecordSet) withEmptyOption(field string, options []ChoiceOption) []ChoiceOption {
	count := 0
	for _, record := range s.items {
		if (PropertyPredicate{Op: "empty"}).matches(record.Field(field)) {
			count++
		}
	}
	if count > 0 {
		options = append(options, ChoiceOption{Value: "", Label: "(empty)", Count: count})
	}
	return options
}

// GroupBy partitions the set by a field or transformed field value in source order.
func (s RecordSet) GroupBy(expr string) []Group {
	return s.groupBy(expr, time.Now())
}

func (s RecordSet) groupBy(expr string, now time.Time) []Group {
	fn, field := ParseGroupExpr(expr)
	buckets := map[string][]Record{}
	var order []string
	for _, rec := range s.items {
		label := groupLabel(fn, rec.Field(field), now)
		if _, ok := buckets[label]; !ok {
			order = append(order, label)
		}
		buckets[label] = append(buckets[label], rec)
	}
	out := make([]Group, 0, len(order))
	for _, label := range order {
		out = append(out, NewGroup(label, NewRecordSet(buckets[label], s.reader)))
	}
	return out
}

// Sample gives a preview its own resolution context. Only the explicit save
// action reaches the original writer, even when the field is a nested object.
func (r Record) Sample(reader GraphReader) Record {
	r.reader, r.writer, r.raw = reader, nil, CopyJSONMap(r.raw)
	return r
}

// Project transforms records without losing the collection's page or field metadata.
func (s RecordSet) Project(reader GraphReader, fn func(Record) Record) RecordSet {
	project := func(rows []Record) []Record {
		out := slices.Clone(rows)
		for i, row := range out {
			out[i] = fn(row)
		}
		return out
	}
	s.items, s.allItems, s.reader = project(s.items), project(s.allItems), reader
	return s
}
