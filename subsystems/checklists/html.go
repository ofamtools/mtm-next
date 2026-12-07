package checklists

import (
	_ "embed"
	"html/template"
	"net/url"
	"strings"
)

//go:embed checklist.html
var checklistHTML string

//go:embed checklist.css
var checklistCSS string

//go:embed checklist.js
var checklistJS string

var checklistTemplates = template.Must(template.New("checklist").Funcs(template.FuncMap{
	// These values come exclusively from the embedded assets.
	"stylesheet": func() template.CSS { return template.CSS(checklistCSS) },
	"script":     func() template.JS { return template.JS(checklistJS) },
	"itemView":   func(item ChecklistItem, base string) htmlItem { return htmlItem{item: item, base: base} },
	"blankItem":  func() htmlItem { return htmlItem{} },
}).Parse(checklistHTML))

// ToHTML renders one escaped item for use in a checklist's item list.
func (i ChecklistItem) ToHTML() string { return renderHTML("item", htmlItem{item: i}) }

// ToHTML renders an ordered list of escaped items.
func (items ChecklistItems) ToHTML() string { return renderHTML("items", htmlItems{items: items}) }

// ToHTML renders a standalone checklist preview with embedded controls.
func (c Checklist) ToHTML() string { return renderHTML("document", htmlChecklist{checklist: c}) }

// ToLiveHTML renders a checklist with forms that post to its mounted URL.
func (c Checklist) ToLiveHTML(base string) string {
	return renderHTML("document", htmlChecklist{checklist: c, base: base})
}

type htmlChecklist struct {
	checklist Checklist
	base      string
}

func (h htmlChecklist) Checklist() Checklist { return h.checklist }
func (h htmlChecklist) Action() string       { return h.base }
func (h htmlChecklist) Items() htmlItems     { return htmlItems{items: h.checklist.Items(), base: h.base} }

type htmlItems struct {
	items ChecklistItems
	base  string
}

func (h htmlItems) Items() ChecklistItems { return h.items }
func (h htmlItems) Action() string        { return h.base }

type htmlItem struct {
	item ChecklistItem
	base string
}

func (h htmlItem) Item() ChecklistItem { return h.item }
func (h htmlItem) Action() string {
	if h.base == "" {
		return ""
	}
	return h.base + "/items/" + url.PathEscape(h.item.ID())
}

func renderHTML(name string, value any) string {
	var output strings.Builder
	if err := checklistTemplates.ExecuteTemplate(&output, name, value); err != nil {
		panic(err) // An embedded template calling an invalid method is a programming error.
	}
	return output.String()
}
