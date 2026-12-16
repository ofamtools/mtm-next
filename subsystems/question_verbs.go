package subsystems

import (
	"cmp"
	"errors"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

// A question is the owner's own: the owner pushes it to an agent
// (question.ask) or saves a finished turn as one (turn.saveAsQuestion). No
// agent guesses which prompts were questions; the daemon answers a pushed
// question with the final response of the turn that carried it.

func (p *Prototype) registerQuestionSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["question.ask"] = p.stepQuestionAsk
	steps["turn.saveAsQuestion"] = p.stepTurnSaveAsQuestion
}

// stepQuestionAsk records an open question and, unless dispatch is false,
// sends it to a pane: the one named, the one picked, the task's live pane or
// a new one. Interactively it asks for the question and the pane it goes to.
func (p *Prototype) stepQuestionAsk(rs values.RunState, args values.Args) values.RunState {
	task, err := p.questionTask(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	pane, err := optionalThreadRef(args, "pane", data.KindPane)
	if err != nil {
		return rs.Fail(err)
	}
	interactive := taskThreadInteractive(rs)
	newPane := args.Bool("newPane", false)
	if _, provided := args["prompt"]; !provided && interactive {
		input := cloneTaskThreadArgs(args)
		if !task.IsZero() {
			input["task"] = task
		}
		input["label"], input["initial"] = "Ask a question", ""
		input["submitVerb"], input["submitField"], input["skipBlank"] = "question.ask", "prompt", true
		return rs.Invoke(values.Command{Verb: "input.open", Args: input})
	}
	prompt := strings.TrimSpace(args.String("prompt", ""))
	if prompt == "" {
		return rs.Fail(errors.New("question.ask requires a prompt"))
	}
	dispatch := args.Bool("dispatch", interactive || !pane.IsZero() || !task.IsZero() || newPane)
	defaults, err := p.questionDefaults(task, args)
	if err != nil {
		return rs.Fail(err)
	}
	if dispatch && pane.IsZero() && !newPane {
		if interactive {
			return p.pickThreadDispatchPane(rs, args, task, defaults, "question.ask", "Ask which agent?")
		}
		if task.IsZero() {
			return rs.Fail(errors.New("question.ask needs a pane, task or newPane to send the question to; pass dispatch=false to only record it"))
		}
		if live, err := p.taskLivePanes(task); err != nil {
			return rs.Fail(err)
		} else if len(live) > 0 {
			pane = live[0].Ref()
		}
	}
	if !pane.IsZero() && !p.threadPaneLive(pane.ID) {
		return rs.Fail(errors.New("pane " + pane.String() + " is no longer live"))
	}
	question, err := p.createOwnerQuestion(rs, args, task, pane, prompt)
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"question": question, "dispatched": dispatch}
	if !dispatch {
		return p.questionAsked(rs, out, "Saved question", question)
	}
	rs = p.dispatchQuestion(rs, args, question, task, pane, defaults, prompt)
	if rs.Err() != nil {
		return rs
	}
	prev, _ := rs.Value("$prev")
	delivered, _ := prev.(values.Map)
	if sent, ok := values.Args(delivered).Ref("pane"); ok && sent != pane {
		if question, err = p.records.PatchWithOptions(records.PatchSpec{Ref: question.Ref(), Fields: values.Map{"pane": sent}, ActorID: callActorID(rs, args)}); err != nil {
			return rs.Fail(err)
		}
		out["question"] = question
	}
	for key, value := range delivered {
		if _, set := out[key]; !set {
			out[key] = value
		}
	}
	return p.questionAsked(rs, out, "", question)
}

// questionTask is the task a question belongs to: the one named, else the
// subject or page's task, else the caller's, else the pane's.
func (p *Prototype) questionTask(rs values.RunState, args values.Args) (values.Ref, error) {
	task, err := optionalThreadRef(args, "task", data.KindTask)
	if err != nil || !task.IsZero() {
		return task, err
	}
	subject, _ := rs.Value("$subject")
	focused, _ := (values.Args{"subject": subject}).Ref("subject")
	candidates := []values.Ref{focused}
	if route := rs.Screen().ActiveRoute(); route.Ref != nil {
		candidates = append(candidates, *route.Ref)
	}
	for _, ref := range candidates {
		switch ref.Kind {
		case data.KindTask:
			return ref, nil
		case data.KindQuestion, data.KindDecision, data.KindTurn:
			// Asking from a question, decision or turn asks in its task.
			if rec, err := p.reader.Load(ref); err == nil {
				if task, ok := rec.Field("task").AsRef(); ok && task.Kind == data.KindTask {
					return task, nil
				}
			}
		}
	}
	if id := callTaskID(rs, nil); id != "" {
		return values.Ref{Kind: data.KindTask, ID: id}, nil
	}
	if id := p.inheritPaneTask(args.String("pane", ""), ""); id != "" {
		return values.Ref{Kind: data.KindTask, ID: id}, nil
	}
	return values.Ref{}, nil
}

// questionDefaults resolves the directory, harness, model and profile a new
// pane for the question starts with: the task's, overridden by the args.
func (p *Prototype) questionDefaults(task values.Ref, args values.Args) (data.TaskDefaults, error) {
	profile, err := optionalThreadRef(args, "agentProfile", data.KindAgentProfile)
	if err != nil {
		return data.TaskDefaults{}, err
	}
	var defaults data.TaskDefaults
	if !task.IsZero() {
		if defaults, err = p.store.ResolveTaskDefaultsWithProfile(task.ID, (data.Record{Kind: profile.Kind, ID: profile.ID}).Ref()); err != nil {
			return data.TaskDefaults{}, err
		}
	} else if !profile.IsZero() {
		defaults.AgentProfile = (data.Record{Kind: profile.Kind, ID: profile.ID}).Ref()
	}
	defaults.DefaultDir = cmp.Or(strings.TrimSpace(args.String("cwd", "")), defaults.DefaultDir)
	defaults.Harness = cmp.Or(strings.TrimSpace(args.String("harness", "")), defaults.Harness, p.resolveDefaultAgentHarness())
	defaults.Model = cmp.Or(strings.TrimSpace(args.String("model", "")), defaults.Model)
	return defaults, nil
}

// createOwnerQuestion stores the open question linked to its task, pane and
// lane, before it is sent, so the turn that carries it can claim it.
func (p *Prototype) createOwnerQuestion(rs values.RunState, args values.Args, task, pane values.Ref, prompt string) (values.Record, error) {
	fields := values.Map{"prompt": prompt, "status": records.PageBadgeOpen}
	if details := strings.TrimSpace(args.String("details", "")); details != "" {
		fields["details"] = details
	}
	if !task.IsZero() {
		fields["task"] = task
	}
	if !pane.IsZero() {
		fields["pane"] = pane
	}
	actor := callActorID(rs, args)
	question, err := p.records.CreateWithOptions(records.CreateSpec{Kind: data.KindQuestion, Fields: fields, ActorID: actor})
	if err != nil {
		return values.Record{}, err
	}
	lane, err := optionalThreadRef(args, "lane", data.KindLane)
	if err != nil {
		return values.Record{}, err
	}
	if !lane.IsZero() {
		if _, err := p.records.RelateEdge(lane, data.RelCreated, question.Ref(), actor); err != nil {
			return values.Record{}, err
		}
	}
	return question, nil
}

// dispatchQuestion sends prompt through the task's thread when the question
// has a task, else straight to the pane, else to a new agent pane. Its value
// names the pane the question went to.
func (p *Prototype) dispatchQuestion(rs values.RunState, args values.Args, question values.Record, task, pane values.Ref, defaults data.TaskDefaults, prompt string) values.RunState {
	if !task.IsZero() {
		return p.deliverTaskThread(rs, args, task, pane, defaults, prompt, false)
	}
	if p.paneCtrl == nil {
		return rs.Fail(errors.New("live daemon runtime not available"))
	}
	if !pane.IsZero() {
		mode, err := resolveThreadDeliveryMode(args)
		if err != nil {
			return rs.Fail(err)
		}
		rs, delivery := p.deliverPanePrompt(rs, args, pane, mode, prompt, shortThreadSummary(prompt), question.Ref().String())
		if rs.Err() != nil {
			return rs
		}
		return rs.WithValue("", values.Map{"pane": pane, "mode": delivery.mode, "queued": delivery.queued()})
	}
	spawnArgs := values.Args{
		"title": shortThreadSummary(prompt), "cwd": defaults.DefaultDir, "harness": defaults.Harness,
		"model": defaults.Model, "prompt": prompt, "by": args["by"], "parentPane": callPaneID(rs, nil),
	}
	if profile := values.Ref(defaults.AgentProfile); !profile.IsZero() {
		spawnArgs["agentProfile"] = profile
	}
	rs = p.stepPaneSpawn(rs, spawnArgs)
	if rs.Err() != nil {
		return rs
	}
	prev, _ := rs.Value("$prev")
	result, _ := prev.(values.Map)
	spawned, _ := result["pane"].(values.Map)
	ref, _ := values.Args(spawned).Ref("ref")
	if ref.IsZero() {
		return rs.Fail(errors.New("pane.spawn did not return a pane reference"))
	}
	return rs.WithValue("", values.Map{"pane": ref, "spawned": true})
}

// questionAsked sets the step's value, with the question as its MCP record
// map, and, interactively, tells the owner.
func (p *Prototype) questionAsked(rs values.RunState, out values.Map, message string, question values.Record) values.RunState {
	out["question"] = mcpRecord(question)
	rs = rs.WithValue("", out)
	if message != "" && taskThreadInteractive(rs) {
		rs = rs.WithScreen(rs.Screen().Notify(values.Toast{Message: message + ": " + question.Title(), Tone: "success"}))
	}
	return rs
}

// stepTurnSaveAsQuestion saves a turn as an answered question of the owner's.
// A turn saved before gives back its question, with the turn's response
// filled in when the question has no answer yet.
func (p *Prototype) stepTurnSaveAsQuestion(rs values.RunState, args values.Args) values.RunState {
	turnRef, err := turnActionRef(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	turn, err := p.reader.Load(turnRef)
	if err != nil {
		return rs.Fail(err)
	}
	actor := callActorID(rs, args)
	answer := strings.TrimSpace(cmp.Or(args.String("answer", ""), turn.Field("response").DisplayText(), turn.Field("summary").DisplayText()))
	coreTurn := (data.Record{Kind: turnRef.Kind, ID: turnRef.ID}).Ref()
	existing, err := p.store.Query(data.Query{Kind: data.KindQuestion, Parent: &coreTurn, ParentField: "turn", IncludeArchived: true, Limit: 1})
	if err != nil {
		return rs.Fail(err)
	}
	if len(existing.Items) > 0 {
		question, err := p.records.Load(values.Ref(existing.Items[0].Ref()))
		if err != nil {
			return rs.Fail(err)
		}
		if strings.TrimSpace(question.Field("answer").DisplayText()) == "" && answer != "" {
			question, err = p.records.PatchWithOptions(records.PatchSpec{Ref: question.Ref(), ActorID: actor, Fields: values.Map{
				"answer": answer, "status": records.PageBadgeAnswered, "answeredAt": time.Now().UTC().Format(data.TimeFormat),
			}})
			if err != nil {
				return rs.Fail(err)
			}
		}
		return p.questionAsked(rs, values.Map{"question": question, "created": false}, "Already saved as Q&A", question)
	}
	prompt := strings.TrimSpace(cmp.Or(args.String("prompt", ""), turn.Field("prompt").DisplayText(), turn.Field("title").DisplayText()))
	if prompt == "" {
		return rs.Fail(errors.New("turn.saveAsQuestion: the turn has no prompt"))
	}
	fields := values.Map{"prompt": prompt, "turn": turnRef, "status": records.PageBadgeOpen}
	if answer != "" {
		fields["answer"], fields["status"] = answer, records.PageBadgeAnswered
		fields["answeredAt"] = cmp.Or(turn.Field("endedAt").DisplayText(), time.Now().UTC().Format(data.TimeFormat))
	}
	for _, field := range []string{"pane", "task"} {
		if ref, ok := turn.Field(field).AsRef(); ok && !ref.IsZero() {
			fields[field] = ref
		}
	}
	task, err := optionalThreadRef(args, "task", data.KindTask)
	if err != nil {
		return rs.Fail(err)
	}
	if !task.IsZero() {
		fields["task"] = task
	}
	question, err := p.records.CreateWithOptions(records.CreateSpec{Kind: data.KindQuestion, Fields: fields, ActorID: actor})
	if err != nil {
		return rs.Fail(err)
	}
	if _, err := p.records.RelateEdge(question.Ref(), data.RelSpawnedBy, turnRef, actor); err != nil {
		return rs.Fail(err)
	}
	if lane, ok := turn.Field("lane").AsRef(); ok && !lane.IsZero() {
		if _, err := p.records.RelateEdge(lane, data.RelCreated, question.Ref(), actor); err != nil {
			return rs.Fail(err)
		}
	}
	return p.questionAsked(rs, values.Map{"question": question, "created": true}, "Saved as Q&A", question)
}

// turnActionRef is the turn named by args, else the subject, else the page's.
func turnActionRef(rs values.RunState, args values.Args) (values.Ref, error) {
	ref, err := optionalThreadRef(args, "turn", data.KindTurn)
	if err != nil || !ref.IsZero() {
		return ref, err
	}
	subject, _ := rs.Value("$subject")
	if picked, _ := (values.Args{"subject": subject}).Ref("subject"); picked.Kind == data.KindTurn {
		return picked, nil
	}
	if route := rs.Screen().ActiveRoute(); route.Ref != nil && route.Ref.Kind == data.KindTurn {
		return *route.Ref, nil
	}
	return values.Ref{}, errors.New("turn.saveAsQuestion requires a turn reference")
}
