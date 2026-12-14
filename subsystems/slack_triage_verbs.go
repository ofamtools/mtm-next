package subsystems

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerSlackTriageVerbs(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["slack.thread.dismiss"] = p.stepSlackThreadDismiss
	steps["slack.message.dismiss"] = p.stepSlackMessageDismiss
	steps["slack.thread.promote"] = p.stepSlackThreadPromote
	steps["slack.ingest"] = p.stepSlackIngest
}

func (p *Prototype) stepSlackThreadDismiss(rs values.RunState, args values.Args) values.RunState {
	return p.dismissSlack(rs, args, true)
}

func (p *Prototype) stepSlackMessageDismiss(rs values.RunState, args values.Args) values.RunState {
	return p.dismissSlack(rs, args, false)
}

func (p *Prototype) dismissSlack(rs values.RunState, args values.Args, thread bool) values.RunState {
	ref, err := resolveRefArgs(rs, args, "ref")
	if err != nil {
		return rs.Fail(err)
	}
	actor := records.DefaultActor
	if id := strings.TrimSpace(ownerOrAgent(rs, args)); id != "" {
		actor.Kind, actor.ID, actor.Label = "agent", id, "mtm"
	}
	target := (data.Record{Kind: ref.Kind, ID: ref.ID}).Ref()
	var record *data.Record
	if thread {
		record, _, err = p.store.DismissSlackThread(target, actor)
	} else {
		record, _, err = p.store.DismissSlackMessage(target, actor)
	}
	if err != nil {
		return rs.Fail(err)
	}
	return p.finishSlackStep(rs, values.Map{"ref": record.Ref()})
}

func (p *Prototype) stepSlackThreadPromote(rs values.RunState, args values.Args) values.RunState {
	ref, err := resolveRefArgs(rs, args, "ref")
	if err != nil {
		return rs.Fail(err)
	}
	actor := records.DefaultActor
	if id := strings.TrimSpace(ownerOrAgent(rs, args)); id != "" {
		actor.Kind, actor.ID, actor.Label = "agent", id, "mtm"
	}
	target := (data.Record{Kind: ref.Kind, ID: ref.ID}).Ref()
	result, err := p.store.PromoteSlackThread(target, args.Bool("createTask", false), args.String("taskType", ""), actor)
	if err != nil {
		return rs.Fail(err)
	}
	return p.finishSlackStep(rs, values.Map{"ref": result.Thread.Ref(), "outcome": result.Outcome})
}

func (p *Prototype) stepSlackIngest(rs values.RunState, args values.Args) values.RunState {
	messages, err := slackIngestMessages(args)
	if err != nil {
		return rs.Fail(err)
	}
	for i, input := range messages {
		if err := input.Validate(); err != nil {
			return rs.Fail(fmt.Errorf("slack.ingest message %d: %w", i+1, err))
		}
	}
	actor := records.DefaultActor
	if id := strings.TrimSpace(ownerOrAgent(rs, args)); id != "" {
		actor.Kind, actor.ID, actor.Label = "agent", id, "mtm"
	}
	items := make([]values.Map, 0, len(messages))
	skipped := 0
	for i, input := range messages {
		result, err := p.store.IngestSlackMessage(input, actor)
		if err != nil {
			return rs.Fail(fmt.Errorf("slack.ingest message %d after processing %d: %w", i+1, i, err))
		}
		item := values.Map{"outcome": result.Outcome, "skipped": result.Outcome.Skipped}
		if result.Outcome.Skipped {
			skipped++
			item["matchedRule"] = result.Outcome.MatchedRule
		}
		if result.Message != nil {
			item["ref"] = result.Message.Ref()
		}
		items = append(items, item)
	}
	return p.finishSlackStep(rs, values.Map{"items": items, "ingested": len(items) - skipped, "skipped": skipped})
}

func slackIngestMessages(args values.Args) ([]data.SlackMessageInput, error) {
	var messages []data.SlackMessageInput
	for _, key := range []string{"message", "messages"} {
		input, supplied := args[key]
		if !supplied {
			continue
		}
		raw, err := json.Marshal(input)
		if err != nil {
			return nil, fmt.Errorf("slack.ingest %s: %w", key, err)
		}
		switch {
		case bytes.HasPrefix(raw, []byte("{")):
			var message data.SlackMessageInput
			if err := json.Unmarshal(raw, &message); err != nil {
				return nil, fmt.Errorf("slack.ingest %s: %w", key, err)
			}
			messages = append(messages, message)
		case bytes.HasPrefix(raw, []byte("[")):
			var batch []data.SlackMessageInput
			if err := json.Unmarshal(raw, &batch); err != nil {
				return nil, fmt.Errorf("slack.ingest %s: %w", key, err)
			}
			messages = append(messages, batch...)
		default:
			return nil, fmt.Errorf("slack.ingest %s takes a message object or list", key)
		}
	}
	if signals, supplied := args["signals"]; supplied {
		raw, err := json.Marshal(signals)
		if err != nil {
			return nil, fmt.Errorf("slack.ingest signals: %w", err)
		}
		if bytes.HasPrefix(raw, []byte(`"`)) {
			var source string
			if err := json.Unmarshal(raw, &source); err != nil {
				return nil, fmt.Errorf("slack.ingest signals: %w", err)
			}
			raw = []byte(source)
		}
		fromSignals, err := data.ParseSlackSignals(raw)
		if err != nil {
			return nil, err
		}
		return append(messages, fromSignals...), nil
	}
	if len(messages) == 0 {
		return nil, errors.New("slack.ingest needs a message, messages or signals")
	}
	return messages, nil
}

func (p *Prototype) finishSlackStep(rs values.RunState, output values.Map) values.RunState {
	if syncer, ok := p.reader.(interface{ SyncLocalWrites() }); ok {
		syncer.SyncLocalWrites()
	}
	screen, err := rs.Screen().ReloadTop()
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen.AtRev(p.reader.Rev())).WithValue("", output)
}
