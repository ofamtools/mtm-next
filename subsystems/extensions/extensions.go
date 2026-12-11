// Package extensions discovers declarative extension bundle directories and
// executable o-* extension binaries, syncs their health and metadata into
// extension records, and exposes their declarative config contributions
// (pages, nouns, verbs, bindings, routes, settings, themes, handlers) for the
// universal config pipeline.
package extensions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"time"

	extext "ofam.dev/mtm-next/ext/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

// Options tunes extension discovery and binary probing.
type Options struct {
	// Catalog overrides embedded OFAM catalog data when non-nil.
	Catalog []CatalogEntry
	// BinDir is the installation destination (default ~/bin).
	BinDir string
	// Installer substitutes installation I/O, including in offline tests.
	Installer func(context.Context, string, string) (InstallResult, error)

	// BundlesDir is the declarative extensions directory (e.g.
	// <configDir>/extensions). Empty skips bundle directory scanning.
	BundlesDir string
	// Tools lists executable tool names or paths to probe. Nil defaults to
	// DefaultTools plus any o-* executables discovered in SearchDirs.
	Tools []string
	// SearchDirs are directories searched for tool binaries before PATH.
	SearchDirs []string
	// DisablePATH restricts binary lookup to SearchDirs and explicit paths.
	DisablePATH bool
	// MaxProcesses caps concurrent binary probes (default 4).
	MaxProcesses int
	// ProbeTimeout bounds each probe invocation (default 2s).
	ProbeTimeout time.Duration
	// MaxProbeOutput caps stdout bytes captured per probe (default 512 KiB).
	MaxProbeOutput int
	// ProbeOnStart overrides the extensions.probeTools setting when non-nil.
	ProbeOnStart *bool
}

// Extensions is the extensions subsystem entry point.
type Extensions struct {
	engine *engine
}

// New returns an Extensions subsystem backed by the given record handles.
// Any nil handle skips record persistence while still returning discovered
// results and declarative contributions.
func New(opts Options, reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator) *Extensions {
	return &Extensions{engine: newEngine(opts, reader, writer, creator)}
}

// Discover loads declarative bundles and probes configured executables,
// upserting extension records and updating the live contribution snapshot.
func (x *Extensions) Discover(ctx context.Context) ([]Result, error) {
	return x.engine.discover(ctx, true)
}

// SyncBundles loads declarative bundle directories and upserts their extension
// records without executing external tool binaries.
func (x *Extensions) SyncBundles() ([]Result, error) {
	return x.engine.discover(context.Background(), false)
}

// Results returns a snapshot of the most recent discovery results.
func (x *Extensions) Results() []Result { return x.engine.resultsSnapshot() }

// Contributions returns every non-empty declarative contribution from the most
// recent discovery, ordered probed binaries first, then bundle directories.
func (x *Extensions) Contributions() []values.ConfigContribution {
	return x.engine.contributionsSnapshot(false)
}

// ProbedContributions returns non-empty declarative contributions discovered
// from probed binaries (excluding files already read directly from configDir).
func (x *Extensions) ProbedContributions() []values.ConfigContribution {
	return x.engine.contributionsSnapshot(true)
}

type engine struct {
	toolScan   sync.Mutex
	toolsReady bool

	mu      sync.RWMutex
	opts    Options
	reader  values.GraphReader
	writer  values.RecordWriter
	creator values.RecordCreator
	sem     chan struct{}
	results []Result
	probed  []values.ConfigContribution
	all     []values.ConfigContribution
}

func newEngine(opts Options, reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator) *engine {
	if opts.MaxProcesses <= 0 {
		opts.MaxProcesses = DefaultMaxProcesses
	}
	if opts.ProbeTimeout <= 0 {
		opts.ProbeTimeout = DefaultProbeTimeout
	}
	if opts.MaxProbeOutput <= 0 {
		opts.MaxProbeOutput = DefaultMaxProbeOutput
	}
	return &engine{
		opts:    opts,
		reader:  reader,
		writer:  writer,
		creator: creator,
		sem:     make(chan struct{}, opts.MaxProcesses),
	}
}

func (e *engine) discover(ctx context.Context, probeBinaries bool) ([]Result, error) {
	var errs []error

	bundles, err := LoadBundlesDir(e.opts.BundlesDir)
	if err != nil {
		errs = append(errs, err)
	}

	var probedResults []Result
	if probeBinaries {
		tools := e.toolTargets()
		probedResults = make([]Result, len(tools))
		var wg sync.WaitGroup
		for i, tool := range tools {
			wg.Add(1)
			go func() {
				defer wg.Done()
				probedResults[i] = e.probeTool(ctx, tool)
			}()
		}
		wg.Wait()
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
		}
	}

	merged, probedContribs, allContribs := combineDiscovery(probedResults, bundles)

	if e.reader != nil && e.writer != nil && e.creator != nil {
		existing, err := e.loadExisting()
		if err != nil {
			errs = append(errs, fmt.Errorf("extensions: list existing: %w", err))
		} else {
			for i := range merged {
				if err := e.upsert(&merged[i], existing); err != nil {
					errs = append(errs, fmt.Errorf("extensions: record %s: %w", merged[i].Name, err))
				}
			}
		}
	}

	e.mu.Lock()
	e.results = cloneResults(merged)
	e.probed = cloneContributions(probedContribs)
	e.all = cloneContributions(allContribs)
	e.mu.Unlock()

	return merged, errors.Join(errs...)
}

func (e *engine) toolTargets() []string {
	var tools []string
	if e.opts.Tools != nil {
		tools = slices.Clone(e.opts.Tools)
	} else {
		tools = slices.Clone(DefaultTools)
		for _, bin := range extext.DiscoverTools(e.opts.SearchDirs) {
			name := filepath.Base(bin)
			if !slices.Contains(tools, name) {
				tools = append(tools, name)
			}
		}
	}
	return tools
}

func combineDiscovery(probed []Result, bundles []Bundle) (results []Result, probedContribs, allContribs []values.ConfigContribution) {
	byName := map[string]int{}

	for _, res := range probed {
		if !res.Contribution.Empty() {
			probedContribs = append(probedContribs, res.Contribution.Clone())
			allContribs = append(allContribs, res.Contribution.Clone())
		}
		byName[res.Name] = len(results)
		results = append(results, res)
	}

	for _, b := range bundles {
		if !b.Contribution.Empty() {
			allContribs = append(allContribs, b.Contribution.Clone())
		}
		if idx, exists := byName[b.Name]; exists {
			cur := &results[idx]
			cur.BundleDir = b.Dir
			cur.Source = SourceBoth
			if cur.Status == StatusOffline {
				cur.Status = StatusHealthy
				cur.Err = nil
			}
			if cur.Summary == "" {
				cur.Summary = b.Summary
			}
			if cur.Version == "" {
				cur.Version = b.Version
			}
			if cur.InstallPkg == "" {
				cur.InstallPkg = b.InstallPkg
			}
			if cur.Category == "" {
				cur.Category = b.Category
			}
			cur.Capabilities = mergeUniqueStrings(cur.Capabilities, b.Capabilities)
			cur.Commands = mergeUniqueStrings(cur.Commands, b.Commands)
			cur.Contribution = mergeContributions(cur.Name, cur.Contribution, b.Contribution)
			continue
		}
		byName[b.Name] = len(results)
		results = append(results, Result{
			Name:         b.Name,
			Binary:       b.Binary,
			BundleDir:    b.Dir,
			Source:       SourceBundle,
			Status:       StatusHealthy,
			Version:      b.Version,
			Summary:      b.Summary,
			InstallPkg:   b.InstallPkg,
			Category:     b.Category,
			Capabilities: slices.Clone(b.Capabilities),
			Commands:     slices.Clone(b.Commands),
			Contribution: b.Contribution.Clone(),
		})
	}
	return results, probedContribs, allContribs
}

func (e *engine) loadExisting() (map[string]values.Record, error) {
	set, err := e.reader.Query(values.QuerySpec{Kind: ExtensionKind})
	if err != nil {
		return nil, err
	}
	byName := make(map[string]values.Record, set.Len())
	for _, rec := range set.Items() {
		if name := rec.Field("name").DisplayText(); name != "" {
			byName[name] = rec
		}
	}
	return byName, nil
}

func (e *engine) upsert(res *Result, existingByName map[string]values.Record) error {
	existing, found := existingByName[res.Name]
	if res.Source == SourceBinary && res.Binary == "" {
		if !found || existing.Field("runStatus").DisplayText() == StatusAvailable {
			return nil
		}
	}
	fields := resultFields(*res)
	if !found {
		rec, err := e.creator.Create(ExtensionKind, fields)
		if err != nil {
			return err
		}
		existingByName[res.Name] = rec
		res.Record = &rec
		res.Changed = true
		return nil
	}
	res.Record = &existing
	raw := existing.Raw()
	changes := values.Map{}
	for k, v := range fields {
		if cur, had := raw[k]; !had || !sameJSON(cur, v) {
			changes[k] = v
		}
	}
	if len(changes) == 0 {
		return nil
	}
	saved, err := e.writer.Patch(existing.Ref(), changes)
	if err != nil {
		return err
	}
	updated := saved.Record()
	existingByName[res.Name] = updated
	res.Record = &updated
	res.Changed = true
	return nil
}

func resultFields(res Result) values.Map {
	f := values.Map{"name": res.Name, "runStatus": res.Status}
	if res.Binary != "" {
		f["binary"] = res.Binary
	}
	if res.InstallPkg != "" {
		f["installPkg"] = res.InstallPkg
	}
	if res.Category != "" {
		f["category"] = res.Category
	}
	if res.Status != StatusHealthy && res.Status != StatusDegraded {
		return f
	}
	f["capabilities"] = nonNilStrings(res.Capabilities)
	f["commands"] = nonNilStrings(res.Commands)
	if res.Summary != "" {
		f["summary"] = res.Summary
	}
	if res.Version != "" {
		f["version"] = res.Version
	}
	return f
}

func (e *engine) resultsSnapshot() []Result {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return cloneResults(e.results)
}

func (e *engine) contributionsSnapshot(probedOnly bool) []values.ConfigContribution {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if probedOnly {
		return cloneContributions(e.probed)
	}
	return cloneContributions(e.all)
}

func cloneResults(in []Result) []Result {
	if len(in) == 0 {
		return nil
	}
	out := make([]Result, len(in))
	for i, r := range in {
		r.Capabilities = slices.Clone(r.Capabilities)
		r.Commands = slices.Clone(r.Commands)
		r.Contribution = r.Contribution.Clone()
		out[i] = r
	}
	return out
}

func cloneContributions(in []values.ConfigContribution) []values.ConfigContribution {
	if len(in) == 0 {
		return nil
	}
	out := make([]values.ConfigContribution, len(in))
	for i, c := range in {
		out[i] = c.Clone()
	}
	return out
}

func mergeContributions(name string, first, second values.ConfigContribution) values.ConfigContribution {
	records := map[string][]values.Map{}
	mergeRecords(records, first.Records)
	mergeRecords(records, second.Records)
	return values.ConfigContribution{Name: name, Records: records}.Clone()
}

func mergeUniqueStrings(a, b []string) []string {
	out := slices.Clone(a)
	for _, s := range b {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func sameJSON(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}
