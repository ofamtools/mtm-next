package daemon

import (
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// The owner's questions are captured from turns deterministically: a question
// the owner pushed (question.ask) waits open on its pane; the turn whose
// prompt carries it claims it when the turn begins, and the turn's final
// response becomes its answer when the turn ends. No agent decides what was
// a question.

// paneQuestions lists the questions asked in paneRef, newest first.
func (s *Server) paneQuestions(paneRef core.Ref) []data.Record {
	res, err := s.cfg.Store.Query(data.Query{Kind: data.KindQuestion, Parent: &paneRef, ParentField: "pane", SortField: "createdAt", SortDesc: true})
	if err != nil {
		return nil
	}
	return res.Items
}

// questionAwaitsTurn reports whether q is an open question no turn has
// claimed whose prompt is the turn's prompt or part of it.
func questionAwaitsTurn(q data.Record, turnPrompt string) bool {
	if q.Text("status") != "open" || q.IsArchived() {
		return false
	}
	if turn, ok := q.RefField("turn"); ok && turn.ID != "" {
		return false
	}
	asked := strings.TrimSpace(q.Text("prompt"))
	return asked != "" && (asked == strings.TrimSpace(turnPrompt) || strings.Contains(turnPrompt, asked))
}

// linkPendingQuestionToTurn gives the newest open question waiting on paneRef
// whose prompt the turn carries the turn's reference, and relates the
// question to the turn that answers it. A question sent to a pane that was
// still starting may not name it yet: one of the turn's task with no pane is
// claimed then, and takes the pane too.
func (s *Server) linkPendingQuestionToTurn(paneRef, turnRef core.Ref, task any, prompt string, actor core.Actor) {
	fields := map[string]any{"turn": turnRef}
	candidates := s.paneQuestions(paneRef)
	if taskRef, ok := task.(core.Ref); ok && taskRef.ID != "" {
		res, err := s.cfg.Store.Query(data.Query{Kind: data.KindQuestion, Parent: &taskRef, ParentField: "task", SortField: "createdAt", SortDesc: true})
		if err == nil {
			for _, q := range res.Items {
				if pane, ok := q.RefField("pane"); !ok || pane.ID == "" {
					candidates = append(candidates, q)
				}
			}
		}
	}
	for _, q := range candidates {
		if !questionAwaitsTurn(q, prompt) {
			continue
		}
		if pane, ok := q.RefField("pane"); !ok || pane.ID == "" {
			fields["pane"] = paneRef
		}
		if _, _, err := s.cfg.Store.Patch(data.PatchInput{Ref: q.Ref(), Fields: fields, Summary: "question asked in turn"}, actor); err != nil {
			return
		}
		_, _, _ = s.cfg.Store.Relate(data.RelateInput{From: q.Ref(), Kind: data.RelSpawnedBy, To: turnRef}, actor)
		return
	}
}

// answerLinkedTurnQuestions records resp as the answer of every open
// question the finished turn claimed.
func (s *Server) answerLinkedTurnQuestions(paneRef, turnRef core.Ref, resp string, actor core.Actor) {
	if resp == "" {
		return
	}
	now := s.clock().UTC().Format(time.RFC3339)
	for _, q := range s.paneQuestions(paneRef) {
		turn, _ := q.RefField("turn")
		if turn != turnRef || q.Text("status") != "open" {
			continue
		}
		fields := map[string]any{"answer": resp, "status": "answered", "answeredAt": now}
		_, _, _ = s.cfg.Store.Patch(data.PatchInput{Ref: q.Ref(), Fields: fields, Summary: "answer question from turn"}, actor)
	}
}
