package values

import "time"

// WriteTime asks the record store adapter to stamp the property with the
// transaction's write timestamp (matching updatedAt so viewedAt/readAt stay
// aligned with the write).
type WriteTime struct{}

// RecordReadFields returns the property patch required to mark rec as read,
// or nil when rec is already read. Records without an explicit read-state
// property fall back to stamping readAt so every noun participates uniformly.
func RecordReadFields(rec Record, stamp any) Map {
	var fields Map
	hasReadProp := false
	for _, prop := range rec.Fields() {
		var update any
		switch prop.Name {
		case "readAt":
			hasReadProp = true
			if prop.IsZero() {
				update = stamp
			}
		case "viewedAt":
			hasReadProp = true
			viewed, _ := time.Parse(time.RFC3339Nano, prop.DisplayText())
			updated, _ := time.Parse(time.RFC3339Nano, rec.Field("updatedAt").DisplayText())
			if viewed.IsZero() || (!updated.IsZero() && viewed.Before(updated)) {
				update = stamp
			}
		case "unread":
			hasReadProp = true
			unread, present := prop.AsBool()
			if unread || !present && prop.Value == nil && prop.Kind == FieldBool {
				update = false
			}
		case "readStatus":
			hasReadProp = true
			if prop.DisplayText() == "unread" {
				update = "read"
			}
		}
		if update != nil {
			if fields == nil {
				fields = Map{}
			}
			fields[prop.Name] = update
		}
	}
	if !hasReadProp && !rec.Ref().IsZero() {
		return Map{"readAt": stamp}
	}
	return fields
}

// RecordUnreadFields returns the property patch required to mark rec as unread,
// or nil when rec is already unread.
func RecordUnreadFields(rec Record) Map {
	var fields Map
	for _, prop := range rec.Fields() {
		var update any
		switch prop.Name {
		case "readAt":
			if !prop.IsZero() {
				update = ""
			}
		case "viewedAt":
			if !prop.IsZero() {
				update = ""
			}
		case "unread":
			unread, present := prop.AsBool()
			if present && !unread {
				update = true
			}
		case "readStatus":
			if txt := prop.DisplayText(); txt != "" && txt != "unread" {
				update = "unread"
			}
		}
		if update != nil {
			if fields == nil {
				fields = Map{}
			}
			fields[prop.Name] = update
		}
	}
	return fields
}

// RecordIsUnread reports whether rec currently has an unread state that
// RecordReadFields would clear.
func RecordIsUnread(rec Record) bool {
	return len(RecordReadFields(rec, "now")) > 0
}

func (r Record) markRead(rs RunState, _ Args) RunState {
	fields := RecordReadFields(r, WriteTime{})
	if len(fields) == 0 {
		return rs.WithScreen(rs.Screen().Notify(Toast{Message: "Already read", Tone: "info"}))
	}
	saved, err := r.writer.Patch(r.ref, fields)
	next := r.applyRecordChange(rs, saved, err)
	if next.Err() != nil {
		return next
	}
	return next.WithScreen(next.Screen().Notify(Toast{Message: "Marked read", Tone: "info"}))
}

func (r Record) markUnread(rs RunState, _ Args) RunState {
	fields := RecordUnreadFields(r)
	if len(fields) == 0 {
		return rs.WithScreen(rs.Screen().Notify(Toast{Message: "Already unread", Tone: "info"}))
	}
	saved, err := r.writer.Patch(r.ref, fields)
	next := r.applyRecordChange(rs, saved, err)
	if next.Err() != nil {
		return next
	}
	return next.WithScreen(next.Screen().Notify(Toast{Message: "Marked unread", Tone: "info"}))
}

func (r Record) toggleRead(rs RunState, args Args) RunState {
	if RecordIsUnread(r) {
		return r.markRead(rs, args)
	}
	return r.markUnread(rs, args)
}
