package journey

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// minerResult is one session of testdata/miner_expected.json: the output of
// scripts/mine_design_journeys.py (its extract_* and analyze_session) over
// the synthetic transcripts in testdata, saved so CI needs no Python.
type minerResult struct {
	Shape               string   `json:"shape"`
	Cwd                 string   `json:"cwd"`
	Turns               []string `json:"turns"`
	UserTurns           int      `json:"userTurns"`
	PivotHits           int      `json:"pivotHits"`
	DesignHits          int      `json:"designHits"`
	DistinctSignalTurns int      `json:"distinctSignalTurns"`
	Score               int      `json:"score"`
	PivotTerms          [][2]any `json:"pivotTerms"`
	DesignTerms         [][2]any `json:"designTerms"`
	Snippets            []string `json:"snippets"`
	Themes              []string `json:"themes"`
}

func TestParityWithPythonMiner(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "miner_expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]minerResult
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		t.Fatal("no expected sessions")
	}
	signals := DefaultSignals()
	for name, w := range want {
		t.Run(name, func(t *testing.T) {
			f, err := os.Open(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			session, err := Read(f, w.Shape, signals)
			if err != nil {
				t.Fatal(err)
			}
			var texts []string
			for _, turn := range session.Turns() {
				texts = append(texts, turn.Text())
			}
			if !slices.Equal(texts, w.Turns) {
				t.Fatalf("turns:\n got %q\nwant %q", texts, w.Turns)
			}
			if session.Cwd() != w.Cwd {
				t.Errorf("cwd = %q, want %q", session.Cwd(), w.Cwd)
			}
			a := Analyze(session, signals)
			got := [5]int{a.UserTurns(), a.PivotHits(), a.DesignHits(), a.SignalTurns(), a.Score()}
			exp := [5]int{w.UserTurns, w.PivotHits, w.DesignHits, w.DistinctSignalTurns, w.Score}
			if got != exp {
				t.Errorf("turns/pivot/design/signal/score = %v, want %v", got, exp)
			}
			if g, e := termPairs(a.PivotTerms()), pairs(w.PivotTerms); !slices.Equal(g, e) {
				t.Errorf("pivot terms = %v, want %v", g, e)
			}
			if g, e := termPairs(a.DesignTerms()), pairs(w.DesignTerms); !slices.Equal(g, e) {
				t.Errorf("design terms = %v, want %v", g, e)
			}
			if !slices.Equal(a.Snippets(), w.Snippets) {
				t.Errorf("snippets:\n got %q\nwant %q", a.Snippets(), w.Snippets)
			}
			if !slices.Equal(a.Themes(), w.Themes) && !(len(a.Themes()) == 0 && len(w.Themes) == 0) {
				t.Errorf("themes = %q, want %q", a.Themes(), w.Themes)
			}
		})
	}
}

type termPair struct {
	term string
	hits int
}

func termPairs(list []TermCount) []termPair {
	out := make([]termPair, len(list))
	for i, tc := range list {
		out[i] = termPair{tc.Term(), tc.Hits()}
	}
	return out
}

func pairs(list [][2]any) []termPair {
	out := make([]termPair, len(list))
	for i, p := range list {
		term, _ := p[0].(string)
		hits, _ := p[1].(float64)
		out[i] = termPair{term, int(hits)}
	}
	return out
}
