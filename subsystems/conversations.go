package subsystems

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/activity"
	"ofam.dev/mtm-next/subsystems/values"
)

// serveActivity answers activity.event records and the ledger over them.
func (p *Prototype) serveActivity(reader *peerReader) {
	var changes activity.ChangeSource
	if p.store != nil {
		changes = destructiveChanges{store: p.store, reader: p.records.Reader()}
	}
	p.activity = activity.New(p.records.Reader(), changes)
	p.records.Serve(p.activity.Reader(), activity.Kind)
	reader.serve(p.records.Reader(), p.activity.Reader(), activity.Kind)
	p.ui.RegisterCollectionProjection("activity.ledger", p.projectActivityLedger)
}

func (p *Prototype) projectActivityLedger(_ values.Route, subject values.Record) (values.RecordSet, error) {
	rows, err := p.activity.Ledger(subject, activity.LedgerOptions{
		Limit:       p.settings.Int("activity.limit", 200),
		Destructive: p.settings.Bool("activity.showDestructive", true),
	})
	return rows.WithReader(p.reader), err
}

// destructiveChanges reads the store's change sets for the ledger.
type destructiveChanges struct {
	store  *data.Store
	reader values.GraphReader
}

func (c destructiveChanges) DestructiveChanges(ref values.Ref, rules activity.Destructive, limit int) ([]activity.Milestone, error) {
	var about *data.RecordRef
	if !ref.IsZero() {
		about = &data.RecordRef{Kind: ref.Kind, ID: ref.ID}
	}
	match := data.ChangeMatch{Actions: rules.Actions, Statuses: rules.Statuses}
	sets, err := c.store.HistoryMatching(about, match, limit)
	if err != nil {
		return nil, err
	}
	out := make([]activity.Milestone, 0, len(sets))
	for _, set := range sets {
		if change, ok := c.change(set, match); ok {
			out = append(out, change)
		}
	}
	return out, nil
}

func (c destructiveChanges) DestructiveChange(number int64, rules activity.Destructive) (activity.Milestone, bool, error) {
	set, err := c.store.ChangeSet(number)
	if err != nil || set == nil {
		return activity.Milestone{}, false, err
	}
	change, ok := c.change(*set, data.ChangeMatch{Actions: rules.Actions, Statuses: rules.Statuses})
	return change, ok, nil
}

func (c destructiveChanges) change(set data.ChangeSet, match data.ChangeMatch) (activity.Milestone, bool) {
	changes, action := match.Matched(c.store.Registry(), set)
	if len(changes) == 0 {
		return activity.Milestone{}, false
	}
	refs := map[values.Ref]bool{}
	for _, change := range changes {
		refs[values.Ref(change.Ref)] = true
	}
	ref := values.Ref(changes[0].Ref)
	return activity.Milestone{
		Number: set.Number, Action: action, Actor: cmp.Or(set.Actor.Label, set.Actor.ID, set.Actor.Kind), Ref: ref,
		Title: c.title(ref), Others: len(refs) - 1, At: set.CreatedAt,
	}, true
}

// title names a record as its noun and its human title, never by its id.
func (c destructiveChanges) title(ref values.Ref) string {
	schema, _ := c.reader.Schema(ref.Kind)
	noun := strings.ToLower(cmp.Or(schema.Title, ref.Kind))
	rec, err := c.reader.Load(ref)
	if err != nil {
		return "a " + noun
	}
	title := strings.TrimSpace(rec.HumanTitle())
	if title == "" || title == ref.ID || title == ref.String() {
		return "a " + noun
	}
	return noun + " “" + title + "”"
}

// seedTurns is how many of a conversation's latest turns a new agent is told.
const seedTurns = 6

// stepConversationSend sends a message to the agent a conversation is with. A
// task has a thread of its own and replies through it. Any other record's
// conversation is its turns: the message goes to the newest of their panes
// that is still live, or to a new agent told what was said.
func (p *Prototype) stepConversationSend(rs values.RunState, args values.Args) values.RunState {
	subject, err := p.conversationSubject(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	message := args.String("message", "")
	if strings.TrimSpace(message) == "" {
		return rs.Fail(errors.New("enter a message to send"))
	}
	if subject.Kind() == data.KindTask || subject.Kind() == data.KindNote {
		reply := cloneTaskThreadArgs(args)
		reply["ref"], reply["message"] = subject.Ref(), message
		return p.stepTaskReplyFollowUp(rs, reply)
	}
	if p.paneCtrl == nil {
		return rs.Fail(errors.New("live daemon runtime not available"))
	}
	mode, err := resolveThreadDeliveryMode(args)
	if err != nil {
		return rs.Fail(err)
	}
	ledger, err := p.activity.Ledger(subject, activity.LedgerOptions{Limit: p.settings.Int("activity.limit", 200)})
	if err != nil {
		return rs.Fail(err)
	}
	turns := ledger.Items()
	if pane, ok := p.conversationPane(turns, args); ok {
		prompt := message
		if subject.Kind() != data.KindTurn && subject.Kind() != data.KindPane {
			prompt = "About " + subject.HumanTitle() + ":\n\n" + message
		}
		var delivery paneDelivery
		rs, delivery = p.deliverPanePrompt(rs, args, pane.Ref(), mode, prompt, shortThreadSummary(message), subject.Ref().String())
		if rs.Err() != nil {
			return rs
		}
		verb := "Sent to "
		if delivery.queued() {
			verb = "Queued for "
		}
		rs = rs.WithValue("", values.Map{"ref": subject.Ref(), "pane": pane.Ref(), "spawned": false, "queued": delivery.queued(), "mode": delivery.mode})
		return notify(rs, verb+pane.HumanTitle(), "success")
	}
	return p.spawnConversation(rs, args, subject, turns, message)
}

func (p *Prototype) conversationSubject(rs values.RunState, args values.Args) (values.Record, error) {
	ref, err := optionalThreadRef(args, "ref", "")
	if err != nil {
		return values.Record{}, err
	}
	if route := rs.Screen().ActiveRoute(); ref.IsZero() && route.Ref != nil {
		ref = *route.Ref
	}
	if ref.IsZero() {
		return values.Record{}, errors.New("ref is required: a task, topic or turn")
	}
	return p.reader.Load(ref)
}

// conversationPane is the newest pane of turns, newest first, that still
// runs. target "new" asks for a new agent instead.
func (p *Prototype) conversationPane(turns []values.Record, args values.Args) (values.Record, bool) {
	if args.String("target", "auto") == "new" {
		return values.Record{}, false
	}
	seen := map[values.Ref]bool{}
	for _, turn := range turns {
		ref, ok := turn.Field("pane").AsRef()
		if !ok || seen[ref] {
			continue
		}
		seen[ref] = true
		if p.threadPaneLive(ref.ID) {
			if pane, err := p.reader.Load(ref); err == nil {
				return pane, true
			}
		}
	}
	return values.Record{}, false
}

// spawnConversation starts an agent where the last one worked, told what the
// conversation is about and how it went.
func (p *Prototype) spawnConversation(rs values.RunState, args values.Args, subject values.Record, turns []values.Record, message string) values.RunState {
	seed, err := p.conversationSeed(subject, turns)
	if err != nil {
		return rs.Fail(err)
	}
	spawn := values.Args{"title": subject.HumanTitle(), "prompt": seed.Prompt(message), "by": args["by"]}
	sources := append([]values.Record{subject}, turns...)
	for _, link := range []string{"task", "lane"} {
		for _, rec := range sources {
			if ref, ok := rec.Field(link).AsRef(); ok && !ref.IsZero() {
				spawn[link] = ref.ID
				break
			}
		}
	}
	for _, turn := range turns {
		ref, _ := turn.Field("pane").AsRef()
		pane, err := p.reader.Load(ref)
		if err != nil {
			continue
		}
		spawn["harness"], spawn["cwd"] = pane.Field("harness").DisplayText(), pane.Field("cwd").DisplayText()
		if profile, ok := pane.Field("agentProfile").AsRef(); ok && !profile.IsZero() {
			spawn["agentProfile"] = profile
		}
		break
	}
	for _, name := range []string{"harness", "cwd", "model", "agentProfile"} {
		if given := args[name]; given != nil && given != "" {
			spawn[name] = given
		}
	}
	rs = p.stepPaneSpawn(rs, spawn)
	if rs.Err() != nil {
		return rs
	}
	out, _ := rs.Value("$prev")
	result, _ := out.(values.Map)
	spawned, _ := result["pane"].(values.Map)
	pane, _ := values.Args(spawned).Ref("ref")
	if pane.IsZero() {
		return rs.Fail(errors.New("pane.spawn did not return a pane reference"))
	}
	rs = rs.WithValue("", values.Map{"ref": subject.Ref(), "pane": pane, "spawned": true, "queued": false, "mode": "spawn"})
	return notify(rs, "Started a new agent on "+subject.HumanTitle(), "success")
}

func (p *Prototype) conversationSeed(subject values.Record, turns []values.Record) (data.ConversationSeed, error) {
	seed := data.ConversationSeed{Title: subject.HumanTitle(), Summary: subject.Field("summary").DisplayText()}
	if len(turns) > seedTurns {
		turns = turns[:seedTurns]
	}
	for _, turn := range slices.Backward(turns) {
		seed.Turns = append(seed.Turns, data.ConversationTurn{
			Prompt: turn.Field("prompt").DisplayText(), Response: turn.Field("response").DisplayText(),
		})
	}
	linked, err := p.store.RelatedRecords(data.RecordRef{Kind: subject.Kind(), ID: subject.Ref().ID}, data.RelContext, data.Outgoing)
	if err != nil {
		return seed, fmt.Errorf("read the conversation's context: %w", err)
	}
	for _, rec := range linked {
		if !rec.IsArchived() {
			seed.Context = append(seed.Context, p.store.FormatShareableContextMarkdown(rec))
		}
	}
	return seed, nil
}
