package values

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// OutlineRowMeta declares one right-aligned metadata column projected onto
// TreeNode.Meta for rows matching an OutlineRow.
type OutlineRowMeta struct {
	Field    string            `json:"field,omitempty"`
	Fields   []string          `json:"fields,omitempty"`
	Prefix   string            `json:"prefix,omitempty"`
	Tone     string            `json:"tone,omitempty"`
	ToneMap  map[string]string `json:"toneMap,omitempty"`
	Format   string            `json:"format,omitempty"`   // "" (raw), "relative", or "short"
	MaxWidth int               `json:"maxWidth,omitempty"` // rune limit for "short" (default 6)
}

// OutlineRow says how rows read: a badge or icon, an optional field prefix,
// the first of Fields that holds text on one line, and optional right-aligned
// metadata columns.
type OutlineRow struct {
	Kind        string                  `json:"kind,omitempty"` // rows of this kind; a drawer source names its own rows
	Badge       string                  `json:"badge,omitempty"`
	Tone        string                  `json:"tone,omitempty"`
	Fields      []string                `json:"fields,omitempty"`
	IconField   string                  `json:"iconField,omitempty"`
	IconMap     map[string]ChoiceOption `json:"iconMap,omitempty"`
	PrefixField string                  `json:"prefixField,omitempty"`
	PrefixMap   map[string]string       `json:"prefixMap,omitempty"`
	UnreadWhere []PropertyPredicate     `json:"unreadWhere,omitempty"`
	Meta        []OutlineRowMeta        `json:"meta,omitempty"`
}

// MatchesUnread reports whether rec satisfies all UnreadWhere predicates.
func (r OutlineRow) MatchesUnread(rec Record) bool {
	if len(r.UnreadWhere) == 0 {
		return false
	}
	for _, pred := range r.UnreadWhere {
		if !pred.matches(rec.Field(pred.Field)) {
			return false
		}
	}
	return true
}

// OutlineDrawer attaches related records beneath every row of Kind. A drawer
// is read when it opens, so a long list costs nothing until then, and its
// rows are the related records themselves: they open, yank and archive as
// they do anywhere else, but take no part in the hierarchy's order.
type OutlineDrawer struct {
	Kind    string `json:"kind"`
	Setting string `json:"setting,omitempty"` // boolean setting; false removes the drawer
	// Branch shows the owner as a closed branch before the drawer is read, so
	// the fold keys open it. Without it only collection.toggleDrawer does.
	Branch          bool                  `json:"branch,omitempty"`
	Count           string                `json:"count,omitempty"`          // relation counted after the owner's title
	GroupBy         string                `json:"groupBy,omitempty"`        // reference field that puts rows under a header row
	SectionSetting  string                `json:"sectionSetting,omitempty"` // boolean setting; false flattens Section groups
	SectionsEnabled *bool                 `json:"sectionsEnabled,omitempty"`
	SortBy          []string              `json:"sortBy,omitempty"` // orders the rows of every source together by the first of these each row holds
	Empty           string                `json:"empty,omitempty"`  // the row an open drawer with no records shows
	Sources         []OutlineDrawerSource `json:"sources"`
}

// OutlineDrawerSource is one collection of a drawer and how its rows read.
type OutlineDrawerSource struct {
	OutlineRow
	Setting            string              `json:"setting,omitempty"`            // boolean setting; false leaves the collection out
	Section            string              `json:"section,omitempty"`            // collapsible drawer section title (e.g. Lanes, Notes, Sources, Artifacts)
	RecentLimit        int                 `json:"recentLimit,omitempty"`        // caps non-AlwaysWhere rows to newest N (0 = all)
	RecentLimitSetting string              `json:"recentLimitSetting,omitempty"` // integer setting overriding RecentLimit
	RecentBy           []string            `json:"recentBy,omitempty"`           // timestamp/sort fields used to pick newest rows
	AlwaysWhere        []PropertyPredicate `json:"alwaysWhere,omitempty"`        // any matching predicate always surfaces the row regardless of RecentLimit
	Source             SourceConfig        `json:"source"`
}

// WithSettings leaves out the drawers and drawer sources a setting turns off,
// and resolves per-drawer section and recency limit settings.
func (c OutlineConfig) WithSettings(settings SettingsReader) OutlineConfig {
	if settings == nil || len(c.Drawers) == 0 {
		return c
	}
	off := func(key string) bool { return key != "" && !settings.Bool(key, true) }
	drawers := make([]OutlineDrawer, 0, len(c.Drawers))
	for _, drawer := range c.Drawers {
		if off(drawer.Setting) {
			continue
		}
		if drawer.SectionSetting != "" {
			enabled := settings.Bool(drawer.SectionSetting, true)
			drawer.SectionsEnabled = &enabled
		}
		sources := make([]OutlineDrawerSource, 0, len(drawer.Sources))
		for _, source := range drawer.Sources {
			if off(source.Setting) {
				continue
			}
			if source.RecentLimitSetting != "" {
				source.RecentLimit = settings.Int(source.RecentLimitSetting, source.RecentLimit)
			}
			sources = append(sources, source)
		}
		drawer.Sources = sources
		drawers = append(drawers, drawer)
	}
	c.Drawers = drawers
	return c
}

// Sharing adds the rows and drawers of other for the kinds c says nothing of.
func (c OutlineConfig) Sharing(other OutlineConfig) OutlineConfig {
	c.Rows, c.Drawers = slices.Clone(c.Rows), slices.Clone(c.Drawers)
	for _, row := range other.Rows {
		if !slices.ContainsFunc(c.Rows, func(own OutlineRow) bool { return own.Kind == row.Kind }) {
			c.Rows = append(c.Rows, row)
		}
	}
	for _, drawer := range other.Drawers {
		if !slices.ContainsFunc(c.Drawers, func(own OutlineDrawer) bool { return own.Kind == drawer.Kind }) {
			c.Drawers = append(c.Drawers, drawer)
		}
	}
	return c
}

// drawerKinds lists the kinds the drawers read, so a change of one refreshes
// the outline.
func (c OutlineConfig) drawerKinds() []string {
	var kinds []string
	for _, drawer := range c.Drawers {
		if drawer.Count != "" {
			kinds = append(kinds, drawer.Count)
		}
		for _, source := range drawer.Sources {
			kinds = append(kinds, source.Source.Kind)
			kinds = append(kinds, source.Source.Via...)
		}
	}
	return kinds
}

type drawerRow struct {
	record Record
	parent Ref // the owner, or the header row it is grouped under
	style  OutlineRow
}

// outlineDrawers is the drawer state of an Outline: which are open, what the
// open ones read, and where those rows sit in the current projection.
type outlineDrawers struct {
	toggled map[Ref]bool
	openAll bool
	initial map[Ref]bool // open without having been toggled
	rows    map[Ref][]drawerRow
	counts  map[Ref]int
	under   map[Ref][]Ref
	owners  map[Ref]Ref
	styles  map[Ref]OutlineRow
}

func (o Outline) rowsUnder(ref Ref) []Ref {
	if attached := o.drawers.under[ref]; len(attached) > 0 {
		return slices.Concat(attached, o.children[ref])
	}
	return o.children[ref]
}

func (o Outline) drawerFor(ref Ref) (OutlineDrawer, bool) {
	i := slices.IndexFunc(o.config.Drawers, func(drawer OutlineDrawer) bool { return drawer.Kind == ref.Kind })
	if i < 0 {
		return OutlineDrawer{}, false
	}
	return o.config.Drawers[i], true
}

// DrawerOpen reports whether ref has a drawer and it is open.
func (o Outline) DrawerOpen(ref Ref) bool {
	if _, ok := o.drawerFor(ref); !ok {
		return false
	}
	if open, toggled := o.drawers.toggled[ref]; toggled {
		return open
	}
	return o.drawers.initial[ref]
}

// closedBranch reports whether ref shows as a branch that has not been read.
func (o Outline) closedBranch(ref Ref) bool {
	drawer, ok := o.drawerFor(ref)
	return ok && drawer.Branch && !o.DrawerOpen(ref)
}

// InDrawer reports whether ref is a drawer's row and not one of the
// hierarchy's own records.
func (o Outline) InDrawer(ref Ref) bool {
	_, attached := o.drawers.owners[ref]
	return attached
}

// rowOwner is the hierarchy's own row that ref belongs to.
func (o Outline) rowOwner(ref Ref) Ref {
	for owner, attached := o.drawers.owners[ref]; attached; owner, attached = o.drawers.owners[ref] {
		ref = owner
	}
	return ref
}

// Row returns how rec's row reads, with its count and on one line. False
// leaves the row to its template.
func (o Outline) Row(rec Record) (OutlineRow, string, bool) {
	ref := rec.Ref()
	style, styled := o.drawers.styles[ref]
	if !styled {
		if i := slices.IndexFunc(o.config.Rows, func(row OutlineRow) bool { return row.Kind == ref.Kind }); i >= 0 {
			style, styled = o.config.Rows[i], true
		}
	}
	count, counted := o.drawers.counts[ref]
	if !styled && !counted {
		return OutlineRow{}, "", false
	}
	var label string
	for _, field := range style.Fields {
		if label = strings.Join(strings.Fields(rec.Field(field).DisplayText()), " "); label != "" {
			break
		}
	}
	if label == "" {
		label = strings.Join(strings.Fields(rec.HumanTitle()), " ")
	}
	if prefix := style.labelPrefix(rec); prefix != "" && !strings.HasPrefix(label, prefix) {
		label = prefix + " " + label
	}
	if counted {
		label = fmt.Sprintf("%s (%d)", label, count)
	}
	return style, label, true
}

func (r OutlineRow) labelPrefix(rec Record) string {
	if r.PrefixField == "" {
		return ""
	}
	raw := strings.TrimSpace(rec.Field(r.PrefixField).DisplayText())
	if raw == "" {
		return ""
	}
	if len(r.PrefixMap) > 0 {
		return r.PrefixMap[raw]
	}
	return "[" + raw + "]"
}

// BadgeWidth is the width every badge is padded to, so labels share an edge.
func (o Outline) BadgeWidth() int {
	width := 0
	for _, row := range o.config.Rows {
		width = max(width, len([]rune(row.Badge)))
	}
	for _, drawer := range o.config.Drawers {
		for _, source := range drawer.Sources {
			width = max(width, len([]rune(source.Badge)))
		}
	}
	return width
}

func (o Outline) setDrawer(ref Ref, open bool) Outline {
	o.drawers.toggled = maps.Clone(o.drawers.toggled)
	if o.drawers.toggled == nil {
		o.drawers.toggled = map[Ref]bool{}
	}
	o.drawers.toggled[ref] = open
	return o.readDrawers(false)
}

// ToggleDrawer opens or closes ref's drawer. On a row inside a drawer with
// none of its own it closes the drawer around it.
func (o Outline) ToggleDrawer(ref Ref) Outline {
	for {
		if _, ok := o.drawerFor(ref); ok {
			break
		}
		owner, attached := o.drawers.owners[ref]
		if !attached {
			return o
		}
		ref = owner
	}
	open := !o.DrawerOpen(ref)
	if open && o.Folded(ref) {
		o = o.Fold(ref, "open")
	}
	return o.setDrawer(ref, open)
}

func (o Outline) openBranches() Outline {
	if !slices.ContainsFunc(o.config.Drawers, func(drawer OutlineDrawer) bool { return drawer.Branch }) {
		return o
	}
	o.drawers.toggled, o.drawers.openAll = nil, true
	return o.readDrawers(false)
}

// readDrawers reads the open drawers again, outermost first, and places them.
// recount refreshes branch counts across all base items; interactive toggles
// reuse existing counts when present.
func (o Outline) readDrawers(recount bool) Outline {
	if len(o.config.Drawers) == 0 {
		return o.keepFocus()
	}
	base := make([]Ref, 0, len(o.items))
	for ref := range o.items {
		if !o.InDrawer(ref) {
			base = append(base, ref)
		}
	}
	if recount || o.drawers.counts == nil {
		o = o.countDrawers(base)
	}
	o.drawers.rows, o.drawers.initial = map[Ref][]drawerRow{}, map[Ref]bool{}
	seen := map[Ref]bool{}
	var read func(owner Record)
	read = func(owner Record) {
		drawer, ok := o.drawerFor(owner.Ref())
		if !ok || seen[owner.Ref()] {
			return
		}
		seen[owner.Ref()] = true
		rows := drawer.read(owner)
		o.drawers.rows[owner.Ref()] = rows
		if o.config.OpenDrawers && !o.InDrawer(owner.Ref()) && o.drawers.initial[owner.Ref()] {
			for _, row := range slices.Backward(rows) {
				if _, ok := o.drawerFor(row.record.Ref()); ok {
					o.drawers.initial[row.record.Ref()] = true
					break
				}
			}
		}
		for _, row := range rows {
			if o.DrawerOpen(row.record.Ref()) {
				read(row.record)
			}
		}
	}
	for _, ref := range base {
		drawer, _ := o.drawerFor(ref)
		o.drawers.initial[ref] = o.config.OpenDrawers || drawer.Branch && o.drawers.openAll
		if o.DrawerOpen(ref) {
			read(o.items[ref])
		}
	}
	return o.attachDrawers()
}

func (o Outline) countDrawers(base []Ref) Outline {
	o.drawers.counts = nil
	for _, drawer := range o.config.Drawers {
		if drawer.Count == "" {
			continue
		}
		owners := slices.DeleteFunc(slices.Clone(base), func(ref Ref) bool { return ref.Kind != drawer.Kind })
		if len(owners) == 0 || o.items[owners[0]].Reader() == nil {
			continue
		}
		linked, err := ReadRelatedBatch(o.items[owners[0]].Reader(), owners, []string{drawer.Count})
		if err != nil {
			continue // The open drawer reports the same error as a row.
		}
		if o.drawers.counts == nil {
			o.drawers.counts = map[Ref]int{}
		}
		for _, owner := range owners {
			o.drawers.counts[owner] = len(linked[owner][drawer.Count])
		}
	}
	return o
}

type sourcedDrawerRow struct {
	row    drawerRow
	source OutlineDrawerSource
}

// read resolves the drawer's sources around owner into its rows.
func (d OutlineDrawer) read(owner Record) []drawerRow {
	var entries []sourcedDrawerRow
	for _, source := range d.Sources {
		nav, err := source.Source.RelatedNav("", owner, owner.Route(""), owner.Reader())
		if err != nil {
			return []drawerRow{drawerNote(owner, "Cannot read this: "+err.Error(), "danger")}
		}
		for _, rec := range nav.Items().Items() {
			if rec.Ref() != owner.Ref() {
				entries = append(entries, sourcedDrawerRow{
					row:    drawerRow{record: rec, parent: owner.Ref(), style: source.OutlineRow},
					source: source,
				})
			}
		}
	}
	if len(entries) == 0 {
		if d.Empty == "" {
			return nil
		}
		return []drawerRow{drawerNote(owner, d.Empty, "muted")}
	}
	if d.useSections() {
		return d.groupBySection(owner, entries)
	}
	rows := d.flattenSourcedRows(entries)
	if len(d.SortBy) > 0 {
		slices.SortStableFunc(rows, func(a, b drawerRow) int { return d.compare(a.record, b.record) })
	}
	if d.GroupBy == "" {
		return rows
	}
	return groupDrawerRows(owner, d.GroupBy, rows)
}

func (d OutlineDrawer) useSections() bool {
	if d.SectionsEnabled != nil && !*d.SectionsEnabled {
		return false
	}
	return slices.ContainsFunc(d.Sources, func(s OutlineDrawerSource) bool { return s.Section != "" })
}

type drawerSectionBucket struct {
	name        string
	rows        []drawerRow
	seen        map[Ref]bool
	recentLimit int
	recentBy    []string
	alwaysWhere []PropertyPredicate
}

func (d OutlineDrawer) groupBySection(owner Record, entries []sourcedDrawerRow) []drawerRow {
	var unsectioned []drawerRow
	var buckets []*drawerSectionBucket
	byName := map[string]*drawerSectionBucket{}
	for _, entry := range entries {
		name := entry.source.Section
		if name == "" {
			unsectioned = append(unsectioned, entry.row)
			continue
		}
		bucket, ok := byName[name]
		if !ok {
			bucket = &drawerSectionBucket{name: name, seen: map[Ref]bool{}}
			byName[name] = bucket
			buckets = append(buckets, bucket)
		}
		if entry.source.RecentLimit > 0 && bucket.recentLimit == 0 {
			bucket.recentLimit = entry.source.RecentLimit
		}
		if len(entry.source.RecentBy) > 0 && len(bucket.recentBy) == 0 {
			bucket.recentBy = entry.source.RecentBy
		}
		for _, pred := range entry.source.AlwaysWhere {
			if !slices.Contains(bucket.alwaysWhere, pred) {
				bucket.alwaysWhere = append(bucket.alwaysWhere, pred)
			}
		}
		if bucket.seen[entry.row.record.Ref()] {
			continue
		}
		bucket.seen[entry.row.record.Ref()] = true
		bucket.rows = append(bucket.rows, entry.row)
	}
	var out []drawerRow
	if len(unsectioned) > 0 {
		if len(d.SortBy) > 0 {
			slices.SortStableFunc(unsectioned, func(a, b drawerRow) int { return d.compare(a.record, b.record) })
		}
		out = append(out, unsectioned...)
	}
	for _, bucket := range buckets {
		total := len(bucket.rows)
		surfaced := d.surfaceBucketRows(bucket)
		if len(surfaced) == 0 {
			continue
		}
		ref := Ref{Kind: "group", ID: fmt.Sprintf("%s/section/%s", owner.Ref(), bucket.name)}
		fields := Map{
			"title":        bucket.name,
			"groupRow":     true,
			"groupTitle":   bucket.name,
			"groupCount":   len(surfaced),
			"sectionTotal": total,
		}
		style := OutlineRow{Tone: "muted"}
		if total > len(surfaced) {
			fields["sectionSummary"] = fmt.Sprintf("%d of %d", len(surfaced), total)
			style.Meta = []OutlineRowMeta{{Field: "sectionSummary", Tone: "muted"}}
		}
		header := NewRecord(ref, Schema{Kind: ref.Kind}, fields, nil, nil)
		out = append(out, drawerRow{record: header, parent: owner.Ref(), style: style})
		for _, member := range surfaced {
			member.parent = ref
			out = append(out, member)
		}
	}
	return out
}

func (d OutlineDrawer) flattenSourcedRows(entries []sourcedDrawerRow) []drawerRow {
	var buckets []*drawerSectionBucket
	byKey := map[string]*drawerSectionBucket{}
	seenGlobal := map[Ref]bool{}
	var out []drawerRow
	for _, entry := range entries {
		if entry.source.RecentLimit <= 0 {
			if seenGlobal[entry.row.record.Ref()] {
				continue
			}
			seenGlobal[entry.row.record.Ref()] = true
			out = append(out, entry.row)
			continue
		}
		key := cmp.Or(entry.source.Section, entry.source.Source.Kind)
		bucket, ok := byKey[key]
		if !ok {
			bucket = &drawerSectionBucket{name: key, seen: map[Ref]bool{}}
			byKey[key] = bucket
			buckets = append(buckets, bucket)
		}
		if bucket.recentLimit == 0 {
			bucket.recentLimit = entry.source.RecentLimit
		}
		if len(entry.source.RecentBy) > 0 && len(bucket.recentBy) == 0 {
			bucket.recentBy = entry.source.RecentBy
		}
		for _, pred := range entry.source.AlwaysWhere {
			if !slices.Contains(bucket.alwaysWhere, pred) {
				bucket.alwaysWhere = append(bucket.alwaysWhere, pred)
			}
		}
		if bucket.seen[entry.row.record.Ref()] {
			continue
		}
		bucket.seen[entry.row.record.Ref()] = true
		bucket.rows = append(bucket.rows, entry.row)
	}
	for _, bucket := range buckets {
		for _, row := range d.surfaceBucketRows(bucket) {
			if seenGlobal[row.record.Ref()] {
				continue
			}
			seenGlobal[row.record.Ref()] = true
			out = append(out, row)
		}
	}
	return out
}

func (d OutlineDrawer) surfaceBucketRows(bucket *drawerSectionBucket) []drawerRow {
	rows := bucket.rows
	if bucket.recentLimit <= 0 {
		if len(d.SortBy) > 0 {
			rows = slices.Clone(rows)
			slices.SortStableFunc(rows, func(a, b drawerRow) int { return d.compare(a.record, b.record) })
		}
		return rows
	}
	var always, rest []drawerRow
	for _, row := range rows {
		if matchesAnyPredicate(row.record, bucket.alwaysWhere) {
			always = append(always, row)
		} else {
			rest = append(rest, row)
		}
	}
	recentFields := bucket.recentBy
	if len(recentFields) == 0 {
		recentFields = []string{"updatedAt", "createdAt", "startedAt"}
	}
	slices.SortStableFunc(rest, func(a, b drawerRow) int {
		return compareByFields(b.record, a.record, recentFields)
	})
	if len(rest) > bucket.recentLimit {
		rest = rest[:bucket.recentLimit]
	}
	if len(d.SortBy) > 0 {
		slices.SortStableFunc(always, func(a, b drawerRow) int { return d.compare(a.record, b.record) })
	}
	return slices.Concat(always, rest)
}

func matchesAnyPredicate(rec Record, preds []PropertyPredicate) bool {
	for _, pred := range preds {
		if pred.matches(rec.Field(pred.Field)) {
			return true
		}
	}
	return false
}

// compare orders two rows by when they happened, or by text for a field that
// holds no time.
func (d OutlineDrawer) compare(a, b Record) int {
	return compareByFields(a, b, d.SortBy)
}

func compareByFields(a, b Record, fields []string) int {
	key := func(rec Record) (string, time.Time) {
		for _, field := range fields {
			if text := rec.Field(field).DisplayText(); text != "" {
				at, _ := time.Parse(time.RFC3339Nano, text)
				return text, at
			}
		}
		return "", time.Time{}
	}
	textA, atA := key(a)
	textB, atB := key(b)
	if !atA.IsZero() && !atB.IsZero() {
		return atA.Compare(atB)
	}
	return cmp.Compare(textA, textB)
}

func drawerNote(owner Record, text, tone string) drawerRow {
	ref := Ref{Kind: "group", ID: owner.Ref().String() + "/note"}
	rec := NewRecord(ref, Schema{Kind: ref.Kind}, Map{"title": text}, nil, nil).WithDefaultRoute(owner.DefaultRoute())
	return drawerRow{record: rec, parent: owner.Ref(), style: OutlineRow{Tone: tone}}
}

// groupDrawerRows puts rows under one header per value of field, in the order
// the values first appear. A header opens the record its value names.
func groupDrawerRows(owner Record, field string, rows []drawerRow) []drawerRow {
	set := make([]Record, len(rows))
	for i, row := range rows {
		set[i] = row.record
	}
	styles := make(map[Ref]OutlineRow, len(rows))
	for _, row := range rows {
		styles[row.record.Ref()] = row.style
	}
	var out []drawerRow
	for i, group := range NewRecordSet(set, owner.Reader()).GroupBy(field) {
		header := group.Header()
		title := CollapsedGroupTitle(group)
		if header.Ref().IsZero() {
			title = "No " + field
		}
		ref := Ref{Kind: "group", ID: fmt.Sprintf("%s/%s/%d", owner.Ref(), field, i)}
		if !header.Ref().IsZero() {
			ref.ID = owner.Ref().String() + "/" + header.Ref().String()
		}
		fields := Map{
			"title": fmt.Sprintf("%s (%d)", title, group.Items.Len()), "groupRow": true,
			"groupTitle": title, "groupCount": group.Items.Len(),
		}
		rec := NewRecord(ref, Schema{Kind: ref.Kind}, fields, nil, nil)
		if !header.Ref().IsZero() {
			fields["groupHeaderRef"] = header.Ref()
			rec = NewRecord(ref, Schema{Kind: ref.Kind}, fields, nil, nil).WithDefaultRoute(header.DefaultRoute())
		}
		out = append(out, drawerRow{record: rec, parent: owner.Ref(), style: OutlineRow{Tone: "muted"}})
		for _, member := range group.Items.Items() {
			out = append(out, drawerRow{record: member, parent: ref, style: styles[member.Ref()]})
		}
	}
	return out
}

// attachDrawers places the rows already read under the owners this projection
// holds. A record two open drawers share gets a row of its own in each.
func (o Outline) attachDrawers() Outline {
	base := make([]Ref, 0, len(o.items))
	items := make(map[Ref]Record, len(o.items))
	for ref, rec := range o.items {
		if !o.InDrawer(ref) {
			items[ref] = rec
			base = append(base, ref)
		}
	}
	o.items, o.treeParent = items, maps.Clone(o.treeParent)
	o.drawers.under, o.drawers.owners, o.drawers.styles = map[Ref][]Ref{}, map[Ref]Ref{}, map[Ref]OutlineRow{}
	var attach func(owner Ref)
	attach = func(owner Ref) {
		for _, row := range o.drawers.rows[owner] {
			rec := row.record
			if _, drawn := o.items[rec.Ref()]; drawn {
				rec = repeatedRow(owner, rec)
			}
			ref := rec.Ref()
			o.items[ref], o.treeParent[ref] = rec, row.parent
			o.drawers.under[row.parent] = append(o.drawers.under[row.parent], ref)
			o.drawers.owners[ref], o.drawers.styles[ref] = row.parent, row.style
			if ref == row.record.Ref() {
				attach(ref)
			}
		}
	}
	slices.SortFunc(base, func(a, b Ref) int { return cmp.Compare(a.String(), b.String()) })
	for _, ref := range base {
		attach(ref)
	}
	o.buildDepths()
	return o.keepFocus()
}

// repeatedRow stands for a record another row already shows. It reads and
// opens as that record.
func repeatedRow(owner Ref, rec Record) Record {
	fields := maps.Clone(rec.Raw())
	fields["title"], fields["groupHeaderRef"] = rec.HumanTitle(), rec.Ref()
	ref := Ref{Kind: "group", ID: owner.String() + "/" + rec.Ref().String()}
	return NewRecord(ref, Schema{Kind: ref.Kind}, fields, nil, nil).WithDefaultRoute(rec.DefaultRoute())
}

func (r Region) toggleDrawer(Args) Region {
	r.nav = r.nav.changeOutline(Outline.ToggleDrawer)
	return r
}

// drawerKind is the kind of the selected row when a drawer holds it.
func (r Region) drawerKind() string {
	if r.nav.outline == nil {
		return ""
	}
	rec, ok := r.Selected()
	if !ok || !r.nav.outline.InDrawer(rec.Ref()) {
		return ""
	}
	return rec.Kind()
}
