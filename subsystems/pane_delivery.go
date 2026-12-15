package subsystems

import (
	"context"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/messaging"
	"ofam.dev/mtm-next/subsystems/values"
)

// paneDelivery says how a prompt reached a live pane.
type paneDelivery struct {
	mode        string // send, queue or interrupt
	busyReason  string // why the pane was busy, when it was
	interrupted bool
	notified    bool
	message     values.Map // the queued message
}

func (d paneDelivery) queued() bool { return d.mode == "queue" }

// deliverPanePrompt sends prompt to a live pane. Without a mode, a busy pane
// gets it as mail it reads when idle; subject and thread label that mail.
func (p *Prototype) deliverPanePrompt(rs values.RunState, args values.Args, pane values.Ref, mode, prompt, subject, thread string) (values.RunState, paneDelivery) {
	reason, busy := p.paneBusyReason(pane.ID)
	out := paneDelivery{mode: mode, busyReason: reason}
	if mode == "" {
		out.mode = "send"
		if busy {
			out.mode = "queue"
		}
	}
	if out.queued() {
		mail, err := p.messaging.SendSpec(messaging.MessageSpec{
			FromPane: callPaneID(rs, args), ToPane: pane.ID, Kind: data.MsgKindRequest,
			Subject: subject, Body: prompt, Thread: thread,
		})
		if err != nil {
			return rs.Fail(err), out
		}
		out.notified, _ = p.notifyMail(mail)
		out.message = mcpRecord(mail)
		return rs, out
	}
	if out.mode == "interrupt" && busy {
		if _, err := p.paneCtrl.SendPane(context.Background(), pane.ID, "\x03", false); err != nil {
			return rs.Fail(err), out
		}
		out.interrupted = true
	}
	return p.stepPaneSend(rs, values.Args{"pane": pane, "text": prompt, "enter": true}), out
}
