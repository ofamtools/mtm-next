package subsystems

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// isApprovalKind reports whether records of kind wait on the owner in the
// Approvals & Decisions queue: decisions and signals. A question is the
// owner's own Q&A and never one of them.
func isApprovalKind(kind string) bool {
	return kind == data.KindDecision || kind == data.KindSignal
}

func (p *Prototype) resolveApprovalTarget(rs values.RunState, args values.Args) (values.Record, error) {
	for _, key := range []string{"record", "decision"} {
		if ref, ok := args.Ref(key); ok && !ref.IsZero() && isApprovalKind(ref.Kind) {
			return p.reader.Load(ref)
		}
	}
	if subject, ok := rs.Value("$subject"); ok {
		if rec, isRec := subject.(values.Record); isRec && isApprovalKind(rec.Kind()) {
			return p.reader.Load(rec.Ref())
		}
		if ref, ok := (values.Args{"record": subject}).Ref("record"); ok && isApprovalKind(ref.Kind) {
			return p.reader.Load(ref)
		}
	}
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if region.Follows() != "" {
		if rec, ok := page.FollowedRecord(region); ok {
			return p.reader.Load(rec.Ref())
		}
	}
	if rec, ok := region.Selected(); ok {
		return p.reader.Load(rec.Ref())
	}
	return values.Record{}, fmt.Errorf("approval action requires a selected approval, decision, or signal")
}

func (p *Prototype) notifyApprovalPane(rs values.RunState, rec values.Record, summary string) values.RunState {
	pane, hasPane := rec.Field("pane").AsRef()
	if !hasPane {
		if linked, found := rec.Related("pane").First(); found {
			pane = linked.Ref()
		}
	}
	if p.messaging == nil || pane.IsZero() {
		return rs
	}
	body := summary + "\n\n" + rec.Ref().String()
	if _, err := p.messaging.Send("", pane.ID, "report", body, values.Ref{}); err != nil {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{
			Tone:    "warning",
			Message: "Decision saved; pane notification failed: " + err.Error(),
		}))
	}
	return rs
}

func (p *Prototype) stepApprovalAllowOnce(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolveApprovalTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	patch := values.Map{"verdict": "allowed"}
	if rec.Kind() == "signal" {
		patch["triageState"] = "done"
		patch["handledAt"] = now
	} else {
		patch["answer"] = "allow_once"
		patch["status"] = "answered"
		patch["answeredAt"] = now
	}
	res, err := rec.Patch(patch)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", res)
	rs = p.notifyApprovalPane(rs, rec, "Allowed once: "+rec.HumanTitle())
	return rs.WithScreen(rs.Screen().Notify(values.Toast{
		Tone:    "success",
		Message: "Allowed once: " + rec.HumanTitle(),
	}))
}

func (p *Prototype) stepApprovalAllowAlways(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolveApprovalTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	rule := strings.TrimSpace(rec.Field("alwaysRule").DisplayText())
	if rule == "" {
		rule = strings.TrimSpace(rec.Field("tool").DisplayText())
	}
	patch := values.Map{"verdict": "allowed_always"}
	if rec.Kind() == "signal" {
		patch["triageState"] = "done"
		patch["handledAt"] = now
	} else {
		patch["answer"] = "allow_always"
		patch["status"] = "answered"
		patch["answeredAt"] = now
	}
	res, err := rec.Patch(patch)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", res)
	msg := "Allowed always: " + rec.HumanTitle()
	if rule != "" {
		msg = "Allowed always (" + rule + "): " + rec.HumanTitle()
	}
	rs = p.notifyApprovalPane(rs, rec, msg)
	return rs.WithScreen(rs.Screen().Notify(values.Toast{
		Tone:    "success",
		Message: msg,
	}))
}

func (p *Prototype) stepApprovalDeny(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolveApprovalTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	patch := values.Map{"verdict": "denied"}
	if rec.Kind() == "signal" {
		patch["triageState"] = "noise"
		patch["handledAt"] = now
	} else {
		patch["answer"] = "deny"
		patch["status"] = "dismissed"
		patch["answeredAt"] = now
	}
	res, err := rec.Patch(patch)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", res)
	rs = p.notifyApprovalPane(rs, rec, "Denied: "+rec.HumanTitle())
	return rs.WithScreen(rs.Screen().Notify(values.Toast{
		Tone:    "warning",
		Message: "Denied: " + rec.HumanTitle(),
	}))
}

func (p *Prototype) stepApprovalSubmitFeedback(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolveApprovalTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	feedback := strings.TrimSpace(args.String("feedback", ""))
	if feedback == "" {
		return rs.Fail(fmt.Errorf("approval.submitFeedback requires non-empty feedback"))
	}
	now := time.Now().UTC().Format(time.RFC3339)
	patch := values.Map{"verdict": "feedback", "feedback": feedback}
	if rec.Kind() == "signal" {
		patch["triageState"] = "actionable"
		patch["handledAt"] = now
	} else {
		patch["answer"] = feedback
		patch["status"] = "answered"
		patch["answeredAt"] = now
	}
	res, err := rec.Patch(patch)
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", res)
	rs = p.notifyApprovalPane(rs, rec, "Feedback on "+rec.HumanTitle()+":\n\n"+feedback)
	return rs.WithScreen(rs.Screen().Notify(values.Toast{
		Tone:    "info",
		Message: "Feedback recorded: " + rec.HumanTitle(),
	}))
}

func (p *Prototype) stepApprovalChooseOption(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolveApprovalTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	index := args.Int("index", -1)
	choices := values.ParseApprovalChoices(rec.Field("choices").Value)
	if index < 0 || index >= len(choices) {
		return rs.WithScreen(rs.Screen().Notify(values.Toast{
			Tone:    "info",
			Message: "No choice at that number for this item",
		}))
	}
	choice := choices[index]
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := rec.Patch(values.Map{
		"answer":     choice.ID,
		"verdict":    "chosen",
		"status":     "answered",
		"answeredAt": now,
	})
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", res)
	rs = p.notifyApprovalPane(rs, rec, "Answered: "+rec.HumanTitle()+"\n\n"+choice.Label)
	return rs.WithScreen(rs.Screen().Notify(values.Toast{
		Tone:    "success",
		Message: fmt.Sprintf("Selected %d: %s", index+1, choice.Label),
	}))
}

func (p *Prototype) stepApprovalJumpPane(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolveApprovalTarget(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if pane, ok := rec.Field("pane").AsRef(); ok && !pane.IsZero() {
		return rs.Invoke(values.Command{Verb: "route.open", Args: values.Args{"ref": pane, "view": "terminal"}})
	}
	if linked, found := rec.Related("pane").First(); found {
		return rs.Invoke(values.Command{Verb: "route.open", Args: values.Args{"ref": linked.Ref(), "view": "terminal"}})
	}
	if task, ok := rec.Field("task").AsRef(); ok && !task.IsZero() {
		return rs.Invoke(values.Command{Verb: "route.open", Args: values.Args{"ref": task}})
	}
	return rs.WithScreen(rs.Screen().Notify(values.Toast{
		Tone:    "info",
		Message: "No originating pane or task linked to this item",
	}))
}
