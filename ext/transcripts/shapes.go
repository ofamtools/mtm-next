package transcripts

import (
	"encoding/json"
	"strings"
	"time"
)

// line holds the fields of every supported shape.
type line struct {
	Type      string          `json:"type"`
	Timestamp time.Time       `json:"timestamp"`
	CreatedAt time.Time       `json:"created_at"`
	IsMeta    bool            `json:"isMeta"`
	Sidechain bool            `json:"isSidechain"`
	Message   *message        `json:"message"`    // Claude, OMP
	Attached  *attachment     `json:"attachment"` // Claude
	Payload   *payload        `json:"payload"`    // Codex
	Content   json.RawMessage `json:"content"`    // Antigravity
	Thinking  string          `json:"thinking"`
	ToolCalls []call          `json:"tool_calls"`
}

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type attachment struct {
	Type   string          `json:"type"`
	Prompt json.RawMessage `json:"prompt"`
}

type payload struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
	Summary   []block         `json:"summary"`
}

type call struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Arguments json.RawMessage `json:"arguments"`
}

// parseLine reads one log line. A line of another shape, or that records
// nothing the agent was sent, thought, called or wrote, has no entries.
func parseLine(raw []byte) []Entry {
	var l line
	if len(raw) == 0 || json.Unmarshal(raw, &l) != nil || l.Sidechain || l.IsMeta {
		return nil
	}
	at := l.Timestamp
	if at.IsZero() {
		at = l.CreatedAt
	}
	if at.IsZero() {
		return nil
	}
	var out []Entry
	add := func(kind, tool, text string) {
		if text = clip(strings.TrimSpace(text)); text != "" || tool != "" {
			out = append(out, Entry{At: at, Kind: kind, Tool: tool, Text: text})
		}
	}
	switch {
	case l.Payload != nil:
		if l.Type == "response_item" {
			l.Payload.entries(add)
		}
	case l.Attached != nil:
		if l.Attached.Type == "queued_command" {
			addPrompt(add, plainText(l.Attached.Prompt))
		}
	case l.Type == "USER_INPUT":
		text := plainText(l.Content)
		if _, rest, ok := strings.Cut(text, "<USER_REQUEST>"); ok {
			text, _, _ = strings.Cut(rest, "</USER_REQUEST>")
		}
		add(Prompt, "", text)
	case l.Type == "PLANNER_RESPONSE":
		add(Reasoning, "", l.Thinking)
		add(Message, "", plainText(l.Content))
		for _, c := range l.ToolCalls {
			add(Tool, c.Name, argumentText(c.Args))
		}
	case l.Message != nil && (l.Type == "user" || l.Type == "assistant" || l.Type == "message"):
		l.Message.entries(add)
	}
	return out
}

func (m message) entries(add func(kind, tool, text string)) {
	if m.Role == "user" {
		addPrompt(add, plainText(m.Content))
		return
	}
	if m.Role != "assistant" {
		return
	}
	blocks, ok := contentBlocks(m.Content)
	if !ok {
		add(Message, "", plainText(m.Content))
		return
	}
	for _, b := range blocks {
		switch b.Type {
		case "thinking":
			add(Reasoning, "", b.Thinking)
		case "text":
			add(Message, "", b.Text)
		case "tool_use":
			add(Tool, b.Name, argumentText(b.Input))
		case "toolCall":
			add(Tool, b.Name, argumentText(b.Arguments))
		}
	}
}

func (p payload) entries(add func(kind, tool, text string)) {
	switch p.Type {
	case "reasoning":
		for _, part := range p.Summary {
			add(Reasoning, "", part.Text)
		}
	case "function_call":
		add(Tool, p.Name, argumentText(p.Arguments))
	case "custom_tool_call":
		add(Tool, p.Name, argumentText(p.Input))
	case "message":
		switch p.Role {
		case "user":
			addPrompt(add, plainText(p.Content))
		case "assistant":
			add(Message, "", plainText(p.Content))
		}
	}
}

// addPrompt leaves out what a harness sends in the user's name: instruction
// files and tagged environment blocks.
func addPrompt(add func(kind, tool, text string), text string) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "<") || strings.HasPrefix(text, "# AGENTS.md instructions") {
		return
	}
	add(Prompt, "", text)
}

func contentBlocks(raw json.RawMessage) ([]block, bool) {
	var blocks []block
	return blocks, json.Unmarshal(raw, &blocks) == nil
}

// plainText joins the text of a string or of a list of text blocks.
func plainText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	blocks, _ := contentBlocks(raw)
	var parts []string
	for _, b := range blocks {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// argumentNames are the arguments that say most about a call, best first.
var argumentNames = []string{"description", "command", "cmd", "CommandLine", "AbsolutePath", "file_path", "path", "Path", "query", "pattern", "prompt", "url"}

// argumentText is the telling argument of a call, or all of them as written.
func argumentText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text) // Codex sends the arguments as JSON in a string.
	} else {
		text = string(raw)
	}
	var fields map[string]any
	if json.Unmarshal(raw, &fields) == nil {
		for _, name := range argumentNames {
			if value, ok := fields[name].(string); ok && strings.TrimSpace(value) != "" {
				return value
			}
		}
	}
	return text
}

func clip(text string) string {
	if len(text) <= maxText {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxText {
		return text
	}
	return string(runes[:maxText-1]) + "…"
}
