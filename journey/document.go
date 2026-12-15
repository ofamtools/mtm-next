package journey

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Tag is the tag every captured design journey carries.
const Tag = "design-journey"

// Artifact is one thing the journey produced or pointed at, in words: a
// record made on one of the session's turns, or a pull request, commit or
// file the user named.
type Artifact struct {
	label  string
	target string
	at     time.Time
	turn   int
}

// NewArtifact is an artifact placed by time: under the last user turn said
// at or before at. A zero at leaves it with the other linked records.
func NewArtifact(label, target string, at time.Time) Artifact {
	return Artifact{label: strings.TrimSpace(label), target: strings.TrimSpace(target), at: at, turn: -1}
}

// Label is the artifact in words: its kind and title, never a raw id.
func (a Artifact) Label() string { return a.label }

// Target is the URL or path the artifact links to, if any.
func (a Artifact) Target() string { return a.target }

// At is when the artifact was made; zero when unknown.
func (a Artifact) At() time.Time { return a.at }

// Turn is the order of the user turn that named the artifact, or -1.
func (a Artifact) Turn() int { return a.turn }

// Evidence is the pull requests, commits and files the user named in their
// turns (signals.json "evidence"), read from the scrubbed text, each once,
// under the turn that named it first.
func Evidence(session Session, signals *Signals) []Artifact {
	if signals == nil {
		signals = DefaultSignals()
	}
	var out []Artifact
	seen := map[string]bool{}
	for _, turn := range session.turns {
		text := signals.Scrub(turn.text)
		for _, rule := range signals.evidence {
			for _, m := range rule.re.FindAllStringSubmatch(text, -1) {
				value := strings.TrimSpace(m[rule.group])
				key := rule.label + "\x00" + value
				if value == "" || seen[key] {
					continue
				}
				seen[key] = true
				target := ""
				if rule.link {
					target = value
				}
				out = append(out, Artifact{label: rule.label + ": " + value, target: target, at: turn.at, turn: turn.order})
			}
		}
	}
	return out
}

// DocumentID is the record id of a session's journey document: "journey-"
// and 16 hex digits of SHA-256 over the transcript shape and the session's
// identity (the daemon passes the transcript's resolved path). The same
// session always gives the same id.
func DocumentID(shape, sessionID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(shape) + "\n" + strings.TrimSpace(sessionID)))
	return "journey-" + hex.EncodeToString(sum[:])[:16]
}

// Summary is the one-line summary of an analysis.
func Summary(a Analysis) string {
	return fmt.Sprintf("Score %d: %d pivot and %d design markers in %d of %d user turns",
		a.Score(), a.pivotHits, a.designHits, a.signalTurns, a.UserTurns())
}

// Markdown is the journey document: a summary, then every user turn in
// order with the artifacts made on it, then the artifacts no turn holds.
// Turn texts are scrubbed. Nothing in it depends on the time it is made,
// so the same input gives the same bytes.
func Markdown(a Analysis, sessionID string, artifacts []Artifact, signals *Signals) string {
	if signals == nil {
		signals = DefaultSignals()
	}
	turns := a.session.turns
	placed := make([][]Artifact, len(turns))
	var loose []Artifact
	for _, art := range artifacts {
		if i := art.placeIn(turns); i >= 0 {
			placed[i] = append(placed[i], art)
		} else {
			loose = append(loose, art)
		}
	}

	var b strings.Builder
	title := a.title
	if title == "" {
		title = "Design journey"
	}
	fmt.Fprintf(&b, "# %s\n\n", oneLine(title))
	fmt.Fprintf(&b, "- **Score:** %d (%d pivot × %d, %d design × %d, %d signal turns × %d)\n",
		a.Score(), a.pivotHits, a.weights[0], a.designHits, a.weights[1], a.signalTurns, a.weights[2])
	fmt.Fprintf(&b, "- **User turns:** %d, %d with a marker\n", a.UserTurns(), a.signalTurns)
	if a.session.shape != "" {
		fmt.Fprintf(&b, "- **Harness:** %s\n", a.session.shape)
	}
	if sessionID = strings.TrimSpace(sessionID); sessionID != "" {
		fmt.Fprintf(&b, "- **Session:** `%s`\n", codeSpan(sessionID))
	}
	if cwd := strings.TrimSpace(a.session.cwd); cwd != "" {
		fmt.Fprintf(&b, "- **Folder:** `%s`\n", codeSpan(cwd))
	}
	if len(a.themes) > 0 {
		fmt.Fprintf(&b, "- **Themes:** %s\n", strings.Join(a.themes, ", "))
	}
	if s := termList(a.pivotTerms); s != "" {
		fmt.Fprintf(&b, "- **Pivot markers:** %s\n", s)
	}
	if s := termList(a.designTerms); s != "" {
		fmt.Fprintf(&b, "- **Design markers:** %s\n", s)
	}
	if len(a.snippets) > 0 {
		b.WriteString("\n## Key moments\n\n")
		for _, snip := range a.snippets {
			fmt.Fprintf(&b, "- %s\n", snip)
		}
	}

	b.WriteString("\n## Journey\n")
	for i, turn := range turns {
		pivot, design := a.TurnSignals(i)
		fmt.Fprintf(&b, "\n### %d.", i+1)
		if !turn.at.IsZero() {
			fmt.Fprintf(&b, " %s", turn.at.UTC().Format("2006-01-02 15:04 UTC"))
		}
		switch {
		case pivot > 0 && design > 0:
			b.WriteString(" · pivot, design")
		case pivot > 0:
			b.WriteString(" · pivot")
		case design > 0:
			b.WriteString(" · design")
		}
		b.WriteString("\n\n")
		b.WriteString(blockquote(signals.Scrub(turn.text)))
		if len(placed[i]) > 0 {
			b.WriteString("\n")
			for _, art := range sortedArtifacts(placed[i]) {
				fmt.Fprintf(&b, "- %s\n", art.markdown())
			}
		}
	}
	if len(loose) > 0 {
		b.WriteString("\n## Linked records\n\n")
		for _, art := range sortedArtifacts(loose) {
			fmt.Fprintf(&b, "- %s\n", art.markdown())
		}
	}
	return b.String()
}

// placeIn is the index of the turn the artifact belongs under, or -1.
func (a Artifact) placeIn(turns []Turn) int {
	if a.turn >= 0 {
		for i, t := range turns {
			if t.order == a.turn {
				return i
			}
		}
		return -1
	}
	if a.at.IsZero() {
		return -1
	}
	best := -1
	for i, t := range turns {
		if !t.at.IsZero() && !t.at.After(a.at) {
			best = i
		}
	}
	return best
}

func (a Artifact) markdown() string {
	label := escapeLinkText(oneLine(a.label))
	if a.target == "" {
		return label
	}
	return "[" + label + "](<" + strings.NewReplacer("<", "%3C", ">", "%3E", "\n", " ").Replace(a.target) + ">)"
}

func sortedArtifacts(list []Artifact) []Artifact {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(x, y Artifact) int {
		if c := x.at.Compare(y.at); c != 0 {
			return c
		}
		if c := strings.Compare(x.label, y.label); c != 0 {
			return c
		}
		return strings.Compare(x.target, y.target)
	})
	return out
}

func termList(terms []TermCount) string {
	parts := make([]string, len(terms))
	for i, t := range terms {
		parts[i] = fmt.Sprintf("%s ×%d", t.term, t.hits)
	}
	return strings.Join(parts, ", ")
}

// blockquote quotes text line by line.
func blockquote(text string) string {
	var b strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" {
			b.WriteString(">\n")
			continue
		}
		b.WriteString("> " + line + "\n")
	}
	return b.String()
}

func oneLine(s string) string { return pyCollapse(s) }

func codeSpan(s string) string { return strings.ReplaceAll(oneLine(s), "`", "'") }

func escapeLinkText(s string) string {
	return strings.NewReplacer("[", `\[`, "]", `\]`).Replace(s)
}
