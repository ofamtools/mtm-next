package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestRecordHeaderUsesWidestShownTitle(t *testing.T) {
	pane := values.NewRecord(values.Ref{Kind: "pane", ID: "pane"}, values.Schema{}, nil, nil, nil)
	lane := func(id, title string, fields values.Map) values.Record {
		fields["title"] = title
		fields["laneStatus"] = "running"
		return values.NewRecord(values.Ref{Kind: "lane", ID: id}, values.Schema{}, fields, nil, nil)
	}
	wide := lane("wide", "Short title", values.Map{"updatedAt": "2026-12-14T00:00:00Z"})
	set := values.NewRecordSet([]values.Record{
		wide,
		lane("child", "Child", values.Map{"parentLane": wide.Ref()}),
		lane("narrow", "One", values.Map{"updatedAt": "2026-12-13T00:00:00Z"}),
		lane("overflow", strings.Repeat("Z", 80), values.Map{}),
	}, nil)
	header, err := buildRecordHeader(values.ViewInput{Record: &pane, Set: &set, Params: values.Map{
		"headerRelatedTree":           true,
		"headerRelatedStatusField":    "laneStatus",
		"headerRelatedParentFields":   []string{"parentLane"},
		"headerRelatedMaxLines":       2,
		"headerRelatedActiveStatuses": []string{"running"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(header.Children) != 4 || header.Facts["laneTitleColumnWidth"] != 11 {
		t.Fatalf("header has %d lines and facts %v, want 4 lines and title width 11", len(header.Children), header.Facts)
	}
	withChild := header.Children[2].Props["runs"].([]ochazukeui.InlineRun)
	withOverflow := header.Children[3].Props["runs"].([]ochazukeui.InlineRun)
	if len(withChild) != 4 || withChild[1].Text != " Short title" || withChild[3].Bg == "" ||
		len(withOverflow) != 3 || withOverflow[1].Text != " One        " || withOverflow[2].Text != "  +1 more" {
		t.Fatalf("expected aligned child swatch and overflow count, got %+v and %+v", withChild, withOverflow)
	}
}
