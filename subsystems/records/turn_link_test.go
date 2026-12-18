package records

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestDeliverablesLinkToTurnViaSpawnedBy(t *testing.T) {
	t.Parallel()

	e := testEngine(t)
	g := seed(t, e)
	turn := create(t, e, data.KindTurn, values.Map{
		"title":      "Deliverable turn",
		"pane":       g.pane.Ref(),
		"turnStatus": "running",
	})

	docOut, err := e.createDocument(CreateDocumentSpec{
		Title: "Design Doc",
		Body:  "# Design",
		Pane:  g.pane.Ref().ID,
		Task:  g.task.Ref().ID,
		Turn:  turn.Ref().ID,
	})
	if err != nil {
		t.Fatalf("createDocument: %v", err)
	}
	docRec := docOut["document"].(*data.Record)

	ctxOut, err := e.addContext(AddContextSpec{
		Title:       "PR Link",
		Value:       "https://github.com/ofam/mtm/pull/99",
		ContextKind: "pr",
		Pane:        g.pane.Ref().ID,
		Task:        g.task.Ref().ID,
		Turn:        turn.Ref().String(),
	})
	if err != nil {
		t.Fatalf("addContext: %v", err)
	}
	ctxRec := ctxOut["context"].(*data.Record)

	pageRes, err := e.CreatePage(CreatePageSpec{
		Title:    "Interactive Summary",
		Markdown: "# Summary",
		Pane:     g.pane.Ref().ID,
		Task:     g.task.Ref().ID,
		Turn:     turn.Ref().ID,
	})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}

	_, err = e.Ask(AskSpec{
		Pane: g.pane.Ref().ID,
		Task: g.task.Ref().ID,
		Turn: turn.Ref().ID,
		Items: []AskCard{{
			Card:   PageNode{ID: "q-turn-1", Kind: "card", Title: "Approve rollout?"},
			Prompt: "Approve rollout?",
		}},
	})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	qaRes, err := e.LogQA(LogQASpec{
		Prompt: "Where are deliverables linked?",
		Answer: "Via spawnedBy edges on the active turn.",
		Pane:   g.pane.Ref().ID,
		Task:   g.task.Ref().ID,
		Turn:   turn.Ref().ID,
	})
	if err != nil {
		t.Fatalf("LogQA: %v", err)
	}

	linked, err := e.Related(turn.Ref(), data.RelSpawnedBy)
	if err != nil {
		t.Fatalf("Related(spawnedBy): %v", err)
	}

	var linkedRefs []values.Ref
	var hasDecision bool
	for _, rec := range linked {
		linkedRefs = append(linkedRefs, rec.Ref())
		if rec.Kind() == data.KindDecision {
			hasDecision = true
		}
	}

	for _, want := range []values.Ref{
		{Kind: data.KindDocument, ID: docRec.ID},
		{Kind: data.KindContext, ID: ctxRec.ID},
		pageRes.Ref,
		qaRes.Question.Ref(),
	} {
		if !slices.Contains(linkedRefs, want) {
			t.Errorf("expected %s linked to %s via spawnedBy; got %v", want, turn.Ref(), linkedRefs)
		}
	}
	if !hasDecision {
		t.Errorf("expected a decision record linked to %s via spawnedBy; got %v", turn.Ref(), linkedRefs)
	}
}
