package activity

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

const changePrefix = "change"

// destructiveData names the change set actions, and the values a status
// changes to, that end or remove a record.
//
//go:embed destructive.json
var destructiveData []byte

// Destructive says which changes count as destructive.
type Destructive struct {
	Actions  []string `json:"actions"`
	Statuses []string `json:"statuses"`
}

// Milestone is one destructive change set: what it did to Ref and to how many
// other records.
type Milestone struct {
	Number int64
	Action string // the change set's action, or the status it set
	Actor  string
	Ref    values.Ref
	Title  string
	Others int
	At     time.Time
}

// ChangeSource reads destructive change sets, newest first: those that
// touched ref, or any when ref is empty.
type ChangeSource interface {
	DestructiveChanges(ref values.Ref, rules Destructive, limit int) ([]Milestone, error)
	DestructiveChange(number int64, rules Destructive) (Milestone, bool, error)
}

// LedgerOptions bounds a ledger.
type LedgerOptions struct {
	Limit       int  // most rows listed
	Destructive bool // whether destructive changes are listed
}

func destructiveRules() (Destructive, error) {
	var rules Destructive
	err := json.Unmarshal(destructiveData, &rules)
	return rules, err
}

func (c Milestone) event() Event {
	text := strings.ToUpper(c.Action[:1]) + c.Action[1:] + " " + cmp.Or(c.Title, "a record")
	if c.Others > 0 {
		text += fmt.Sprintf(" and %d more", c.Others)
	}
	if c.Actor != "" {
		text += " · by " + c.Actor
	}
	return Event{id: changePrefix + "/" + strconv.FormatInt(c.Number, 10), kind: Destruct, text: text, action: c.Action, record: c.Ref, at: c.At}
}

func (e *engine) milestones(ref values.Ref, limit int) ([]values.Record, error) {
	if e.changes == nil {
		return nil, nil
	}
	rules, err := destructiveRules()
	if err != nil {
		return nil, err
	}
	changes, err := e.changes.DestructiveChanges(ref, rules, limit)
	if err != nil {
		return nil, err
	}
	out := make([]values.Record, len(changes))
	for i, change := range changes {
		out[i] = change.event().Record()
	}
	e.remember(out)
	return out, nil
}

func (e *engine) milestone(id string) (bool, error) {
	number, err := strconv.ParseInt(strings.TrimPrefix(id, changePrefix+"/"), 10, 64)
	if err != nil || e.changes == nil {
		return false, nil
	}
	rules, err := destructiveRules()
	if err != nil {
		return false, err
	}
	change, found, err := e.changes.DestructiveChange(number, rules)
	if found {
		e.remember([]values.Record{change.event().Record()})
	}
	return found, err
}

func (e *engine) ledger(subject values.Record, options LedgerOptions) (values.RecordSet, error) {
	turns, err := e.turnsAround(subject, options.Limit)
	if err != nil {
		return values.RecordSet{}, err
	}
	var milestones []values.Record
	if options.Destructive {
		if milestones, err = e.milestones(subject.Ref(), options.Limit); err != nil {
			return values.RecordSet{}, err
		}
	}
	return values.NewRecordSet(mergeLedger(turns, milestones, options.Limit), e.reader), nil
}

// turnsAround lists the turns of subject: its own, and those of its panes.
func (e *engine) turnsAround(subject values.Record, limit int) ([]values.Record, error) {
	ref := subject.Ref()
	if ref.IsZero() {
		set, err := e.reader.Query(values.QuerySpec{Kind: "turn", SortBy: "createdAt", Desc: true, Limit: limit})
		return set.Items(), err
	}
	if ref.Kind == "turn" {
		return []values.Record{subject}, nil
	}
	own, err := e.reader.Related(ref, "turn")
	if err != nil || ref.Kind == "pane" || ref.Kind == "topic" {
		return own, err
	}
	panes, err := e.reader.Related(ref, "pane")
	if err != nil {
		return nil, err
	}
	refs := make([]values.Ref, len(panes))
	for i, pane := range panes {
		refs[i] = pane.Ref()
	}
	linked, err := values.ReadRelatedBatch(e.reader, refs, []string{"turn"})
	if err != nil {
		return nil, err
	}
	seen := map[values.Ref]bool{}
	for _, turn := range own {
		seen[turn.Ref()] = true
	}
	for _, pane := range refs {
		for _, turn := range linked[pane]["turn"] {
			task, _ := turn.Field("task").AsRef()
			// A pane moves between tasks; its turns stay with the task they name.
			elsewhere := ref.Kind == "task" && !task.IsZero() && task != ref
			if !seen[turn.Ref()] && !elsewhere {
				seen[turn.Ref()] = true
				own = append(own, turn)
			}
		}
	}
	return own, nil
}

// mergeLedger orders turns and milestones together, newest first, and keeps
// the latest limit rows.
func mergeLedger(turns, milestones []values.Record, limit int) []values.Record {
	when := func(rec values.Record) time.Time {
		if rec.Kind() == Kind {
			return parseTime(rec, "at")
		}
		return parseTime(rec, "startedAt", "createdAt")
	}
	newestFirst := func(a, b values.Record) int { return when(b).Compare(when(a)) }
	rows := slices.Concat(turns, milestones)
	slices.SortStableFunc(rows, newestFirst)
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}
