package subsystems

import (
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepCommandsNatural(rs values.RunState, args values.Args) values.RunState {
	phrase := args.String("phrase", "")
	cmd, err := p.resolveNaturalCommand(phrase)
	if err != nil {
		return rs.Fail(err)
	}
	if cmd.Verb == "" {
		return rs.Fail(fmt.Errorf("no natural command pattern matches %q", phrase))
	}
	return rs.Invoke(cmd)
}

func (p *Prototype) resolveNaturalCommand(phrase string) (values.Command, error) {
	if strings.TrimSpace(phrase) == "" {
		return values.Command{}, nil
	}
	patterns, err := p.config.Query(values.QuerySpec{
		Kind: "natural-command", Sort: []values.SortRule{{Field: "priority", Desc: true}, {Field: "id"}},
	})
	if err != nil {
		return values.Command{}, err
	}
	for _, row := range patterns.Items() {
		spec, err := as[values.NaturalCommandSpec](row)
		if err != nil {
			return values.Command{}, fmt.Errorf("%s: %w", row.Ref(), err)
		}
		captures, matched := spec.Match(phrase)
		if !matched {
			continue
		}
		query := spec.QueryFor(captures)
		if _, ok := p.reader.Schema(query.Kind); !ok && query.Kind != "" {
			if lower := strings.ToLower(query.Kind); lower != query.Kind {
				query.Kind = lower
			}
			if _, valid := p.reader.Schema(query.Kind); !valid {
				return values.Command{}, fmt.Errorf("unknown noun %q in %q", query.Kind, phrase)
			}
		}
		results, err := p.reader.Query(query)
		if err != nil {
			return values.Command{}, err
		}
		if results.Empty() {
			return values.Command{}, fmt.Errorf("no matching records for %q", phrase)
		}
		cmd := spec.CommandFor(captures, results)
		if _, known := p.catalog.Open().Verb(cmd.Verb); !known {
			return values.Command{}, fmt.Errorf("%s: unknown resolved verb %q", row.Ref(), cmd.Verb)
		}
		return cmd, nil
	}
	return values.Command{}, nil
}

func (p *Prototype) naturalCommandChoice(phrase string, scope values.Capable) (values.Record, bool) {
	if !p.settings.Bool("palette.naturalCommands", true) {
		return values.Record{}, false
	}
	catalog := p.catalog.Open()
	phrase = strings.TrimSpace(phrase)
	if _, exact := catalog.Verb(phrase); exact {
		return values.Record{}, false
	}
	cmd, err := p.resolveNaturalCommand(phrase)
	if err != nil || cmd.Verb == "" {
		return values.Record{}, false
	}
	spec, _ := catalog.Verb(cmd.Verb)
	id := "natural/" + phrase
	fields := commandProperties(id, cmd, spec, phrase, scope, nil)
	args := values.TransformArg(cmd.Args, naturalPreviewValue)
	preview, _ := json.Marshal(args)
	fields["description"] = string(preview)
	fields["args"] = cmd.Args
	return values.NewRecord(values.Ref{Kind: "verb", ID: id}, values.Schema{Kind: "verb"}, fields, nil, nil), true
}

func naturalPreviewValue(value any) any {
	switch typed := value.(type) {
	case values.Ref:
		return typed.String()
	case values.RecordSet:
		refs := make([]string, 0, typed.Len())
		for _, record := range typed.Items() {
			refs = append(refs, record.Ref().String())
		}
		return refs
	default:
		return value
	}
}
