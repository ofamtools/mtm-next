package pageview

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// Names used by question cards on ui.page trees.
const (
	QuestionsSlug  = "questions"
	ScopeQuestion  = "question"
	AnswerCommand  = "ui.answer"
	BadgeOpen      = "open"
	BadgeAnswered  = "answered"
	PropAnswer     = "answer"
	PropAnsweredAt = "answeredAt"
	PropAnsweredBy = "answeredBy"
)

// Choice is one option of a pick-one question.
type Choice struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
}

// AskForm is the form of a question.
type AskForm struct {
	Fields      []core.ParamSpec `json:"fields"`
	SubmitLabel string           `json:"submitLabel,omitempty"`
}

// AskQuestion describes one question card (single or inside a batch).
type AskQuestion struct {
	ID      string       `json:"id,omitempty"`
	Title   string       `json:"title,omitempty"`
	Details string       `json:"details,omitempty"`
	Form    *AskForm     `json:"form,omitempty"`
	Choices []Choice     `json:"choices,omitempty"`
	Card    *ui.ViewNode `json:"card,omitempty"`
}

// QuestionState is the state of one question card on a page.
type QuestionState struct {
	CardID     string         `json:"cardId"`
	Title      string         `json:"title"`
	Answered   bool           `json:"answered"`
	Answer     map[string]any `json:"answer,omitempty"`
	AnsweredAt string         `json:"answeredAt,omitempty"`
}

// BuiltQuestion is a constructed question card paired with metadata needed for
// synchronized KindQuestion records.
type BuiltQuestion struct {
	Card    ui.ViewNode
	Prompt  string
	Details string
	Choices []Choice
}

// BuildQuestionCard builds one unread question card ViewNode from q.
func BuildQuestionCard(q AskQuestion) (ui.ViewNode, error) {
	var card ui.ViewNode
	if q.Card != nil {
		card = *q.Card
		if card.Kind != ui.KindCard {
			return card, fmt.Errorf("card must have kind %q, not %q", ui.KindCard, card.Kind)
		}
	} else {
		if strings.TrimSpace(q.Title) == "" {
			return card, errors.New("title is required: the question")
		}
		var form AskForm
		switch {
		case q.Form != nil && len(q.Form.Fields) > 0:
			form = *q.Form
		case len(q.Choices) > 0:
			field := core.ParamSpec{Name: "choice", Type: core.ParamString, Required: true}
			var help []string
			for _, c := range q.Choices {
				if c.ID == "" {
					return card, errors.New("every choice needs an id")
				}
				field.Enum = append(field.Enum, c.ID)
				if text := strings.TrimSpace(c.Label + " " + c.Description); text != "" {
					help = append(help, c.ID+": "+text)
				}
			}
			field.Description = strings.Join(help, "; ")
			form.Fields = []core.ParamSpec{field, {Name: "notes", Type: core.ParamString, Description: "anything to add"}}
		default:
			return card, errors.New("a question needs a form with fields, choices, or a card")
		}
		if form.SubmitLabel == "" {
			form.SubmitLabel = "Answer"
		}
		card = ui.ViewNode{Kind: ui.KindCard, Title: q.Title, Children: []ui.ViewNode{{
			Kind: ui.KindForm, Scope: "form", Focusable: true,
			Props: map[string]any{"fields": form.Fields, "values": map[string]any{}, "submitLabel": form.SubmitLabel, "onSubmit": AnswerCommand},
		}}}
		if q.Details != "" {
			card.Props = map[string]any{"summary": q.Details}
		}
	}
	if q.ID != "" {
		card.ID = q.ID
	}
	if card.ID == "" {
		card.ID = "q-" + fmt.Sprintf("%x", time.Now().UnixNano())
	}
	card.Scope, card.Focusable, card.Unread, card.Border = ScopeQuestion, true, true, true
	if card.Facts == nil {
		card.Facts = map[string]any{}
	}
	card.Facts["answered"] = false
	if !slices.ContainsFunc(card.Badges, func(b ui.Badge) bool { return b.Text == BadgeOpen }) {
		card.Badges = append(card.Badges, ui.Badge{Text: BadgeOpen, Tone: "warning"})
	}
	for i := range card.Children {
		if form := &card.Children[i]; form.Kind == ui.KindForm && form.ID == "" {
			form.ID = card.ID + ".form"
			break
		}
	}
	return card, nil
}

// BuildQuestionBatch builds either a single question card (when batch is empty)
// or a validated batch of question cards with batch metadata attached.
func BuildQuestionBatch(single AskQuestion, batch []AskQuestion) ([]BuiltQuestion, string, error) {
	if len(batch) == 0 {
		card, err := BuildQuestionCard(single)
		if err != nil {
			return nil, "", err
		}
		return []BuiltQuestion{{
			Card:    card,
			Prompt:  QuestionPrompt(card, single.Title),
			Details: QuestionDetails(card, single.Details),
			Choices: single.Choices,
		}}, "", nil
	}
	if single.Form != nil || len(single.Choices) > 0 || single.Card != nil {
		return nil, "", errors.New("cannot specify both questions and form, choices, or card")
	}
	batchID := single.ID
	if batchID == "" {
		batchID = "batch-" + fmt.Sprintf("%x", time.Now().UnixNano())
	}
	seen := map[string]bool{}
	items := make([]BuiltQuestion, 0, len(batch))
	for i, q := range batch {
		if q.ID == "" && (q.Card == nil || q.Card.ID == "") {
			q.ID = fmt.Sprintf("%s-q%d", batchID, i+1)
		}
		card, err := BuildQuestionCard(q)
		if err != nil {
			return nil, "", fmt.Errorf("questions[%d]: %w", i, err)
		}
		if seen[card.ID] {
			return nil, "", fmt.Errorf("questions[%d]: duplicate card id %q", i, card.ID)
		}
		seen[card.ID] = true
		if card.Props == nil {
			card.Props = map[string]any{}
		}
		card.Props["batchId"] = batchID
		card.Props["batchIndex"] = i
		card.Props["batchTotal"] = len(batch)
		if single.Title != "" {
			card.Props["batchTitle"] = single.Title
		}
		if single.Details != "" {
			if _, has := card.Props["batchDetails"]; !has {
				card.Props["batchDetails"] = single.Details
			}
		}
		card.Facts["batchId"] = batchID
		card.Facts["batchIndex"] = i
		card.Facts["batchTotal"] = len(batch)
		items = append(items, BuiltQuestion{
			Card:    card,
			Prompt:  QuestionPrompt(card, q.Title),
			Details: QuestionDetails(card, q.Details),
			Choices: q.Choices,
		})
	}
	return items, batchID, nil
}

// QuestionPrompt returns the display prompt for a question card.
func QuestionPrompt(card ui.ViewNode, fallback string) string {
	if s := strings.TrimSpace(card.Title); s != "" {
		return s
	}
	if s := strings.TrimSpace(fallback); s != "" {
		return s
	}
	return card.ID
}

// QuestionDetails returns the details text for a question card.
func QuestionDetails(card ui.ViewNode, fallback string) string {
	if s := strings.TrimSpace(fallback); s != "" {
		return s
	}
	if card.Props != nil {
		if s, ok := card.Props["summary"].(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// ExtractQuestions lists the question cards of a page in page order.
func ExtractQuestions(page data.Record) []QuestionState {
	root, err := Root(page)
	if err != nil {
		return nil
	}
	var out []QuestionState
	Walk(&root, func(n *ui.ViewNode) {
		if n.Kind != ui.KindCard || n.Scope != ScopeQuestion {
			return
		}
		q := QuestionState{CardID: n.ID, Title: n.Title}
		q.Answered, _ = n.Facts["answered"].(bool)
		q.Answer, _ = n.Props[PropAnswer].(map[string]any)
		q.AnsweredAt, _ = n.Props[PropAnsweredAt].(string)
		out = append(out, q)
	})
	return out
}
