package values

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// PageSection is an ordered set of authored blocks on a page record.
type PageSection struct {
	properties Args
}

// DecodePageSections reads the list property without losing extra section
// or block properties when another property is edited.
func DecodePageSections(raw any) ([]PageSection, error) {
	if raw == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var fields []Args
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, err
	}
	sections := make([]PageSection, 0, len(fields))
	for _, properties := range fields {
		if properties == nil {
			return nil, fmt.Errorf("a page section must be an object")
		}
		sections = append(sections, PageSection{properties: properties})
	}
	return sections, nil
}

func NewPageSection(slug, title string) PageSection {
	return PageSection{properties: Args{"slug": slug, "title": title, "blocks": []any{}}}
}

func (s PageSection) Slug() string  { return s.properties.String("slug", "") }
func (s PageSection) Title() string { return s.properties.String("title", "") }

func (s PageSection) Blocks() []any {
	blocks, _ := s.properties["blocks"].([]any)
	return slices.Clone(blocks)
}

func (s PageSection) MarshalJSON() ([]byte, error) { return json.Marshal(s.properties) }

func (s PageSection) WithBlocks(blocks []any) PageSection {
	properties := make(Args, len(s.properties))
	for key, value := range s.properties {
		properties[key] = value
	}
	properties["blocks"] = blocks
	return PageSection{properties: properties}
}

// IndexPageSection prioritizes an exact slug, then a case-insensitive slug or title.
func IndexPageSection(sections []PageSection, name string) int {
	name = strings.TrimSpace(name)
	if name == "" {
		if len(sections) > 0 {
			return 0
		}
		return -1
	}
	if index := slices.IndexFunc(sections, func(section PageSection) bool { return section.Slug() == name }); index >= 0 {
		return index
	}
	return slices.IndexFunc(sections, func(section PageSection) bool {
		return strings.EqualFold(section.Slug(), name) || strings.EqualFold(section.Title(), name)
	})
}
