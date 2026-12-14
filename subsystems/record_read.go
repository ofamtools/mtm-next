package subsystems

import (
	"errors"
	"fmt"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) stepVisibleUnread(rs values.RunState, _ values.Args) values.RunState {
	refs := visibleUnreadRefs(rs.Screen())
	return rs.WithValue("", values.Map{
		"refs": refs, "count": len(refs),
		"title": fmt.Sprintf("Mark %d visible unread items as read?", len(refs)),
	})
}

func visibleUnreadRefs(screen values.Screen) []values.Ref {
	_, region := screen.Top().Page().FocusedLeaf()
	var refs []values.Ref
	seen := map[values.Ref]bool{}
	for _, rec := range region.Nav().VisibleItems().Items() {
		if ref := rec.Ref(); !ref.IsZero() && !seen[ref] && len(readFields(rec)) > 0 {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	return refs
}

func (p *Prototype) stepMarkAllRead(rs values.RunState, args values.Args) values.RunState {
	refs, typed := args["refs"].([]values.Ref)
	if _, supplied := args["refs"]; !supplied {
		refs = visibleUnreadRefs(rs.Screen())
	} else if !typed {
		for _, text := range args.Strings("refs") {
			ref, ok := values.ParseRef(text)
			if !ok {
				return rs.Fail(fmt.Errorf("records.markAllRead: invalid ref %q", text))
			}
			refs = append(refs, ref)
		}
	}
	patches := make([]values.PropertyPatch, 0, len(refs))
	seen := map[values.Ref]bool{}
	for _, ref := range refs {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		rec, err := p.records.Load(ref)
		if errors.Is(err, data.ErrNotFound) {
			continue
		}
		if err != nil {
			return rs.Fail(err)
		}
		if fields := readFields(rec); len(fields) > 0 {
			patches = append(patches, values.NewPropertyPatch(ref, fields))
		}
	}
	if len(patches) > 0 {
		if err := p.records.PatchMany(patches); err != nil {
			return rs.Fail(err)
		}
		screen, err := rs.Screen().ReloadTop()
		if err != nil {
			return rs.Fail(err)
		}
		rs = rs.WithScreen(screen.AtRev(p.reader.Rev()))
	}
	return rs.WithValue("", len(patches)).WithScreen(rs.Screen().Notify(values.Toast{
		Message: fmt.Sprintf("Marked %d items as read", len(patches)), Tone: "info",
	}))
}

// readFields recognizes read states through record properties, including
// properties already present on records that predate a schema declaration.
func readFields(rec values.Record) values.Map {
	var fields values.Map
	for _, prop := range rec.Fields() {
		var update any
		switch prop.Name {
		case "readAt":
			if prop.IsZero() {
				update = data.WriteTime{}
			}
		case "viewedAt":
			viewed, _ := time.Parse(time.RFC3339Nano, prop.DisplayText())
			updated, _ := time.Parse(time.RFC3339Nano, rec.Field("updatedAt").DisplayText())
			if viewed.IsZero() || viewed.Before(updated) {
				update = data.WriteTime{}
			}
		case "unread":
			unread, present := prop.AsBool()
			if unread || !present && prop.Value == nil && prop.Kind == values.FieldBool {
				update = false
			}
		case "readStatus":
			if prop.DisplayText() == "unread" {
				update = "read"
			}
		}
		if update != nil {
			if fields == nil {
				fields = values.Map{}
			}
			fields[prop.Name] = update
		}
	}
	return fields
}
