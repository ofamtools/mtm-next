package subsystems

import (
	"fmt"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// stepDecisionSubmit records the owner's answer to a decision an agent asked
// for and mails the pane that asked.
func (p *Prototype) stepDecisionSubmit(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("decision")
	if !ok && args["decision"] == nil && rs.Screen().ActiveRoute().Ref != nil {
		ref, ok = *rs.Screen().ActiveRoute().Ref, true
	}
	if !ok || ref.Kind != data.KindDecision {
		return rs.Fail(fmt.Errorf("decision.submit requires a decision reference"))
	}
	answer, ok := args["answer"].(string)
	if !ok {
		return rs.Fail(fmt.Errorf("decision.submit requires an answer"))
	}
	rec, err := p.reader.Load(ref)
	if err != nil {
		return rs.Fail(err)
	}
	result, err := rec.Patch(values.Map{"answer": answer, "status": "answered", "answeredAt": time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return rs.Fail(err)
	}
	rs = rs.WithValue("", result)
	pane, hasPane := rec.Field("pane").AsRef()
	if !hasPane {
		if linked, found := rec.Related("pane").First(); found {
			pane = linked.Ref()
		}
	}
	if p.messaging != nil && !pane.IsZero() {
		_, err = p.messaging.Send("", pane.ID, "report", "Answered: "+rec.Title()+"\n\n"+answer+"\n\n"+ref.String(), values.Ref{})
		if err != nil {
			rs = rs.WithScreen(rs.Screen().Notify(values.Toast{Tone: "warning", Message: "Answer saved; notification failed: " + err.Error()}))
		}
	}
	return rs
}
