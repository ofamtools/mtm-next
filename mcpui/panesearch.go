package mcpui

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/mtm-next/panesearch"
	"ofam.dev/ochazuke/traits"
)

// ToolPaneSearch is the MCP tool name for global pane & chat-log search.
const ToolPaneSearch = "pane.search"

// PaneSearchLiveSnapshot supplies optional live daemon PTY scrollback and hook
// telemetry turns to PaneSearchTools. When nil, pane.search reads SQLite
// pane-linked records and external disk transcripts directly.
type PaneSearchLiveSnapshot = panehost.PaneSearchLiveSnapshot

// PaneSearchTools serves pane.search over a store (and optional live daemon data).
type PaneSearchTools struct {
	store    *data.Store
	cache    *panesearch.Cache
	LiveData func() PaneSearchLiveSnapshot
	HomeDir  string
}

// NewPaneSearchTools returns PaneSearchTools over store.
func NewPaneSearchTools(store *data.Store) *PaneSearchTools {
	return &PaneSearchTools{
		store: store,
		cache: panesearch.NewCache(),
	}
}

// PaneSearchArgs are the JSON arguments for pane.search.
type PaneSearchArgs struct {
	Query              string `json:"query"`
	Source             string `json:"source,omitempty"`
	Mode               string `json:"mode,omitempty"`
	IncludeArchived    bool   `json:"includeArchived,omitempty"`
	IncludeTranscripts *bool  `json:"includeTranscripts,omitempty"`
	Limit              int    `json:"limit,omitempty"`
}

// Search executes a global pane search over SQLite, optional live daemon state,
// and external session transcripts.
func (p *PaneSearchTools) Search(args PaneSearchArgs) (*panesearch.SearchResult, error) {
	if p == nil || p.store == nil {
		return nil, errors.New("pane.search: store is nil")
	}
	src, ok := panesearch.NormalizeSource(args.Source)
	if !ok {
		return nil, fmt.Errorf("invalid source %q (want all, scrollback, chat, or records)", args.Source)
	}
	mode := traits.MatchSubstring
	switch strings.ToLower(strings.TrimSpace(args.Mode)) {
	case "", string(traits.MatchSubstring):
		mode = traits.MatchSubstring
	case string(traits.MatchFuzzy):
		mode = traits.MatchFuzzy
	case string(traits.MatchRegex):
		mode = traits.MatchRegex
	default:
		return nil, fmt.Errorf("invalid mode %q (want substring, fuzzy, or regex)", args.Mode)
	}

	includeTranscripts := true
	if args.IncludeTranscripts != nil {
		includeTranscripts = *args.IncludeTranscripts
	}

	buildOpts := panesearch.BuildOptions{
		IncludeArchived:    args.IncludeArchived,
		IncludeTranscripts: includeTranscripts,
		MaxLogBytes:        panesearch.DefaultMaxLogBytes,
		HomeDir:            p.HomeDir,
		Cache:              p.cache,
	}
	if p.LiveData != nil {
		live := p.LiveData()
		buildOpts.Frames = live.Frames
		buildOpts.Turns = live.Turns
		buildOpts.TranscriptPaths = live.TranscriptPaths
		buildOpts.SessionIDs = live.SessionIDs
	}

	docs, err := panesearch.BuildDocuments(p.store, buildOpts)
	if err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit < 0 {
		limit = 0
	}
	res := panesearch.Search(docs, args.Query, panesearch.SearchOptions{
		Source:      src,
		Mode:        mode,
		Limit:       limit,
		MaxSnippets: 6,
	})
	return &res, nil
}
