package pipeline

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// Step is a sealed snapshot of one pipeline.step attempt record.
type Step struct {
	record values.Record
}

func newStep(record values.Record) Step { return Step{record: record} }

// Record returns the underlying inspectable record.
func (s Step) Record() values.Record { return s.record }

// Ref identifies this step record.
func (s Step) Ref() values.Ref { return s.record.Ref() }

// Title returns the step title.
func (s Step) Title() string { return s.record.Title() }

// RunRef returns the owning pipeline.run reference.
func (s Step) RunRef() values.Ref { return refField(s.record, "run") }

// StageRef returns the pipeline.phase reference, if any.
func (s Step) StageRef() values.Ref { return refField(s.record, "stage") }

// StageSlug returns the stage slug executed by this step.
func (s Step) StageSlug() string { return stringField(s.record, "stageSlug") }

// Attempt returns the 1-based attempt number for this stage within the run.
func (s Step) Attempt() int {
	n := intField(s.record, "attempt")
	if n <= 0 {
		return 1
	}
	return n
}

// Status returns the current stepStatus value.
func (s Step) Status() string { return stringField(s.record, "stepStatus") }

// IsPending reports whether the step is queued to start.
func (s Step) IsPending() bool { return s.Status() == StepStatusPending }

// IsRunning reports whether the step is currently executing.
func (s Step) IsRunning() bool { return s.Status() == StepStatusRunning }

// IsPassed reports whether the step completed successfully.
func (s Step) IsPassed() bool { return s.Status() == StepStatusPassed }

// IsFailed reports whether the step failed its check.
func (s Step) IsFailed() bool { return s.Status() == StepStatusFailed }

// IsSkipped reports whether the step was automatically skipped.
func (s Step) IsSkipped() bool { return s.Status() == StepStatusSkipped }

// Executor returns the resolved executor for this step.
func (s Step) Executor() string { return stringField(s.record, "executor") }

// AgentProfile returns the resolved agent profile for this step.
func (s Step) AgentProfile() string { return stringField(s.record, "agentProfile") }

// Model returns the resolved model for this step.
func (s Step) Model() string { return stringField(s.record, "model") }

// PaneRef returns the linked terminal pane reference, if any.
func (s Step) PaneRef() values.Ref { return refField(s.record, "pane") }

// LaneRef returns the lane executing this step attempt, if attached.
func (s Step) LaneRef() values.Ref { return refField(s.record, "lane") }

// CheckOverall returns the recorded StepCheck overall_status.
func (s Step) CheckOverall() string { return stringField(s.record, "checkOverall") }

// CheckJSON returns the raw structured check JSON persisted on this step.
func (s Step) CheckJSON() string { return stringField(s.record, "checkJSON") }

// NewWorkJSON returns the raw new_work JSON emitted by this step, if any.
func (s Step) NewWorkJSON() string { return stringField(s.record, "newWorkJSON") }

// Summary returns the human-readable outcome summary for this step.
func (s Step) Summary() string { return stringField(s.record, "summary") }

// StartedAt returns the RFC3339 start timestamp recorded on this step.
func (s Step) StartedAt() string { return stringField(s.record, "startedAt") }

// FinishedAt returns the RFC3339 completion timestamp recorded on this step.
func (s Step) FinishedAt() string { return stringField(s.record, "finishedAt") }

func (s Step) sequence() int { return intField(s.record, "stepSeq") }

func buildStepFields(runRef values.Ref, stage ResolvedStage, attempt, seq int, status, summary string) values.Map {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	finishedAt := ""
	if status == StepStatusSkipped {
		finishedAt = nowStr
	}
	return values.Map{
		"title":        stage.Title(),
		"run":          runRef,
		"stage":        stage.StageRef(),
		"stageSlug":    stage.Slug(),
		"attempt":      attempt,
		"stepSeq":      seq,
		"stepStatus":   status,
		"executor":     stage.Executor(),
		"agentProfile": stage.AgentProfile(),
		"model":        stage.Model(),
		"summary":      summary,
		"startedAt":    nowStr,
		"finishedAt":   finishedAt,
	}
}

func nextAttempt(steps []Step, slug string) int {
	maxAttempt := 0
	for _, s := range steps {
		if s.StageSlug() == slug && s.Attempt() > maxAttempt {
			maxAttempt = s.Attempt()
		}
	}
	return maxAttempt + 1
}

func replaceStep(steps []Step, updated Step) []Step {
	out := slices.Clone(steps)
	for i, s := range out {
		if s.Ref() == updated.Ref() {
			out[i] = updated
			return out
		}
	}
	return append(out, updated)
}

func compareSteps(a, b Step) int {
	if c := cmp.Compare(a.sequence(), b.sequence()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.StartedAt(), b.StartedAt()); c != 0 {
		return c
	}
	return cmp.Compare(a.Ref().String(), b.Ref().String())
}

func stringField(rec values.Record, name string) string {
	return strings.TrimSpace(rec.Field(name).DisplayText())
}

func refField(rec values.Record, name string) values.Ref {
	if ref, ok := rec.Field(name).AsRef(); ok {
		return ref
	}
	if raw := strings.TrimSpace(rec.Field(name).DisplayText()); raw != "" {
		if ref, ok := values.ParseRef(raw); ok {
			return ref
		}
	}
	return values.Ref{}
}

func intField(rec values.Record, name string) int {
	field := rec.Field(name)
	switch v := field.Value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(field.DisplayText()))
	return n
}

func boolField(rec values.Record, name string) (bool, bool) {
	if b, ok := rec.Field(name).AsBool(); ok {
		return b, true
	}
	switch strings.ToLower(strings.TrimSpace(rec.Field(name).DisplayText())) {
	case "true", "1", "yes":
		return true, true
	case "false", "0", "no":
		return false, true
	default:
		return false, false
	}
}

func stringListField(rec values.Record, name string) []string {
	raw := rec.Field(name).Value
	switch v := raw.(type) {
	case []string:
		return dedupeStrings(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			switch typed := item.(type) {
			case string:
				out = append(out, typed)
			case values.Ref:
				out = append(out, typed.String())
			}
		}
		return dedupeStrings(out)
	case []values.Ref:
		out := make([]string, 0, len(v))
		for _, ref := range v {
			if !ref.IsZero() {
				out = append(out, ref.String())
			}
		}
		return dedupeStrings(out)
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		if strings.HasPrefix(trimmed, "[") {
			var parsed []string
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				return dedupeStrings(parsed)
			}
		}
		return dedupeStrings(strings.Split(trimmed, ","))
	}
	return nil
}

func refListField(rec values.Record, name string) []values.Ref {
	raw := rec.Field(name).Value
	switch v := raw.(type) {
	case []values.Ref:
		out := make([]values.Ref, 0, len(v))
		for _, ref := range v {
			if !ref.IsZero() {
				out = append(out, ref)
			}
		}
		return out
	default:
		items := stringListField(rec, name)
		if len(items) == 0 {
			return nil
		}
		out := make([]values.Ref, 0, len(items))
		for _, item := range items {
			if ref, ok := values.ParseRef(item); ok {
				out = append(out, ref)
			}
		}
		return out
	}
}
