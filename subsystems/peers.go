package subsystems

import (
	"maps"
	"slices"
	"strconv"

	"ofam.dev/mtm-next/subsystems/values"
)

// peerReader is one values.GraphReader over the record store and the peer
// subsystems that answer a noun of their own (the filesystem's file): a
// peer's kind reads from that peer, every other kind from primary. The UI
// reads through it, so a peer's records open and page like any other.
type peerReader struct {
	primary       values.GraphReader
	peers         map[string]values.GraphReader
	readers       []values.GraphReader
	subjects      []subjectReader
	panes         values.PaneLiveness
	paneLifecycle *values.PaneLifecycle
	pages         values.PageSource
	entities      *values.EntityCache
	deps          *values.DependencyIndex
	syncLocal     interface{ SyncLocalWrites() }
}

var (
	_ values.PaneLiveness      = peerReader{}
	_ values.PaneHostObserver  = peerReader{}
	_ values.EntityCacheSource = peerReader{}
)

// EntityCache returns the shared normalized entity cache backing this reader.
func (r peerReader) EntityCache() *values.EntityCache { return r.entities }

// DependencyIndex returns the shared O(1) reverse dependency index backing this reader.
func (r peerReader) DependencyIndex() *values.DependencyIndex { return r.deps }

// SyncLocalWrites reconciles any in-process store writes that bypassed the records engine.
func (r peerReader) SyncLocalWrites() {
	if r.syncLocal != nil {
		r.syncLocal.SyncLocalWrites()
	}
}

// PaneHostState asks the terminal host what it knows about pane paneID. With
// no host attached nothing is known, and the caller can check the PID.
func (r peerReader) PaneHostState(paneID string) values.PaneHostState {
	return values.PaneHostStateOf(r.panes, paneID)
}

// PaneLive reports whether pane paneID still runs in the terminal host.
func (r peerReader) PaneLive(paneID string) (live, known bool) {
	return r.PaneHostState(paneID).Liveness()
}

func (r peerReader) PaneProcessLive(pid int, command, harness string) bool {
	probe, ok := r.panes.(values.PaneProcessLiveness)
	return ok && probe.PaneProcessLive(pid, command, harness)
}

func (r peerReader) RecordBindingFactNames(values.Record) []string { return []string{"liveProcess"} }

func (r peerReader) RecordBindingFacts(record values.Record) values.Map {
	if record.Kind() != "pane" {
		return nil
	}
	if r.paneLifecycle != nil && r.paneLifecycle.PaneExited(record.Ref().ID) {
		return values.Map{"liveProcess": false}
	}
	var cfg values.PanesNavConfig
	if r.pages != nil {
		page, found, err := r.pages.PageConfig("panes")
		if err == nil && found {
			for _, region := range page.Regions {
				if region.Source.Panes != nil {
					cfg = *region.Source.Panes
					break
				}
			}
		}
	}
	return values.Map{"liveProcess": cfg.IsLive(record, r)}
}

var _ values.GraphReader = peerReader{}

func newPeerReader(primary values.GraphReader) *peerReader {
	return &peerReader{primary: primary, peers: make(map[string]values.GraphReader)}
}

func (r *peerReader) add(reader values.GraphReader, kinds ...string) {
	for _, kind := range kinds {
		r.peers[kind] = reader
	}
	r.readers = append(r.readers, reader)
}

// serve answers kinds from stored, which lays what the store keeps over what
// source reads; a change on source's side still counts as a change here.
func (r *peerReader) serve(stored, source values.GraphReader, kinds ...string) {
	for _, kind := range kinds {
		r.peers[kind] = stored
	}
	r.readers = append(r.readers, source)
}

func (r peerReader) reader(kind string) values.GraphReader {
	if peer, ok := r.peers[kind]; ok {
		return peer
	}
	return r.primary
}

func (r peerReader) owner(ref values.Ref) values.GraphReader {
	for _, peer := range r.subjects {
		if peer.Handles(ref) {
			return peer
		}
	}
	return r.reader(ref.Kind)
}
func (r peerReader) Load(ref values.Ref) (values.Record, error) {
	rec, err := r.owner(ref).Load(ref)
	return rec.WithReader(r), err
}

func (r peerReader) QueryListingFields(kind string) []string {
	return values.QueryListingFields(r.reader(kind), kind)
}

func (r peerReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var live []values.Record
	for _, peer := range r.subjects {
		set, err := peer.Query(values.QuerySpec{Kind: spec.Kind, IncludeArchived: true})
		if err != nil {
			return values.RecordSet{}, err
		}
		live = append(live, set.Items()...)
	}
	if len(live) == 0 {
		set, err := r.reader(spec.Kind).Query(spec)
		return set.WithReader(r), err
	}
	all := spec
	all.Page = nil
	all.Limit = 0
	all.Hops = nil
	stored, err := r.reader(spec.Kind).Query(all)
	if err != nil {
		return values.RecordSet{}, err
	}
	rows := stored.Items()
	seen := map[values.Ref]bool{}
	for _, rec := range live {
		seen[rec.Ref()] = true
	}
	merged := make([]values.Record, 0, len(rows)+len(live))
	for _, rec := range rows {
		if !seen[rec.Ref()] {
			merged = append(merged, rec)
		}
	}
	merged = append(merged, live...)
	return spec.SelectRecords(merged, r).WithReader(r), nil
}

func (r peerReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	return r.owner(from).Related(from, targetKind)
}

func (r peerReader) Schema(kind string) (values.Schema, bool) { return r.reader(kind).Schema(kind) }

// PeerKinds lists the nouns a peer answers instead of the primary reader.
func (r peerReader) PeerKinds() []string { return slices.Sorted(maps.Keys(r.peers)) }

// SchemaKinds lists known schema kinds from primary and peer readers.
func (r peerReader) SchemaKinds() []string {
	var kinds []string
	if primary, ok := r.primary.(interface{ SchemaKinds() []string }); ok {
		kinds = append(kinds, primary.SchemaKinds()...)
	}
	for kind := range r.peers {
		kinds = append(kinds, kind)
	}
	return kinds
}

// Rev grows with a change on any side.
func (r peerReader) Rev() int64 {
	rev := r.primary.Rev()
	for _, peer := range r.readers {
		rev += peer.Rev()
	}
	return rev
}

// NonIndexedRev sums revisions from config and non-record peer readers that do
// not publish fine-grained mutations into DependencyIndex.
func (r peerReader) NonIndexedRev() int64 {
	var rev int64
	if primary, ok := r.primary.(interface{ NonIndexedRev() int64 }); ok {
		rev = primary.NonIndexedRev()
	}
	for _, peer := range r.readers {
		if r.deps != nil && values.DependencyIndexOf(peer) == r.deps {
			continue
		}
		if nr, ok := peer.(interface{ NonIndexedRev() int64 }); ok {
			rev += nr.NonIndexedRev()
			continue
		}
		rev += peer.Rev()
	}
	return rev
}

// subjectReader participates by live address, allowing stored and runtime instances of one noun.
type subjectReader interface {
	values.GraphReader
	Handles(values.Ref) bool
}

func (r *peerReader) addSubjects(reader subjectReader) {
	r.subjects = append(r.subjects, reader)
	r.readers = append(r.readers, reader)
}
func (r peerReader) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	reader := r.owner(ref)
	if edges, ok := reader.(interface {
		Relations(values.Ref) ([]values.RelativeRelation, error)
	}); ok {
		return edges.Relations(ref)
	}
	return nil, nil
}

// RelatedBatch dispatches each live address to its owner, preserving batching
// across stored records while letting every peer use the same optional contract.
func (r peerReader) RelatedBatch(from []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	byOwner := map[string][]values.Ref{}
	owners := map[string]values.GraphReader{}
	for _, ref := range from {
		key, owner := "primary", r.primary
		if peer, ok := r.peers[ref.Kind]; ok {
			key, owner = "kind:"+ref.Kind, peer
		}
		for i, peer := range r.subjects {
			if peer.Handles(ref) {
				key, owner = "subject:"+strconv.Itoa(i), peer
				break
			}
		}
		owners[key] = owner
		byOwner[key] = append(byOwner[key], ref)
	}
	out := make(map[values.Ref]map[string][]values.Record, len(from))
	for key, refs := range byOwner {
		batch, err := values.ReadRelatedBatch(owners[key], refs, hops)
		if err != nil {
			return nil, err
		}
		for ref, linked := range batch {
			out[ref] = linked
			for hop, rows := range linked {
				for i := range rows {
					rows[i] = rows[i].WithReader(r)
				}
				linked[hop] = rows
			}
		}
	}
	return out, nil
}

// QueryChangeSource forwards the primary store change feed. Mounted values
// still compare the outer graph revision to detect changes from other peers.
func (r peerReader) QueryChangeSource() values.QueryChangeReader {
	return values.QueryChangeSource(r.primary)
}

// QueryStoreRevisionWeight counts how often the same store contributes to Rev.
func (r peerReader) QueryStoreRevisionWeight(source values.QueryChangeReader) int64 {
	weight := values.QueryStoreRevisionWeight(r.primary, source)
	for _, peer := range r.readers {
		weight += values.QueryStoreRevisionWeight(peer, source)
	}
	return weight
}
