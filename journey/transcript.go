package journey

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// Transcript shapes the reader knows, one per harness family.
const (
	ShapeClaude      = "claude"
	ShapeCodex       = "codex"
	ShapeAntigravity = "antigravity"
	ShapeOMP         = "omp"
)

// ShapeOf names the transcript shape of a harness id, or "" when its
// transcripts are not read (Gemini, plain shells).
func ShapeOf(harness string) string {
	h := strings.ToLower(strings.TrimSpace(harness))
	switch {
	case strings.HasPrefix(h, "claude"):
		return ShapeClaude
	case strings.HasPrefix(h, "codex"):
		return ShapeCodex
	case h == "antigravity" || h == "agy" || strings.HasPrefix(h, "antigravity-"):
		return ShapeAntigravity
	case h == "omp" || h == "opencode" || strings.HasPrefix(h, "omp-") || strings.HasPrefix(h, "opencode-"):
		return ShapeOMP
	}
	return ""
}

// Turn is one thing the user said, cleaned.
type Turn struct {
	at    time.Time
	text  string
	order int
}

// At is when the user said it; zero when the transcript has no time.
func (t Turn) At() time.Time { return t.at }

// Text is the cleaned words.
func (t Turn) Text() string { return t.text }

// Order is the turn's position among the session's user turns.
func (t Turn) Order() int { return t.order }

// Session is one transcript's user turns, in file order.
type Session struct {
	shape string
	cwd   string
	turns []Turn
}

// Shape is the transcript shape the session was read as.
func (s Session) Shape() string { return s.shape }

// Cwd is the working folder the transcript names, if it names one.
func (s Session) Cwd() string { return s.cwd }

// Turns is a copy of the user turns, in order.
func (s Session) Turns() []Turn { return append([]Turn(nil), s.turns...) }

// Read reads a transcript of the given shape (see ShapeOf). Lines of any
// length are read; a line that is not JSON is skipped, so a half-written
// last line is normal.
func Read(r io.Reader, shape string, signals *Signals) (Session, error) {
	if signals == nil {
		signals = DefaultSignals()
	}
	rd := lineReader{signals: signals, s: Session{shape: shape}}
	var each func([]byte)
	switch shape {
	case ShapeClaude:
		each = rd.claudeLine
	case ShapeCodex:
		each = rd.codexLine
	case ShapeAntigravity:
		each = rd.antigravityLine
	case ShapeOMP:
		each = rd.ompLine
	default:
		return Session{}, errors.New("journey: unknown transcript shape " + shape)
	}
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			each(line)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Session{}, err
		}
	}
	if shape == ShapeCodex && len(rd.evTurns) == 0 {
		rd.evTurns = rd.respTurns
	}
	if shape == ShapeCodex {
		for _, t := range rd.evTurns {
			rd.add(t.at, t.text)
		}
	}
	return rd.s, nil
}

// lineReader collects turns line by line.
type lineReader struct {
	signals   *Signals
	s         Session
	evTurns   []Turn
	respTurns []Turn
}

func (rd *lineReader) add(at time.Time, cleaned string) {
	rd.s.turns = append(rd.s.turns, Turn{at: at, text: cleaned, order: len(rd.s.turns)})
}

// object decodes a JSON object line; anything else is skipped.
func object(line []byte) (map[string]any, bool) {
	var obj map[string]any
	if err := json.Unmarshal(line, &obj); err != nil || obj == nil {
		return nil, false
	}
	return obj, true
}

func (rd *lineReader) claudeLine(line []byte) {
	if !bytes.Contains(line, []byte(`"type":"user"`)) && !bytes.Contains(line, []byte(`"type": "user"`)) {
		return
	}
	obj, ok := object(line)
	if !ok || obj["type"] != "user" || truthy(obj["isMeta"]) || truthy(obj["isSidechain"]) {
		return
	}
	if cwd, ok := obj["cwd"].(string); ok && rd.s.cwd == "" {
		rd.s.cwd = cwd
	}
	msg, ok := obj["message"].(map[string]any)
	if !ok {
		return
	}
	if role, present := msg["role"]; present && role != nil && role != "user" {
		return
	}
	raw, ok := contentText(msg["content"], "text")
	if !ok {
		return
	}
	if cleaned := rd.signals.Clean(raw); cleaned != "" {
		rd.add(parseTime(obj["timestamp"]), cleaned)
	}
}

func (rd *lineReader) codexLine(line []byte) {
	if !bytes.Contains(line, []byte(`"user_message"`)) && !bytes.Contains(line, []byte(`"user"`)) && !bytes.Contains(line, []byte(`"session_meta"`)) {
		return
	}
	obj, ok := object(line)
	if !ok {
		return
	}
	pl, ok := obj["payload"].(map[string]any)
	if !ok {
		return
	}
	switch obj["type"] {
	case "session_meta":
		if cwd, ok := pl["cwd"].(string); ok && rd.s.cwd == "" {
			rd.s.cwd = cwd
		}
	case "event_msg":
		if pl["type"] != "user_message" {
			return
		}
		if raw, ok := pl["message"].(string); ok {
			if cleaned := rd.signals.Clean(raw); cleaned != "" {
				rd.evTurns = append(rd.evTurns, Turn{at: parseTime(obj["timestamp"]), text: cleaned})
			}
		}
	case "response_item":
		if pl["role"] != "user" {
			return
		}
		raw, ok := contentText(pl["content"], "input_text", "text")
		if !ok {
			return
		}
		if cleaned := rd.signals.Clean(raw); cleaned != "" {
			rd.respTurns = append(rd.respTurns, Turn{at: parseTime(obj["timestamp"]), text: cleaned})
		}
	}
}

func (rd *lineReader) antigravityLine(line []byte) {
	if !bytes.Contains(line, []byte(`"USER_INPUT"`)) && !bytes.Contains(line, []byte(`"role": "user"`)) {
		return
	}
	obj, ok := object(line)
	if !ok {
		return
	}
	if obj["type"] == "USER_INPUT" {
		raw, ok := obj["content"].(string)
		if !ok {
			return
		}
		if cleaned := rd.signals.Clean(rd.signals.unwrapUserRequest(raw)); cleaned != "" {
			rd.add(parseTime(obj["created_at"]), cleaned)
		}
		return
	}
	if obj["role"] == "user" {
		if raw, ok := obj["content"].(string); ok {
			if cleaned := rd.signals.Clean(raw); cleaned != "" {
				rd.add(parseTime(obj["created_at"]), cleaned)
			}
		}
	}
}

func (rd *lineReader) ompLine(line []byte) {
	if !bytes.Contains(line, []byte(`"session"`)) && !bytes.Contains(line, []byte(`"user"`)) {
		return
	}
	obj, ok := object(line)
	if !ok {
		return
	}
	switch obj["type"] {
	case "session":
		if cwd, ok := obj["cwd"].(string); ok && rd.s.cwd == "" {
			rd.s.cwd = cwd
		}
	case "message":
		msg, ok := obj["message"].(map[string]any)
		if !ok || msg["role"] != "user" {
			return
		}
		raw, ok := contentText(msg["content"], "text")
		if !ok {
			return
		}
		if cleaned := rd.signals.Clean(raw); cleaned != "" {
			rd.add(parseTime(obj["timestamp"]), cleaned)
		}
	}
}

// contentText is a message's text: a string as it is, or the texts of the
// blocks of the given types joined by newlines.
func contentText(content any, blockTypes ...string) (string, bool) {
	switch c := content.(type) {
	case string:
		return c, true
	case []any:
		var parts []string
		for _, b := range c {
			block, ok := b.(map[string]any)
			if !ok {
				continue
			}
			typ, _ := block["type"].(string)
			if !containsString(blockTypes, typ) {
				continue
			}
			text, _ := block["text"].(string)
			parts = append(parts, text)
		}
		return strings.Join(parts, "\n"), true
	}
	return "", false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// truthy is Python's truth value of a decoded JSON value.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02",
}

// parseTime reads an ISO 8601 time; a time without a zone is UTC.
func parseTime(v any) time.Time {
	s, ok := v.(string)
	if !ok {
		return time.Time{}
	}
	s = strings.TrimSpace(s)
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
