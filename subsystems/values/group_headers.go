package values

// Group heading rows make the heading of every open group a selectable row,
// the same record its collapsed row is. The cursor can land on a heading and
// the group's fold keys and its action close it again from there.

// GroupHeadingRows reports whether open groups draw their heading as a row.
func (n Nav) GroupHeadingRows() bool { return n.headingRows }

// HasGroupHeadingRow reports whether the open group draws its heading as a
// selectable row. A group led by its own selectable project row needs none.
func (n Nav) HasGroupHeadingRow(group Group) bool {
	if !n.headingRows || group.Label == "" || group.Items.Empty() {
		return false
	}
	first, _ := group.Items.First()
	return !n.IsProjectHeader(first)
}

// GroupRowLabel returns the group a heading row or a collapsed group row stands for.
func GroupRowLabel(rec Record) (string, bool) {
	if row, _ := rec.Field("groupRow").AsBool(); !row || rec.Kind() != "group" {
		return "", false
	}
	label := rec.Field("groupLabel").DisplayText()
	return label, label != ""
}

// OnGroupRow reports whether the cursor sits on a group heading or collapsed group row.
func (n Nav) OnGroupRow() bool {
	rec, ok := n.Selected()
	if !ok {
		return false
	}
	_, row := GroupRowLabel(rec)
	return row
}

// groupRowTarget is the row the cursor rests on after group label opens: its
// heading when headings are rows, else its first record.
func (n Nav) groupRowTarget(label string) (Ref, bool) {
	group, found := n.GroupForLabel(label)
	if !found {
		return Ref{}, false
	}
	if n.HasGroupHeadingRow(group) {
		return collapsedGroupRef(label), true
	}
	first, ok := group.Items.First()
	return first.Ref(), ok
}

// HeaderRow returns the group's own record when it is one of the group's rows.
func (g Group) HeaderRow() (Record, bool) {
	if g.header.Ref().IsZero() {
		return Record{}, false
	}
	for _, rec := range g.Items.Items() {
		if rec.Ref() == g.header.Ref() {
			return rec, true
		}
	}
	return Record{}, false
}

// leadWithHeader keeps a header row first when a sort moved it among its children.
func (g Group) leadWithHeader() Group {
	header, ok := g.HeaderRow()
	if !ok {
		return g
	}
	if first, _ := g.Items.First(); first.Ref() == header.Ref() {
		return g
	}
	rows := []Record{header}
	for _, rec := range g.Items.Items() {
		if rec.Ref() != header.Ref() {
			rows = append(rows, rec)
		}
	}
	return g.withItems(NewRecordSet(rows, g.Items.reader).WithFields(g.Items.AllFields()))
}

// ChildCount is the number of rows beneath the group's heading.
func (g Group) ChildCount() int {
	if _, ok := g.HeaderRow(); ok {
		return g.Items.Len() - 1
	}
	return g.Items.Len()
}
