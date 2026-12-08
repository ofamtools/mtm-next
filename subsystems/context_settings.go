package subsystems

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepContextSettings(rs values.RunState, _ values.Args) values.RunState {
	set, err := p.config.Query(values.QuerySpec{Kind: "setting", IncludeArchived: true})
	if err != nil {
		return rs.Fail(err)
	}
	scopes, title := activeSettingsContext(rs.Screen())
	rows := matchSettings(set.Items(), scopes)
	if len(rows) == 0 {
		rows = matchSettings(set.Items(), [][]string{{"global"}})
	}
	return rs.WithValue("", values.Map{"items": rows, "title": title})
}

// activeSettingsContext uses the same focus path and modes as key dispatch.
// Groups are ordered from the most local presentation to the input mode.
func activeSettingsContext(screen values.Screen) ([][]string, string) {
	page, region := screen.Top().Page().FocusedLeaf()
	pageID := page.Route().View
	if pageID == "" {
		pageID = page.ID()
	}
	view, style := region.ViewKey(), region.ViewStyle()
	pages := []string{pageID}
	var nouns []string
	var mode string
	for _, responder := range screen.ResponderPath(nil) {
		if mode == "" {
			mode = responder.LocalMode()
		}
		switch subject := responder.(type) {
		case values.Record:
			if len(nouns) == 0 {
				nouns = []string{subject.Kind()}
			}
		case values.Page:
			pages = append(pages, subject.Route().View)
		}
	}
	if len(nouns) == 0 {
		nouns = page.RegionSourceKinds(region)
	}
	modes := []string{mode}
	if screen.Top().Z() > 0 {
		modes = append(modes, "modal")
	}
	return [][]string{{view, style}, pages, nouns, modes}, settingsContextTitle(pageID, view, style)
}

func settingsContextTitle(page, view, style string) string {
	title := "Settings"
	words := strings.FieldsFunc(page, func(r rune) bool {
		return r == '-' || r == '_' || r == '.'
	})
	for i, word := range words {
		first, size := utf8.DecodeRuneInString(word)
		words[i] = string(unicode.ToUpper(first)) + word[size:]
	}
	if len(words) > 0 {
		title += " · " + strings.Join(words, " ")
	}
	var presentation []string
	for _, token := range []string{view, style} {
		if token != "" && !slices.Contains(presentation, token) {
			presentation = append(presentation, token)
		}
	}
	if len(presentation) > 0 {
		title += " (" + strings.Join(presentation, " · ") + ")"
	}
	return title
}

func matchSettings(records []values.Record, context [][]string) []values.Ref {
	type match struct {
		ref  values.Ref
		rank int
	}
	ranks := map[string]int{}
	for i := len(context) - 1; i >= 0; i-- {
		for _, token := range context[i] {
			if token != "" {
				ranks[strings.ToLower(token)] = i
			}
		}
	}
	var matches []match
	for _, record := range records {
		prefix, _, _ := strings.Cut(record.Ref().ID, ".")
		scopes := append(values.Args{"scopes": record.Field("scopes").Value}.Strings("scopes"), prefix)
		rank := len(context)
		for _, scope := range scopes {
			if position, found := ranks[strings.ToLower(scope)]; found {
				rank = min(rank, position)
			}
		}
		if rank < len(context) {
			matches = append(matches, match{record.Ref(), rank})
		}
	}
	slices.SortFunc(matches, func(a, b match) int {
		if a.rank != b.rank {
			return cmp.Compare(a.rank, b.rank)
		}
		return cmp.Compare(a.ref.ID, b.ref.ID)
	})
	refs := make([]values.Ref, 0, len(matches))
	for _, match := range matches {
		refs = append(refs, match.ref)
	}
	return refs
}
