package subsystems

import (
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// stepShowInputActions projects the requested live bindings into the active
// input's hint row, omitting controls outside the live responder scope.
func (p *Prototype) stepShowInputActions(rs values.RunState, args values.Args) values.RunState {
	screen := rs.Screen()
	bindings := p.actions.Evaluate(values.KeyEvent{}, screen).Chain().Bindings()
	keys := args.Strings("keys")
	type actionHint struct {
		label string
		keys  []string
	}
	var hints []actionHint
	for _, verb := range args.Strings("verbs") {
		for _, binding := range bindings {
			if binding.Rule.Verb != verb || len(binding.Keys) == 0 || binding.Rule.Hint == "" {
				continue
			}
			label := binding.Rule.Hint
			key := strings.Join(binding.Keys, " ")
			if len(keys) > 0 && !slices.Contains(keys, key) {
				continue
			}
			at := slices.IndexFunc(hints, func(hint actionHint) bool { return hint.label == label })
			if at < 0 {
				hints = append(hints, actionHint{label: label, keys: []string{key}})
			} else {
				hints[at].keys = append(hints[at].keys, key)
			}
		}
	}
	labels := make([]string, 0, len(hints))
	for _, hint := range hints {
		labels = append(labels, strings.Join(hint.keys, "/")+" "+hint.label)
	}
	hint := strings.Join(labels, " · ")
	_, region := screen.Top().Page().FocusedLeaf()
	if _, ok := region.Query(); ok {
		return rs.WithScreen(screen.UpdateFocusedRegion(func(cur values.Region) values.Region {
			return cur.WithQueryActionHint(hint)
		}))
	}
	return rs.WithScreen(screen.UpdateFocusedText(func(input values.TextInput) values.TextInput {
		return input.WithActionHint(hint)
	}))
}
