package contextitems

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/pageview"
	"ofam.dev/mtm-next/panesearch"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// Configuration and target constants for the context extraction engine.
const (
	// RulesFile is the user's rule file in the config directory.
	RulesFile = "context_rules.json"
	// KindsSource is the enum source the context noun's contextKind joins
	// (data/nouns/context.json enumFrom): the rules' kinds.
	KindsSource = "contextKinds"
	// TargetClipboard is the target keyword that reads the clipboard.
	TargetClipboard = "clipboard"
)

// What a target is (ExtractResult.TargetKind; also each new context record's source).
const (
	FromClipboard = "clipboard"
	FromRecord    = "record"
	FromFile      = "file"
	FromDir       = "dir"
	FromText      = "text"
)

// Bounds of what a path target reads: a file's first maxExtractFileBytes;
// a directory's entries (not recursive) and the first maxExtractDirFiles
// regular files in it, each to maxExtractFileBytes, at most
// maxExtractDirBytes in all.
const (
	maxExtractFileBytes = 1 << 20
	maxExtractDirFiles  = 64
	maxExtractDirBytes  = 4 << 20
)

// ExtractStore is the persistence surface ExtractService requires.
// *data.Store implements it directly.
type ExtractStore interface {
	Registry() *data.Registry
	Get(ref core.Ref) (*data.Record, error)
	FindSpecificContext(in data.CreateInput, scoped bool) (*data.Record, error)
	Create(in data.CreateInput, actor core.Actor) (*data.Record, *data.ChangeSet, error)
	Related(ref core.Ref, relKind string, dir data.RelationDir) ([]data.Relation, error)
	Relate(in data.RelateInput, actor core.Actor) (*data.Relation, *data.ChangeSet, error)
}

// ExtractServiceOptions configures an ExtractService.
type ExtractServiceOptions struct {
	CommandRunner  CommandRunner
	ConfigDir      string
	Rules          *Ruleset
	Clipboard      func() (string, error)
	CapturedText   func(context.Context, core.Ref) (string, bool)
	MaskSecrets    func(string) string
	RenderViewNode func(any) (string, bool)
}

// ExtractService orchestrates target resolution, rule-based extraction,
// secret masking, canonical-key deduplication, and context record persistence.
type ExtractService struct {
	commandRunner  CommandRunner
	store          ExtractStore
	configDir      string
	rules          *Ruleset
	clipboard      func() (string, error)
	capturedText   func(context.Context, core.Ref) (string, bool)
	maskSecrets    func(string) string
	renderViewNode func(any) (string, bool)
}

// NewExtractService returns an ExtractService over store with defaults for any
// omitted hooks (SystemClipboardText, panesearch.MaskSecrets, and ViewNode
// Markdown export).
func NewExtractService(store ExtractStore, opts ExtractServiceOptions) *ExtractService {
	clipboard := opts.Clipboard
	if clipboard == nil {
		clipboard = SystemClipboardText
	}
	mask := opts.MaskSecrets
	if mask == nil {
		mask = panesearch.MaskSecrets
	}
	renderView := opts.RenderViewNode
	if renderView == nil {
		renderView = defaultRenderViewNode
	}
	return &ExtractService{
		store:          store,
		commandRunner:  opts.CommandRunner,
		configDir:      opts.ConfigDir,
		rules:          opts.Rules,
		clipboard:      clipboard,
		capturedText:   opts.CapturedText,
		maskSecrets:    mask,
		renderViewNode: renderView,
	}
}

// ExtractRequest describes one context extraction run.
type ExtractRequest struct {
	// Target is "clipboard", a record ref ("kind:id"), or a path (a file or
	// a directory); any other text is extracted as it is.
	Target string `json:"target"`
	Pane   string `json:"pane,omitempty"`
	Task   string `json:"task,omitempty"`
	DryRun bool   `json:"dryRun,omitempty"`
}

// ExtractedItem is one value found, with the context record that holds it.
type ExtractedItem struct {
	Kind    string       `json:"kind"`
	Value   string       `json:"value"`
	Rule    string       `json:"rule,omitempty"`
	Line    int          `json:"line,omitempty"`
	Col     int          `json:"col,omitempty"`
	Context *data.Record `json:"context,omitempty"`
	Created bool         `json:"created,omitempty"`
}

// ExtractResult is what Extract returns.
type ExtractResult struct {
	Target     string          `json:"target"`
	TargetKind string          `json:"targetKind"`
	Source     *core.Ref       `json:"source,omitempty"`
	Task       string          `json:"task,omitempty"`
	Pane       string          `json:"pane,omitempty"`
	DryRun     bool            `json:"dryRun,omitempty"`
	Items      []ExtractedItem `json:"items"`
	Found      int             `json:"found"`
	Created    int             `json:"created"`
	Related    int             `json:"related"`
	Notes      []string        `json:"notes,omitempty"`
}

// LoadRules is the bundled rules with dir's context_rules.json laid over them,
// {{nouns}} filled with every kind reg registers. The rule set is never nil;
// the error names what in the user's file did not load.
func LoadRules(dir string, reg *data.Registry) (*Ruleset, error) {
	f := DefaultRuleFile()
	var errs []error
	if dir != "" {
		raw, err := os.ReadFile(filepath.Join(dir, RulesFile))
		switch {
		case err == nil:
			layered, lerr := LayerJSON(f, raw)
			if lerr != nil {
				errs = append(errs, fmt.Errorf("%s: %w", RulesFile, lerr))
			}
			f = layered
		case !errors.Is(err, os.ErrNotExist):
			errs = append(errs, err)
		}
	}
	if f.Vars == nil {
		f.Vars = map[string]string{}
	}
	f.Vars["nouns"] = nounAlternation(f.Vars["nouns"], reg)
	rs, err := Compile(f)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", RulesFile, err))
	}
	if reg != nil {
		reg.SetEnumSource(KindsSource, rs.Kinds())
	}
	return rs, errors.Join(errs...)
}

// nounAlternation is a regexp alternation of base's words and every kind reg
// registers, longest first.
func nounAlternation(base string, reg *data.Registry) string {
	words := strings.Split(base, "|")
	if reg != nil {
		for _, s := range reg.List() {
			words = append(words, regexp.QuoteMeta(s.Kind))
		}
	}
	words = slices.DeleteFunc(words, func(w string) bool { return w == "" })
	sort.Slice(words, func(i, j int) bool {
		if len(words[i]) != len(words[j]) {
			return len(words[i]) > len(words[j])
		}
		return words[i] < words[j]
	})
	return strings.Join(slices.Compact(words), "|")
}

// SystemClipboardText reads the system clipboard (pbpaste on macOS, else
// the first of wl-paste, xclip and xsel that is installed).
func SystemClipboardText() (string, error) {
	for _, argv := range [][]string{{"pbpaste"}, {"wl-paste", "-n"}, {"xclip", "-selection", "clipboard", "-o"}, {"xsel", "--clipboard", "--output"}} {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		if out, err := exec.Command(argv[0], argv[1:]...).Output(); err == nil {
			return string(out), nil
		}
	}
	return "", errors.New("no clipboard reader found (pbpaste, wl-paste, xclip or xsel)")
}

// Extract resolves req.Target, runs extraction rules, masks secrets, and
// (unless DryRun) persists deduplicated context records and context relations.
func (s *ExtractService) Extract(ctx context.Context, actor core.Actor, req ExtractRequest) (*ExtractResult, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("store is nil")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		return nil, errors.New("target is required: clipboard, a record ref (kind:id) or a path")
	}
	rs := s.rules
	res := &ExtractResult{Target: target, DryRun: req.DryRun, Pane: strings.TrimSpace(req.Pane), Items: []ExtractedItem{}}
	if rs == nil {
		var err error
		if rs, err = LoadRules(s.configDir, s.store.Registry()); err != nil {
			res.Notes = append(res.Notes, err.Error())
		}
	}
	src, err := s.resolveTarget(ctx, target)
	if err != nil {
		return nil, err
	}
	res.TargetKind, res.Notes = src.kind, append(res.Notes, src.notes...)
	res.Task = s.extractTask(req)

	found := Extract(src.text, Options{Rules: rs, BaseDir: src.baseDir, Source: src.kind, KeepLines: src.keepLines})
	if !req.DryRun && src.path != "" {
		// The file or directory is a context record of its own: the source
		// its items relate from.
		self, _, err := s.storeExtracted(actor, rs, src, Item{Kind: src.kind, Value: src.path, Canon: rs.CanonKey(src.kind, src.path)}, res)
		if err != nil {
			return nil, err
		}
		ref := self.Ref()
		src.ref = &ref
	}
	res.Source = src.ref
	for _, it := range found {
		if s.maskSecrets != nil {
			if masked := s.maskSecrets(it.Value); masked != it.Value {
				it.Value, it.Canon = masked, "" // the key is made from the masked value
			}
			if it.Path != "" {
				it.Path = s.maskSecrets(it.Path)
			}
		}
		out := ExtractedItem{Kind: it.Kind, Value: it.Value, Rule: it.Rule, Line: it.Line, Col: it.Col}
		if !req.DryRun {
			rec, made, err := s.storeExtracted(actor, rs, src, it, res)
			if err != nil {
				return nil, err
			}
			out.Context, out.Created = rec, made
		}
		res.Items = append(res.Items, out)
	}
	res.Found = len(res.Items)
	return res, nil
}

// extractTask is the task the results belong to: the request argument, else
// the pane's task.
func (s *ExtractService) extractTask(req ExtractRequest) string {
	if t := strings.TrimSpace(req.Task); t != "" {
		return t
	}
	if p := strings.TrimSpace(req.Pane); p != "" {
		if rec, err := s.store.Get(core.Ref{Kind: data.KindPane, ID: p}); err == nil && rec != nil {
			if ref, ok := rec.RefField("task"); ok && ref.Kind == data.KindTask {
				return ref.ID
			}
		}
	}
	return ""
}

// storeExtracted is it's context record (found by its canonical key, else
// created) with the context relations from the source, the task and the
// pane, each written once.
func (s *ExtractService) storeExtracted(actor core.Actor, rs *Ruleset, src extractSource, it Item, res *ExtractResult) (*data.Record, bool, error) {
	canon := it.Canon
	if canon == "" {
		canon = rs.CanonKey(it.Kind, it.Value)
	}
	fields := map[string]any{
		"title": extractedTitle(it), "value": it.Value, "contextKind": it.Kind,
		"source": src.kind, "canonKey": canon, data.ContextOccurrencesField: 1,
	}
	if it.Kind == KindFile && it.Path != "" {
		fields["value"] = it.Path
	}
	if it.Language != "" {
		fields["language"] = it.Language
	}
	if it.Line > 0 {
		fields["line"] = it.Line
	}
	if it.Col > 0 {
		fields["col"] = it.Col
	}
	if res.Task != "" {
		fields["task"] = core.Ref{Kind: data.KindTask, ID: res.Task}
	}
	if res.Pane != "" {
		fields["pane"] = core.Ref{Kind: data.KindPane, ID: res.Pane}
	}
	input, err := data.SpecificContextInput(data.CreateInput{Kind: data.KindContext, Fields: fields})
	if err != nil {
		return nil, false, err
	}
	rec, err := s.store.FindSpecificContext(input, false)
	if err != nil {
		return nil, false, err
	}
	made := rec == nil
	if made {
		rec, _, err = s.store.Create(input, actor)
		if err != nil {
			return nil, false, err
		}
		res.Created++
	}

	froms := []*core.Ref{src.ref}
	if res.Task != "" {
		t := core.Ref{Kind: data.KindTask, ID: res.Task}
		froms = append(froms, &t)
	}
	if res.Pane != "" {
		p := core.Ref{Kind: data.KindPane, ID: res.Pane}
		froms = append(froms, &p)
	}
	for _, from := range froms {
		if from == nil || *from == rec.Ref() {
			continue
		}
		added, err := s.relateOnce(*from, rec.Ref(), actor)
		if err != nil {
			return nil, false, err
		}
		if added {
			res.Related++
		}
	}
	return rec, made, nil
}

// relateOnce writes from -context-> to unless it is already present.
func (s *ExtractService) relateOnce(from, to core.Ref, actor core.Actor) (bool, error) {
	rels, err := s.store.Related(from, data.RelContext, data.Outgoing)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(rels, func(r data.Relation) bool { return r.From == from && r.To == to }) {
		return false, nil
	}
	_, _, err = s.store.Relate(data.RelateInput{From: from, Kind: data.RelContext, To: to}, actor)
	return err == nil, err
}

// extractedTitle is a new record's title: the item's label, a code
// snippet's first line, else its value.
func extractedTitle(it Item) string {
	if t := strings.TrimSpace(it.Label); t != "" {
		return t
	}
	if strings.Contains(it.Value, "\n") {
		return data.CodeContextTitle(it.Value, it.Language)
	}
	return it.Value
}

// extractSource is a resolved target: the text to extract from and what
// it came from.
type extractSource struct {
	kind    string
	text    string
	ref     *core.Ref // the record, for a record target
	path    string    // the file or directory, for a path target
	baseDir string
	// keepLines: the text is not terminal output (a record's properties,
	// a file), so lines are not joined as soft-wrapped.
	keepLines bool
	notes     []string
}

// resolveTarget reads target: the clipboard, a record (kind:id of a
// registered noun), a file or directory, else the text itself.
func (s *ExtractService) resolveTarget(ctx context.Context, target string) (extractSource, error) {
	if strings.EqualFold(target, TargetClipboard) {
		read := s.clipboard
		if read == nil {
			read = SystemClipboardText
		}
		text, err := read()
		if err != nil {
			return extractSource{}, err
		}
		return extractSource{kind: FromClipboard, text: text}, nil
	}
	if kind, id, ok := strings.Cut(target, ":"); ok && id != "" {
		if schema, registered := s.store.Registry().Get(kind); registered {
			if rec, err := s.store.Get(core.Ref{Kind: kind, ID: id}); err == nil && rec != nil {
				ref := rec.Ref()
				text := s.recordText(*rec, schema)
				if s.capturedText != nil {
					if captured, ok := s.capturedText(ctx, ref); ok {
						text += "\n" + captured
					}
				}
				return extractSource{kind: FromRecord, text: text, ref: &ref, keepLines: true}, nil
			}
		}
	}
	if p := expandTargetPath(target); p != "" {
		if fi, err := os.Stat(p); err == nil {
			if fi.IsDir() {
				return dirSource(p), nil
			}
			return fileSource(p), nil
		}
	}
	return extractSource{kind: FromText, text: target}, nil
}

// recordText projects declared ViewNodes and string properties in name order.
// Separate values with blank lines so one property never extends another paragraph.
func (s *ExtractService) recordText(rec data.Record, schema data.Schema) string {
	fields := rec.MergedFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteByte('\n')
		if field, ok := schema.Field(name); ok && field.ShowFormat == data.ShowFormatViewNode && s.renderViewNode != nil {
			if rendered, ok := s.renderViewNode(fields[name]); ok {
				b.WriteString(rendered + "\n")
				continue
			}
		}
		switch v := fields[name].(type) {
		case string:
			b.WriteString(v + "\n")
		case []any:
			for _, e := range v {
				if str, ok := e.(string); ok {
					b.WriteString(str + "\n")
				}
			}
		case []string:
			b.WriteString(strings.Join(v, "\n") + "\n")
		}
	}
	return b.String()
}

func defaultRenderViewNode(value any) (string, bool) {
	root, err := pageview.Decode(value)
	if err != nil || root.Kind == "" {
		return "", false
	}
	return ui.ExportMarkdown(root), true
}

// expandTargetPath is target as an absolute path (~ expanded).
func expandTargetPath(target string) string {
	p := target
	if rest, ok := strings.CutPrefix(p, "~"); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		p = home + rest
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	return abs
}

// fileSource is a file's text: its first maxExtractFileBytes (a binary file
// gives none).
func fileSource(p string) extractSource {
	src := extractSource{kind: FromFile, path: p, baseDir: filepath.Dir(p), keepLines: true}
	text, note := readTextFile(p, maxExtractFileBytes)
	src.text = text
	if note != "" {
		src.notes = append(src.notes, note)
	}
	return src
}

// dirSource is a directory's text: its entries' paths (one level, not
// recursive) and the text of its regular files, bounded (see
// maxExtractDirFiles, maxExtractDirBytes). A tree is never walked: each
// subdirectory is a dir item, which can be extracted in turn.
func dirSource(p string) extractSource {
	src := extractSource{kind: FromDir, path: p, baseDir: p, keepLines: true}
	entries, err := os.ReadDir(p)
	if err != nil {
		src.notes = append(src.notes, err.Error())
		return src
	}
	var b strings.Builder
	read, budget := 0, maxExtractDirBytes
	for _, e := range entries {
		full := filepath.Join(p, e.Name())
		b.WriteString(full + "\n")
		if !e.Type().IsRegular() {
			continue
		}
		if read >= maxExtractDirFiles || budget <= 0 {
			continue
		}
		text, note := readTextFile(full, min(maxExtractFileBytes, budget))
		if note != "" {
			src.notes = append(src.notes, note)
		}
		b.WriteString(text + "\n")
		read++
		budget -= len(text)
	}
	if n := countRegular(entries); n > read {
		src.notes = append(src.notes, fmt.Sprintf("%s: read %d of %d files (bounds: %d files, %d bytes; not recursive)", p, read, n, maxExtractDirFiles, maxExtractDirBytes))
	}
	src.text = b.String()
	return src
}

func countRegular(entries []os.DirEntry) int {
	n := 0
	for _, e := range entries {
		if e.Type().IsRegular() {
			n++
		}
	}
	return n
}

// readTextFile is the first limit bytes of p, or "" and a note for a file
// that cannot be read or holds binary data.
func readTextFile(p string, limit int) (string, string) {
	f, err := os.Open(p)
	if err != nil {
		return "", err.Error()
	}
	defer f.Close()
	buf := make([]byte, limit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err.Error()
	}
	buf = buf[:n]
	if bytes.IndexByte(buf[:min(n, 8192)], 0) >= 0 {
		return "", p + ": binary, not read"
	}
	note := ""
	if n == limit {
		note = fmt.Sprintf("%s: read the first %d bytes", p, limit)
	}
	return string(buf), note
}
