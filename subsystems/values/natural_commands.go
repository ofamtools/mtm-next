package values

import (
	"strings"
	"unicode"
)

// NaturalCommandSpec is the data recipe for turning a phrase and its query
// results into a command. Multiple is optional; Single can act on the first
// result even when a query returns more than one.
type NaturalCommandSpec struct {
	Patterns []string  `json:"patterns"`
	Query    QuerySpec `json:"query"`
	Single   Command   `json:"single"`
	Multiple Command   `json:"multiple"`
}

// Match captures one word for each named slot, or the remaining phrase when
// the slot ends the pattern. Literal words match without regard to case.
func (s NaturalCommandSpec) Match(phrase string) (Args, bool) {
	for _, pattern := range s.Patterns {
		if captures, ok := matchNaturalPattern(pattern, phrase); ok {
			return captures, true
		}
	}
	return nil, false
}

func matchNaturalPattern(pattern, phrase string) (Args, bool) {
	words := strings.Fields(pattern)
	captures := make(Args)
	for i, word := range words {
		phrase = strings.TrimSpace(phrase)
		if phrase == "" {
			return nil, false
		}
		stop := strings.IndexFunc(phrase, unicode.IsSpace)
		if stop < 0 {
			stop = len(phrase)
		}
		if strings.HasPrefix(word, "<") && strings.HasSuffix(word, ">") && len(word) > 2 {
			if i == len(words)-1 {
				stop = len(phrase)
			}
			captures[word[1:len(word)-1]] = phrase[:stop]
		} else if !strings.EqualFold(word, phrase[:stop]) {
			return nil, false
		}
		phrase = phrase[stop:]
	}
	return captures, len(words) != 0 && strings.TrimSpace(phrase) == ""
}

// QueryFor substitutes captured parameters into the existing query vocabulary.
func (s NaturalCommandSpec) QueryFor(captures Args) QuerySpec {
	query := s.Query
	expand := expandIntent(captures)
	query.Kind, _ = expand(query.Kind).(string)
	query.Query, _ = expand(query.Query).(string)
	query.Where, _ = TransformArg(query.Where, expand).(Map)
	if query.Filter != nil {
		filter := *query.Filter
		filter.Query, _ = expand(filter.Query).(string)
		query.Filter = &filter
	}
	return query
}

// CommandFor inserts the matching records and phrase captures into the command.
func (s NaturalCommandSpec) CommandFor(captures Args, records RecordSet) Command {
	first, ok := records.First()
	if !ok {
		return Command{}
	}
	command := s.Single
	if records.Len() > 1 && s.Multiple.Verb != "" {
		command = s.Multiple
	}
	expand := expandIntent(captures)
	command.Args, _ = TransformArg(command.Args, func(value any) any {
		switch value {
		case "$match.first":
			return first.Ref()
		case "$match.items":
			return records
		default:
			return expand(value)
		}
	}).(Args)
	return command
}

func expandIntent(captures Args) func(any) any {
	return func(value any) any {
		if text, ok := value.(string); ok {
			if name, parameter := strings.CutPrefix(text, "$intent."); parameter {
				return captures[name]
			}
		}
		return value
	}
}
