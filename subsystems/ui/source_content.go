package ui

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/ext/files"
	"ofam.dev/mtm-next/internal/markdown"
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type sourceLookupConfig struct {
	Setting         string                     `json:"setting"`
	MatchField      string                     `json:"matchField"`
	BlockWhen       map[string]string          `json:"blockWhen"`
	MatchFields     []string                   `json:"matchFields"`
	Occurrences     sourceOccurrencesConfig    `json:"occurrences"`
	Relations       []sourceRelationConfig     `json:"relations"`
	SiblingFallback sourceSiblingConfig        `json:"siblingFallback"`
	Extractors      map[string]sourceExtractor `json:"extractors"`
}

type sourceOccurrencesConfig struct {
	Kind        string `json:"kind"`
	RecordField string `json:"recordField"`
	TargetField string `json:"targetField"`
	SourceField string `json:"sourceField"`
	Limit       int    `json:"limit"`
}

type sourceRelationConfig struct {
	Relation    string   `json:"relation"`
	TargetKinds []string `json:"targetKinds"`
}

type sourceSiblingConfig struct {
	ViaField         string   `json:"viaField"`
	TargetKind       string   `json:"targetKind"`
	TargetViaField   string   `json:"targetViaField"`
	TimeFields       []string `json:"timeFields"`
	TargetTimeFields []string `json:"targetTimeFields"`
	Limit            int      `json:"limit"`
}

type sourceExtractor struct {
	Fields       []string `json:"fields"`
	RootField    string   `json:"rootField"`
	FileFields   []string `json:"fileFields"`
	HeaderFields []string `json:"headerFields"`
	HeaderLabel  string   `json:"headerLabel"`
}

type sourceCandidate struct {
	markdown string
	header   []string
}

func (cfg sourceLookupConfig) blockMatch(subject values.Record, match string) string {
	if len(cfg.BlockWhen) == 0 {
		return ""
	}
	for field, want := range cfg.BlockWhen {
		if subject.Field(field).DisplayText() != want {
			return ""
		}
	}
	return match
}

func (c sourceCandidate) content(match string) string {
	if match != "" {
		// Prefer an exact inline literal over a substring in another expression.
		literal := "`" + match + "`"
		first := ""
		for _, block := range markdown.Blocks(strings.Split(c.markdown, "\n")) {
			if strings.Contains(block, literal) {
				first = block
				break
			}
			if first == "" && strings.Contains(block, match) {
				first = block
			}
		}
		if first != "" {
			c.markdown = first
		}
	}
	if len(c.header) == 0 {
		return c.markdown
	}
	return "> Source: " + strings.Join(c.header, " · ") + "\n\n" + c.markdown
}

func (a *PageAssembler) resolveSourceContent(raw any) string {
	var cfg sourceLookupConfig
	if raw == nil || decodeRecordJSON(raw, &cfg) != nil || len(cfg.Extractors) == 0 ||
		(cfg.Setting != "" && !a.settings.Bool(cfg.Setting, true)) {
		return ""
	}

	subject := *a.record
	match := firstContent(subject, slices.Concat(cfg.MatchFields, []string{cfg.MatchField}))
	blockMatch := cfg.blockMatch(subject, match)
	var first sourceCandidate
	seen := map[values.Ref]bool{subject.Ref(): true}
	consider := func(record values.Record, source string) (sourceCandidate, bool) {
		if seen[record.Ref()] {
			return sourceCandidate{}, false
		}
		seen[record.Ref()] = true
		candidate := cfg.Extractors[record.Kind()].extract(record, match, source)
		if first.markdown == "" && candidate.markdown != "" {
			first = candidate
		}
		return candidate, sourceContains(candidate.markdown, match)
	}

	for _, relation := range cfg.Relations {
		for _, record := range a.sourceRelations(subject.Ref(), relation) {
			if candidate, matches := consider(record, ""); matches {
				return candidate.content(blockMatch)
			}
		}
	}
	if occurrences := cfg.Occurrences; occurrences.TargetField != "" {
		for _, occurrence := range a.sourceRows(occurrences.Kind, occurrences.RecordField, subject.Ref(), occurrences.Limit, 20) {
			target, ok := occurrence.Field(occurrences.TargetField).AsRef()
			if !ok || seen[target] {
				continue
			}
			record, err := a.reader.Load(target)
			if err != nil {
				seen[target] = true
				continue
			}
			if candidate, matches := consider(record, occurrence.Field(occurrences.SourceField).DisplayText()); matches {
				return candidate.content(blockMatch)
			}
		}
	}
	if candidate := a.siblingSource(cfg, subject, match); candidate.markdown != "" {
		return candidate.content(blockMatch)
	}
	return first.content(blockMatch)
}

func (a *PageAssembler) sourceRelations(ref values.Ref, rule sourceRelationConfig) []values.Record {
	var named map[values.Ref]bool
	if rule.Relation != "" {
		records, _ := a.reader.Related(ref, rule.Relation)
		if len(records) == 0 {
			return nil
		}
		named = make(map[values.Ref]bool, len(records))
		for _, record := range records {
			named[record.Ref()] = true
		}
	}
	var candidates []values.Record
	for _, kind := range rule.TargetKinds {
		if kind == "" {
			continue
		}
		records, _ := a.reader.Related(ref, kind)
		for _, record := range records {
			if record.Kind() == kind && (named == nil || named[record.Ref()]) {
				candidates = append(candidates, record)
			}
		}
	}
	slices.SortStableFunc(candidates, func(left, right values.Record) int {
		return sourceTime(right, "createdAt").Compare(sourceTime(left, "createdAt"))
	})
	return candidates
}

func (a *PageAssembler) sourceRows(kind, field string, ref values.Ref, limit, defaultLimit int) []values.Record {
	if kind == "" || field == "" || ref.IsZero() {
		return nil
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	set, err := a.reader.Query(values.QuerySpec{
		Kind: kind, Where: values.Map{field: ref}, Desc: true, Limit: limit,
	})
	if err != nil {
		return nil
	}
	return set.Items()
}

func (a *PageAssembler) siblingSource(cfg sourceLookupConfig, subject values.Record, match string) sourceCandidate {
	rule := cfg.SiblingFallback
	via, ok := subject.Field(rule.ViaField).AsRef()
	if !ok || match == "" {
		return sourceCandidate{}
	}
	at := sourceTime(subject, rule.TimeFields...)
	var best sourceCandidate
	var shortest time.Duration
	for _, record := range a.sourceRows(rule.TargetKind, rule.TargetViaField, via, rule.Limit, 40) {
		if record.Ref() == subject.Ref() {
			continue
		}
		candidate := cfg.Extractors[record.Kind()].extract(record, match, "")
		if !sourceContains(candidate.markdown, match) {
			continue
		}
		when := sourceTime(record, rule.TargetTimeFields...)
		distance := time.Duration(1<<63 - 1)
		if !at.IsZero() && !when.IsZero() {
			distance = when.Sub(at).Abs()
		}
		if best.markdown == "" || distance < shortest {
			best, shortest = candidate, distance
		}
	}
	return best
}

func sourceTime(record values.Record, fields ...string) time.Time {
	for _, field := range fields {
		value := record.Field(field)
		if at, ok := value.Value.(time.Time); ok && !at.IsZero() {
			return at
		}
		if at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value.DisplayText())); err == nil {
			return at
		}
	}
	return time.Time{}
}

func (e sourceExtractor) extract(record values.Record, match, source string) sourceCandidate {
	markdown := e.markdown(record, match)
	candidate := sourceCandidate{markdown: markdown}
	if markdown == "" || len(e.HeaderFields) == 0 {
		return candidate
	}

	for _, part := range append([]string{e.HeaderLabel, source}, sourceHeaderFields(record, e.HeaderFields)...) {
		if part = strings.Join(strings.Fields(part), " "); part != "" {
			candidate.header = append(candidate.header, part)
		}
	}
	return candidate
}

func sourceHeaderFields(record values.Record, fields []string) []string {
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		out = append(out, record.Field(field).DisplayText())
	}
	return out
}

func (e sourceExtractor) markdown(record values.Record, match string) string {
	first := ""
	for _, field := range e.Fields {
		text := record.Field(field).DisplayText()
		if strings.TrimSpace(text) != "" && first == "" {
			first = text
		}
		if sourceContains(text, match) {
			return text
		}
	}
	if e.RootField != "" {
		if text := extractMatchingRootSection(record.Field(e.RootField).Value, match); text != "" {
			if first == "" || sourceContains(text, match) {
				return text
			}
		}
	}
	for _, field := range e.FileFields {
		path := strings.TrimSpace(record.Field(field).DisplayText())
		if path == "" {
			continue
		}
		text, err := files.ReadText(path, "")
		if err != nil || strings.TrimSpace(text) == "" {
			continue
		}
		if sourceContains(text, match) {
			return text
		}
		if first == "" {
			first = text
		}
	}
	return first
}

func sourceContains(text, match string) bool {
	return match != "" && strings.Contains(text, match)
}

func extractMatchingRootSection(raw any, match string) string {
	var root ochazukeui.ViewNode
	if raw == nil || decodeRecordJSON(raw, &root) != nil {
		return ""
	}
	if match != "" && len(root.Children) > 1 {
		for _, child := range root.Children {
			if markdown := ochazukeui.ExportMarkdown(child); sourceContains(markdown, match) {
				return markdown
			}
		}
	}
	return ochazukeui.ExportMarkdown(root)
}

func decodeRecordJSON(raw any, target any) error {
	payload, err := recordJSONBytes(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}

func recordJSONBytes(raw any) ([]byte, error) {
	if payload, ok := raw.(string); ok {
		return []byte(payload), nil
	}
	return json.Marshal(raw)
}
