package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestShowVariantColumnsAlign(t *testing.T) {
	var rows []values.Record
	for i := range 10 {
		label := "短"
		if i == 9 {
			label = "long distinguishing label that needs to be truncated"
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: "sample", ID: label}, values.Schema{}, values.Map{
			"name": "same", "source": label, "path": "/fixture/long/locator",
		}, nil, nil))
	}
	collapsed := (values.SourceConfig{DedupeBy: "name"}).CollapseDuplicates(values.NewRecordSet(rows, nil), nil)
	rec, _ := collapsed.First()
	for _, geometry := range []string{"dossier", "details", "classic", "ledger", "stacked"} {
		root, err := NewViewRegistry(NewDecoratorRegistry()).Build("show", values.ViewInput{
			Record: &rec, Params: values.Map{"layout": geometry, "width": 32},
		})
		if err != nil {
			t.Fatal(err)
		}
		var count, edge int
		for _, node := range root.Children {
			if !strings.Contains(node.ID, "/section/variants/") || strings.HasSuffix(node.ID, "/hint") {
				continue
			}
			text, _ := node.Props["text"].(string)
			locator := strings.Index(text, "/fixture")
			if locator < 0 || displayWidth(text) > 32 {
				t.Fatalf("%s: malformed row %q", geometry, text)
			}
			x := displayWidth(text[:locator])
			if count == 0 {
				edge = x
			} else if x != edge {
				t.Fatalf("%s: locator starts at %d, want %d for %q", geometry, x, edge, text)
			}
			count++
		}
		if count != 10 {
			t.Errorf("%s: %d variant rows, want 10", geometry, count)
		}
	}
}
