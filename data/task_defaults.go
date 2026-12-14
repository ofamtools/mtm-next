package data

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/ochazuke/core"
)

// KindAgentProfile is the noun that supplies an agent's launch defaults.
const KindAgentProfile = "agent.profile"

// TaskDefaults reports inherited launch settings and their task sources.
type TaskDefaults struct {
	DefaultDir    string   `json:"defaultDir"`
	DirSource     core.Ref `json:"dirSource"`
	AgentProfile  core.Ref `json:"agentProfile"`
	ProfileSource core.Ref `json:"profileSource"`
	Harness       string   `json:"harness"`
	Model         string   `json:"model"`
}

// ResolveTaskDefaults takes each setting from the nearest task that defines
// it. A profile's harness takes precedence over the inherited task harness.
func (s *Store) ResolveTaskDefaults(taskID string) (TaskDefaults, error) {
	return s.ResolveTaskDefaultsWithProfile(taskID, core.Ref{})
}

// ResolveTaskDefaultsWithProfile applies an explicit profile in place of the
// inherited one while retaining the directory and task harness fallback.
func (s *Store) ResolveTaskDefaultsWithProfile(taskID string, profile core.Ref) (TaskDefaults, error) {
	chain, err := s.taskChain(taskID)
	if err != nil {
		return TaskDefaults{}, err
	}
	var defaults TaskDefaults
	for _, task := range chain {
		if dir := strings.TrimSpace(task.Text("defaultDir")); defaults.DefaultDir == "" && dir != "" {
			defaults.DefaultDir, defaults.DirSource = dir, task.Ref()
		}
		if ref, ok := task.RefField("defaultAgentProfile"); defaults.AgentProfile.ID == "" && ok {
			defaults.AgentProfile, defaults.ProfileSource = ref, task.Ref()
		}
		if defaults.Harness == "" {
			defaults.Harness = strings.TrimSpace(task.Text("defaultHarness"))
		}
	}
	if profile.ID != "" {
		defaults.AgentProfile, defaults.ProfileSource = profile, core.Ref{}
	}
	if defaults.AgentProfile.ID == "" {
		return defaults, nil
	}
	if defaults.AgentProfile.Kind != KindAgentProfile {
		return TaskDefaults{}, fmt.Errorf("expected an agent profile, got %s", RefText(defaults.AgentProfile))
	}
	rec, err := s.GetCurrent(defaults.AgentProfile)
	if errors.Is(err, ErrNotFound) && profile.ID == "" {
		return defaults, nil
	}
	if err != nil {
		return TaskDefaults{}, err
	}
	if harness, ok := rec.RefField("harness"); ok {
		defaults.Harness = harness.ID
	}
	if model, ok := rec.RefField("model"); ok {
		defaults.Model = model.ID
	}
	return defaults, nil
}

// taskChain reads the selected task and existing ancestors in nearest-first
// order. A repeated or missing ancestor ends the chain.
func (s *Store) taskChain(taskID string) ([]Record, error) {
	ref := core.Ref{Kind: KindTask, ID: strings.TrimSpace(taskID)}
	if ref.ID == "" {
		return nil, errors.New("task is required")
	}
	seen := make(map[core.Ref]bool)
	var chain []Record
	for ref.Kind == KindTask && ref.ID != "" && !seen[ref] {
		rec, err := s.GetCurrent(ref)
		if errors.Is(err, ErrNotFound) && len(chain) > 0 {
			break
		}
		if err != nil {
			return nil, err
		}
		seen[ref] = true
		chain = append(chain, *rec)
		ref, _ = rec.RefField("parent")
	}
	return chain, nil
}
