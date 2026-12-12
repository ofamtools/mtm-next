package records

import (
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// Records is the records subsystem's entry point: Load, Query, Execute and
// Create, the ambient scope they run in, and the noun hierarchy Create
// links by. Everything else lives on the Record, RecordSet and QueryResult
// they return.
type Records struct {
	engine *engine
}

// OpenStore opens a database for records and its configured sources.
func OpenStore(dsn string) (*data.Store, error) { return openStore(dsn) }

// New returns the records subsystem over store, writing as DefaultActor.
func New(store *data.Store) *Records { return &Records{engine: newEngine(store)} }

// Load returns the live record ref names.
func (r *Records) Load(ref values.Ref) (values.Record, error) { return r.engine.Load(ref) }

// Query returns the live records spec selects.
func (r *Records) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return r.engine.Query(spec)
}

// Create stores a new record of kind and returns it live.
func (r *Records) Create(kind string, fields values.Map) (values.Record, error) {
	return r.engine.Create(kind, fields)
}

// CreateWithPatches stores a new record alongside related property edits.
func (r *Records) CreateWithPatches(kind string, fields values.Map, patches []values.PropertyPatch) (values.Record, error) {
	return r.engine.createWithPatches(kind, fields, patches, nil)
}

// CreateFrom stores a new record of kind made from sources: it is linked to
// each, and inherits their flat outgoing lineage (values.MergeLineage).
func (r *Records) CreateFrom(kind string, fields values.Map, sources ...values.Record) (values.Record, error) {
	return r.engine.CreateFrom(kind, fields, sources...)
}

// Execute runs spec and returns its rows with their provenance: database,
// spec, revision, time and duration.
func (r *Records) Execute(spec values.QuerySpec) (values.QueryResult, error) {
	return r.engine.QueryProvenance(spec)
}

// DB returns the key the instance's database is known by: the key it was
// registered under.
func (r *Records) DB() string { return r.engine.DB() }

// In returns the instance working inside scope: what it creates is linked
// to the scope's active records.
func (r *Records) In(scope values.Scope) *Records { return &Records{engine: r.engine.In(scope)} }

// WithAmbientScope supplies live defaults for creation in this instance.
// Explicit scope references take precedence over defaults of the same kind.
func (r *Records) WithAmbientScope(scope func() values.Scope) *Records {
	return &Records{engine: r.engine.withAmbientScope(scope)}
}

// Scope returns the explicit scope supplied to In.
func (r *Records) Scope() values.Scope { return r.engine.Scope() }

// Hierarchy returns every noun's place in the graph, by kind.
func (r *Records) Hierarchy() map[string]values.HierarchySpec { return r.engine.Hierarchy() }

// HasSchema reports whether kind has a registered schema in the live store.
func (r *Records) HasSchema(kind string) bool {
	_, ok := r.engine.store.Registry().Get(kind)
	return ok
}

// RegisterSchema registers or updates a noun schema in the live store registry.
func (r *Records) RegisterSchema(schema data.Schema) {
	r.engine.store.Registry().Register(schema)
	r.engine.entities.DeleteKind(schema.Kind)
	r.engine.deps.Invalidate(nil, []string{schema.Kind}, nil)
}

// SetHierarchy declares kind's immediate parent kind and the refs it
// originates; records created from then on are linked by it.
func (r *Records) SetHierarchy(kind, parent string, refs []string) {
	r.engine.SetHierarchy(kind, parent, refs)
}

// SetPath names a shortcut on kind: Singular(name) walks hops.
func (r *Records) SetPath(kind, name string, hops []string) { r.engine.SetPath(kind, name, hops) }

// SetPresentation attaches a declarative NounPresentation for kind.
func (r *Records) SetPresentation(kind string, spec *values.NounPresentation) {
	r.engine.SetPresentation(kind, spec)
}

// SetPresentations replaces the live declarative NounPresentation table.
func (r *Records) SetPresentations(all map[string]*values.NounPresentation) {
	r.engine.SetPresentations(all)
}

// named returns the instance with its database known by key.
func (r *Records) named(key string) *Records { return &Records{engine: r.engine.Named(key)} }

// PatchMany applies all property edits in one transaction and change set.
func (r *Records) PatchMany(patches []values.PropertyPatch) error {
	return r.engine.patchMany(patches)
}

// Reader returns the graph reader other subsystems resolve records with.
func (r *Records) Reader() values.GraphReader { return r.engine }

// Creator returns the handle other subsystems create records through.
func (r *Records) Creator() values.RecordCreator { return r.engine }

// Writer returns the mutation handle other subsystems use for records.
func (r *Records) Writer() values.RecordWriter { return r.engine }

// Undo takes back this actor's latest record change through the store history.
func (r *Records) Undo() (values.ChangeResult, error) { return r.engine.Undo() }

// PreviewUndo finds the undoable change set matching scope and builds a live
// before/after diff preview of every affected field, record, and relation.
func (r *Records) PreviewUndo(scope values.UndoScope) (values.UndoPreview, error) {
	return r.engine.PreviewUndo(scope)
}

// UndoScoped takes back the actor's latest change set matching scope (or a
// pinned ChangeSet number) through UndoChangeSet.
func (r *Records) UndoScoped(scope values.UndoScope) (values.ChangeResult, error) {
	return r.engine.UndoScoped(scope)
}

// EntityCache returns the shared normalized entity cache for this Records instance.
func (r *Records) EntityCache() *values.EntityCache { return r.engine.EntityCache() }

// DependencyIndex returns the shared O(1) reverse dependency index for this Records instance.
func (r *Records) DependencyIndex() *values.DependencyIndex { return r.engine.DependencyIndex() }

// SyncExternalRev queries SQLite for external writers' change sets since the
// last known revision, updates or evicts affected EntityCache entries,
// invalidates affected DependencyIndex subscribers, and advances Rev().
func (r *Records) SyncExternalRev() (changed bool, changedRefs []values.Ref, changedKinds []string) {
	return r.engine.syncExternalRev()
}

// OverRefs resolves a collection ref or list of refs into target record refs.
func (r *Records) OverRefs(over any, depth int) ([]values.Ref, error) {
	return r.engine.OverRefs(over, depth)
}

// Schemas lists registered noun schemas (optionally filtered to one kind).
func (r *Records) Schemas(kind string) []data.Schema { return r.engine.Schemas(kind) }

// CreateWithOptions creates a record with explicit ID, actor, and auto-claim.
func (r *Records) CreateWithOptions(spec CreateSpec) (values.Record, error) {
	return r.engine.CreateWithOptions(spec)
}

// PatchWithOptions patches a record with optional revision guard and actor.
func (r *Records) PatchWithOptions(spec PatchSpec) (values.Record, error) {
	return r.engine.PatchWithOptions(spec)
}

// RelateEdge adds a relation edge and returns the relation and change set.
func (r *Records) RelateEdge(from values.Ref, relation string, to values.Ref, actorID string) (values.Map, error) {
	return r.engine.RelateEdge(from, relation, to, actorID)
}

// UnrelateEdge removes a relation edge and returns the change set.
func (r *Records) UnrelateEdge(from values.Ref, relation string, to values.Ref, actorID string) (values.Map, error) {
	return r.engine.UnrelateEdge(from, relation, to, actorID)
}

// RelatedEdges returns both relation edges and related records for ref.
func (r *Records) RelatedEdges(ref values.Ref, relation, direction string) (values.Map, error) {
	return r.engine.RelatedEdges(ref, relation, direction)
}

// UndoChangeSet undoes a specific change set (or up to it when to is true).
func (r *Records) UndoChangeSet(changeSet int64, to bool, onLater, actorID string) ([]data.UndoResult, error) {
	return r.engine.UndoChangeSet(changeSet, to, onLater, actorID)
}

// ApplyPropOp applies set, toggle, or cycle to one record property.
func (r *Records) ApplyPropOp(ref values.Ref, op, prop string, value any, vals []any, dir int, actorID string) (values.Map, error) {
	return r.engine.ApplyPropOp(ref, op, prop, value, vals, dir, actorID)
}

// SearchRecords executes full query/search syntax with pagination and filters.
func (r *Records) SearchRecords(args values.Args) (values.Map, error) {
	return r.engine.SearchRecords(args)
}

// QueryAgentQueue returns queued agent tasks hydrated with notes and context.
func (r *Records) QueryAgentQueue(filter data.AgentQueueFilter) ([]data.AgentQueueItem, error) {
	return r.engine.QueryAgentQueue(filter)
}

// ResolveProjectCwd resolves defaultDir or directory relation for a task/project.
func (r *Records) ResolveProjectCwd(taskID string) string {
	return r.engine.ResolveProjectCwd(taskID)
}

// RefinerHandoff builds the refinement prompt and target count for raw sources.
func (r *Records) RefinerHandoff(project string, sources []string) (string, string, int, error) {
	return r.engine.RefinerHandoff(project, sources)
}

// RefinerPropose records proposed task refinements against raw sources.
func (r *Records) RefinerPropose(req data.RefineProposalRequest, pane string, autoAccept, foldOriginals bool, actorID string) (any, error) {
	return r.engine.RefinerPropose(req, pane, autoAccept, foldOriginals, actorID)
}

// RefinerAction executes approve, approve_queue, leave_raw, or deny on proposals.
func (r *Records) RefinerAction(op string, sources, items []string, queueName string, foldOriginals bool, actorID string) (any, error) {
	return r.engine.RefinerAction(op, sources, items, queueName, foldOriginals, actorID)
}
