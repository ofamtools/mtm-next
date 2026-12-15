package data

import (
	"cmp"
	"strings"
)

// ConversationTurn is one prompt and its reply.
type ConversationTurn struct {
	Prompt, Response string
}

// ConversationSeed is what an agent that was not there needs to carry a
// conversation on: what it is about, what was said, oldest first, and the
// context linked to it.
type ConversationSeed struct {
	Title   string
	Summary string
	Turns   []ConversationTurn
	Context []string // compact Markdown, one entry per record
}

const maxSeedText = 6000 // runes kept of one prompt or response

// Prompt writes the seed followed by the owner's new message.
func (s ConversationSeed) Prompt(message string) string {
	var b strings.Builder
	b.WriteString("You are continuing an earlier conversation: " + cmp.Or(strings.TrimSpace(s.Title), "untitled") + "\n")
	if summary := strings.TrimSpace(s.Summary); summary != "" {
		b.WriteString("\n## Where It Stands\n" + summary + "\n")
	}
	if len(s.Context) > 0 {
		b.WriteString("\n## Context\n")
		for _, entry := range s.Context {
			b.WriteString(strings.TrimSpace(entry) + "\n")
		}
	}
	if len(s.Turns) > 0 {
		b.WriteString("\n## Conversation So Far\n")
		for _, turn := range s.Turns {
			if prompt := seedText(turn.Prompt); prompt != "" {
				b.WriteString("\n### Owner\n" + prompt + "\n")
			}
			if response := seedText(turn.Response); response != "" {
				b.WriteString("\n### Agent\n" + response + "\n")
			}
		}
	}
	b.WriteString("\n## New Message From The Owner\n" + strings.TrimSpace(message) + "\n")
	return b.String()
}

func seedText(text string) string {
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > maxSeedText {
		return string(runes[:maxSeedText-1]) + "…"
	}
	return text
}
