package subsystems

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

// signalIngestAliases names the fields signal tools commonly emit under
// another name; the alias fills the signal field only when it is empty.
var signalIngestAliases = map[string][]string{
	"externalId": {"key", "id"},
	"body":       {"text"},
	"channel":    {"channelName"},
}

func (p *Prototype) registerSignalVerbs(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["signal.ingest"] = p.stepSignalIngest
}

// stepSignalIngest records one signal or a batch from any source and runs
// every enabled triage rule on each, through the store's one triage engine.
func (p *Prototype) stepSignalIngest(rs values.RunState, args values.Args) values.RunState {
	signals, err := signalIngestInputs(args)
	if err != nil {
		return rs.Fail(err)
	}
	out, err := p.ingestSignals(signals, args.String("source", ""), callActorID(rs, args))
	if err != nil {
		return rs.Fail(err)
	}
	return p.finishSlackStep(rs, out)
}

func (p *Prototype) ingestSignals(signals []values.Map, source, actor string) (values.Map, error) {
	items := make([]values.Map, 0, len(signals))
	var problems []string
	ingested, duplicates := 0, 0
	for i, fields := range signals {
		fields = normalizeSignalFields(fields, source)
		res, err := p.records.IngestSignal(fields, actor)
		if err != nil {
			return nil, fmt.Errorf("signal.ingest signal %d after processing %d: %w", i+1, i, err)
		}
		if res.Duplicate {
			duplicates++
		} else {
			ingested++
		}
		problems = append(problems, res.Problems...)
		items = append(items, signalItemMap(res))
	}
	out := values.Map{"items": items, "ingested": ingested, "duplicates": duplicates}
	if len(problems) > 0 {
		out["problems"] = problems
	}
	return out, nil
}

func signalItemMap(res records.TriageResult) values.Map {
	item := triageResultMap(res)
	if res.Signal != nil {
		item["ref"] = res.Signal.Ref()
		delete(item, "signal")
	}
	return item
}

// normalizeSignalFields fills a batch's default source and the aliased
// fields, and keeps every other field as the signal carries it.
func normalizeSignalFields(fields values.Map, source string) values.Map {
	out := make(values.Map, len(fields)+1)
	for k, v := range fields {
		if !triageIngestSkip[k] {
			out[k] = v
		}
	}
	if text, _ := out["source"].(string); strings.TrimSpace(text) == "" && source != "" {
		out["source"] = source
	}
	for field, aliases := range signalIngestAliases {
		if text, _ := out[field].(string); out[field] != nil && text != "" {
			continue
		}
		for _, alias := range aliases {
			if v, ok := out[alias]; ok && v != nil && fmt.Sprint(v) != "" {
				out[field] = fmt.Sprint(v)
				break
			}
		}
	}
	return out
}

// signalIngestInputs accepts a signal object, a list, a {"signals": [...]}
// run object, or that JSON as text, the shapes o-slack, o-gh and other
// signal tools print.
func signalIngestInputs(args values.Args) ([]values.Map, error) {
	var out []values.Map
	for _, key := range []string{"signal", "signals"} {
		input, supplied := args[key]
		if !supplied || input == nil {
			continue
		}
		batch, err := decodeSignalBatch(input)
		if err != nil {
			return nil, fmt.Errorf("signal.ingest %s: %w", key, err)
		}
		out = append(out, batch...)
	}
	if len(out) == 0 {
		return nil, errors.New("signal.ingest needs a signal or signals")
	}
	return out, nil
}

func decodeSignalBatch(input any) ([]values.Map, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	if text, isText := input.(string); isText {
		raw = []byte(strings.TrimSpace(text))
	}
	return parseSignalJSON(raw)
}

// parseSignalJSON reads signals from JSON: an object, a list of objects, a
// {"signals": [...]} object, or one object per line.
func parseSignalJSON(raw []byte) ([]values.Map, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}
	var list []values.Map
	if strings.HasPrefix(text, "[") {
		if err := json.Unmarshal([]byte(text), &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var one values.Map
	if err := json.Unmarshal([]byte(text), &one); err != nil {
		lines := strings.Split(text, "\n")
		if len(lines) < 2 {
			return nil, err
		}
		for _, line := range lines {
			batch, lerr := parseSignalJSON([]byte(line))
			if lerr != nil {
				return nil, lerr
			}
			list = append(list, batch...)
		}
		return list, nil
	}
	if nested, ok := one["signals"]; ok {
		return decodeSignalBatch(nested)
	}
	return []values.Map{one}, nil
}
