package mcpui

import (
	"context"
	"errors"
	"strings"

	"ofam.dev/mtm-next/contextitems"
	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// Thin MCP tool adapter for context.extract; the extraction, deduplication,
// and persistence engine lives in contextitems/extract_service.go.

const (
	// ToolContextExtract is the context.extract tool (and verb).
	ToolContextExtract = "context.extract"
	// ContextRulesFile is the user's rule file in the config directory.
	ContextRulesFile = contextitems.RulesFile
	// ContextKindsSource is the enum source the context noun's contextKind
	// joins (data/nouns/context.json enumFrom): the rules' kinds.
	ContextKindsSource = contextitems.KindsSource
	// ExtractTargetClipboard is the target that reads the clipboard.
	ExtractTargetClipboard = contextitems.TargetClipboard
)

// What a target is (ContextExtractResult.TargetKind; also each new context
// record's source).
const (
	ExtractFromClipboard = contextitems.FromClipboard
	ExtractFromRecord    = contextitems.FromRecord
	ExtractFromFile      = contextitems.FromFile
	ExtractFromDir       = contextitems.FromDir
	ExtractFromText      = contextitems.FromText
)

// ContextExtractArgs are the arguments of context.extract.
type ContextExtractArgs struct {
	// Target is "clipboard", a record ref ("kind:id"), or a path (a file or
	// a directory); any other text is extracted as it is.
	Target string `json:"target"`
	Pane   string `json:"pane,omitempty"`
	Task   string `json:"task,omitempty"`
	DryRun bool   `json:"dryRun,omitempty"`
	By     string `json:"by,omitempty"`
}

// ExtractedContext is one value found, with the context record that holds it.
type ExtractedContext = contextitems.ExtractedItem

// ContextExtractResult is what context.extract returns.
type ContextExtractResult = contextitems.ExtractResult

// LoadContextRules is the bundled rules with dir's context_rules.json laid
// over them, {{nouns}} filled with every kind reg registers.
func LoadContextRules(dir string, reg *data.Registry) (*contextitems.Ruleset, error) {
	return contextitems.LoadRules(dir, reg)
}

// SystemClipboardText reads the system clipboard (pbpaste on macOS, else
// the first of wl-paste, xclip and xsel that is installed).
func SystemClipboardText() (string, error) {
	return contextitems.SystemClipboardText()
}

// Extract implements context.extract.
func (c *ContextTools) Extract(ctx context.Context, actor core.Actor, args ContextExtractArgs) (*ContextExtractResult, error) {
	if c == nil || c.store == nil {
		return nil, errors.New("store is nil")
	}
	svc := contextitems.NewExtractService(c.store, contextitems.ExtractServiceOptions{
		ConfigDir:    c.ConfigDir,
		Rules:        c.Rules,
		Clipboard:    c.Clipboard,
		CapturedText: c.CapturedText,
	})
	return svc.Extract(ctx, actor, contextitems.ExtractRequest{
		Target: args.Target,
		Pane:   args.Pane,
		Task:   args.Task,
		DryRun: args.DryRun,
	})
}

// runtimeCapturedText reads a record's captured screen from the pane
// runtime (records it holds no terminal for give none).
func runtimeCapturedText(rt PaneRuntime) func(context.Context, core.Ref) (string, bool) {
	return func(ctx context.Context, ref core.Ref) (string, bool) {
		snap, found, err := rt.Snapshot(ctx, ref.ID)
		if err != nil || !found {
			return "", false
		}
		return strings.Join(snap.Plain, "\n"), true
	}
}
