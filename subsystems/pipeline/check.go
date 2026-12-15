package pipeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ParseStepCheck decodes and normalizes a structured step-check JSON payload.
func ParseStepCheck(raw []byte) (StepCheck, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return StepCheck{}, errors.New("pipeline: empty step check JSON")
	}
	var check StepCheck
	if err := json.Unmarshal(trimmed, &check); err != nil {
		return StepCheck{}, fmt.Errorf("pipeline: invalid step check JSON: %w", err)
	}
	check.OverallStatus = normalizeCheckStatus(check.OverallStatus)
	check.Summary = strings.TrimSpace(check.Summary)
	if len(check.Items) > 0 {
		normalized := make(map[string]CheckItem, len(check.Items))
		for name, item := range check.Items {
			item.Status = normalizeCheckStatus(item.Status)
			item.SummaryOrReason = strings.TrimSpace(item.SummaryOrReason)
			normalized[name] = item
		}
		check.Items = normalized
	}
	return check, nil
}

// Validate checks that overall_status, required items, item statuses, and pass consistency hold.
func (c StepCheck) Validate(requiredItems []string) error {
	overall := normalizeCheckStatus(c.OverallStatus)
	if !isValidCheckStatus(overall) {
		return fmt.Errorf("pipeline: invalid overall_status %q (expected pass, fail, or skip)", c.OverallStatus)
	}
	var missing []string
	for _, req := range requiredItems {
		req = strings.TrimSpace(req)
		if req == "" {
			continue
		}
		if _, ok := c.Items[req]; !ok {
			missing = append(missing, req)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("pipeline: missing required check items: %s", strings.Join(missing, ", "))
	}

	var names []string
	for name := range c.Items {
		names = append(names, name)
	}
	slices.Sort(names)

	var failedItems []string
	for _, name := range names {
		item := c.Items[name]
		status := normalizeCheckStatus(item.Status)
		if !isValidCheckStatus(status) {
			return fmt.Errorf("pipeline: check item %q has invalid status %q", name, item.Status)
		}
		if strings.TrimSpace(item.SummaryOrReason) == "" {
			return fmt.Errorf("pipeline: check item %q requires summary_or_reason", name)
		}
		if status == "fail" {
			failedItems = append(failedItems, name)
		}
	}
	if overall == "pass" && len(failedItems) > 0 {
		return fmt.Errorf("pipeline: overall_status is pass but items failed: %s", strings.Join(failedItems, ", "))
	}
	return nil
}

// Passed reports whether the overall verdict is pass and no individual item failed.
func (c StepCheck) Passed() bool {
	if normalizeCheckStatus(c.OverallStatus) != "pass" {
		return false
	}
	for _, item := range c.Items {
		if normalizeCheckStatus(item.Status) == "fail" {
			return false
		}
	}
	return true
}

// FailedItems returns the sorted names of all failed check items.
func (c StepCheck) FailedItems() []string {
	var out []string
	for name, item := range c.Items {
		if normalizeCheckStatus(item.Status) == "fail" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// HasNewWork reports whether the step check discovered follow-up features or tasks.
func (c StepCheck) HasNewWork() bool {
	return c.NewWork != nil && (len(c.NewWork.Features) > 0 || len(c.NewWork.Tasks) > 0)
}

func (c StepCheck) summaryText() string {
	if s := strings.TrimSpace(c.Summary); s != "" {
		return s
	}
	if failed := c.FailedItems(); len(failed) > 0 {
		parts := make([]string, 0, len(failed))
		for _, name := range failed {
			parts = append(parts, fmt.Sprintf("%s: %s", name, c.Items[name].SummaryOrReason))
		}
		return "failed: " + strings.Join(parts, "; ")
	}
	if len(c.Items) == 0 {
		return normalizeCheckStatus(c.OverallStatus)
	}
	return fmt.Sprintf("%s (%d checks)", normalizeCheckStatus(c.OverallStatus), len(c.Items))
}

func (c StepCheck) encodeJSON() (string, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (c StepCheck) encodeNewWorkJSON() (string, error) {
	if !c.HasNewWork() {
		return "", nil
	}
	raw, err := json.Marshal(c.NewWork)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func normalizeCheckStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pass", "passed", "ok":
		return "pass"
	case "fail", "failed", "error":
		return "fail"
	case "skip", "skipped":
		return "skip"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func isValidCheckStatus(status string) bool {
	return status == "pass" || status == "fail" || status == "skip"
}
