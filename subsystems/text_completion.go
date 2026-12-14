package subsystems

import "ofam.dev/mtm-next/subsystems/values"

func (p *Prototype) registerTextCompletionSources() {
	p.ui.RegisterTextCompletionSource("filesystem", func(query string) []values.CompletionChoice {
		paths := p.filesystem.CompletePaths(query)
		out := make([]values.CompletionChoice, 0, len(paths))
		for _, path := range paths {
			out = append(out, values.CompletionChoice{Value: path, Label: path})
		}
		return out
	})
	p.ui.RegisterTextCompletionSource("catalog", func(_ string) []values.CompletionChoice {
		verbs := p.catalog.Open().AllVerbs()
		out := make([]values.CompletionChoice, 0, len(verbs))
		for _, verb := range verbs {
			out = append(out, values.CompletionChoice{Value: verb.ID, Label: verb.ID, Detail: verb.Description})
		}
		return out
	})
}
