package data

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/ochazuke/core"
)

// Triage rule actions beyond the signal state actions in schema.go. Every
// action is open to every subject: a Slack message and a GitHub, Linear or
// any other signal pass through the same rules.
const (
	ActionIgnore     = "ignore"
	ActionSkip       = "skip"
	ActionCategorize = "categorize"
	ActionWatch      = "watch"
	ActionCreateTask = "create_task"
	ActionRunPrompt  = "run_prompt"
	ActionNotify     = "notify"
)

// TriageApplied records one action a matching rule planned for a subject.
type TriageApplied struct {
	Signal core.Ref `json:"signal"`
	Rule   core.Ref `json:"rule"`
	Action string   `json:"action"`
	Value  string   `json:"value,omitempty"`
}

// triageMatchFields pairs each list matcher on a rule with the subject key
// it reads and the prefix its values may carry (#channel, @author).
var triageMatchFields = []struct{ field, key, prefix string }{
	{"matchChannel", "channel", "#"},
	{"matchAuthor", "author", "@"},
	{"matchTag", "tag", "#"},
	{"matchTaskType", "taskType", ""},
	{"matchThread", "thread", ""},
	{"matchSource", "source", ""},
}

// triageSubject is what a rule is matched against. env feeds the rule's when
// expression, keys feed its match lists and texts feed its matchPattern.
type triageSubject struct {
	env   map[string]any
	keys  map[string][]string
	texts []string
}

type triagePlan struct {
	trigger string
	outcome TriageOutcome
	applied []TriageApplied
	// state holds the rules whose action changes the subject itself:
	// mark_noise, mark_actionable, snooze, tag and relate_task.
	state   []Record
	effects []Record
}

// planTriageRules matches every enabled rule of the trigger against one
// subject in priority order. It is the one triage engine: Slack ingestion,
// Slack promotion and signal ingestion all plan here.
func (s *Store) planTriageRules(q querier, trigger string, subject triageSubject) (triagePlan, error) {
	plan := triagePlan{trigger: trigger}
	if trigger != TriageOnDetect && trigger != TriageOnPromote {
		return plan, fmt.Errorf("triage: unknown trigger %q", trigger)
	}
	rules, err := s.triageRules(q, trigger)
	if err != nil {
		return plan, err
	}
	for _, rule := range rules {
		matched, err := subject.matches(rule)
		if err != nil {
			plan.outcome.Problems = append(plan.outcome.Problems, fmt.Sprintf("rule %q (%s): %v", rule.Text("title"), RefText(rule.Ref()), err))
			continue
		}
		if matched && plan.add(rule) {
			break
		}
	}
	return plan, nil
}

// triageRules loads the enabled, active rules of the trigger, highest
// priority first.
func (s *Store) triageRules(q querier, trigger string) ([]Record, error) {
	rows, err := recordsOfKind(q, KindTriageRule)
	if err != nil {
		return nil, err
	}
	var eligible []Record
	for _, row := range rows {
		if row.IsArchived() {
			continue
		}
		rule, err := s.loadRecord(q, row.Ref())
		if err != nil {
			return nil, err
		}
		if enabled, ok := rule.Value("enabled"); ok && enabled != nil && !rule.Bool("enabled") {
			continue
		}
		if cmp.Or(rule.Text("trigger"), TriageOnDetect) != trigger || !triageActionRuns(trigger, triageAction(*rule)) {
			continue
		}
		eligible = append(eligible, *rule)
	}
	slices.SortStableFunc(eligible, func(a, b Record) int {
		pa, _ := strconv.ParseInt(a.Text("priority"), 10, 64)
		pb, _ := strconv.ParseInt(b.Text("priority"), 10, 64)
		return cmp.Compare(pb, pa)
	})
	return eligible, nil
}

func triageAction(rule Record) string { return cmp.Or(rule.Text("action"), ActionMarkNoise) }

// triageVeto reports the actions that resolve a subject as noise on detection.
func triageVeto(action string) bool {
	return action == ActionIgnore || action == ActionSkip || action == ActionMarkNoise
}

func triageActionRuns(trigger, action string) bool {
	switch action {
	case ActionIgnore, ActionSkip, ActionMarkNoise:
		return trigger == TriageOnDetect
	case ActionCategorize, ActionWatch, ActionCreateTask, ActionRunPrompt, ActionNotify,
		ActionMarkActionable, ActionSnooze, ActionTag, ActionRelateTask:
		return true
	default:
		return false
	}
}

// add plans one matching rule. ignore and skip stop evaluation and cancel
// every planned write; mark_noise resolves the subject as noise and lets
// lower-priority rules still tag or relate it.
func (p *triagePlan) add(rule Record) bool {
	action := triageAction(rule)
	p.applied = append(p.applied, TriageApplied{Rule: rule.Ref(), Action: action, Value: strings.TrimSpace(rule.Text("actionValue"))})
	if action == ActionIgnore || action == ActionSkip {
		p.outcome = TriageOutcome{Skipped: true, MatchedRule: rule.Ref(), Problems: p.outcome.Problems}
		p.applied = p.applied[len(p.applied)-1:]
		p.state, p.effects = nil, nil
		return true
	}
	if p.outcome.MatchedRule.ID == "" {
		p.outcome.MatchedRule = rule.Ref()
	}
	switch action {
	case ActionMarkNoise:
		p.outcome.Skipped = true
		p.state = append(p.state, rule)
	case ActionCategorize, ActionCreateTask:
		p.outcome.TaskType = cmp.Or(p.outcome.TaskType, strings.TrimSpace(rule.Text("taskType")))
		p.outcome.CreateTask = p.outcome.CreateTask || action == ActionCreateTask
	case ActionWatch:
		p.outcome.Watching = true
	case ActionRunPrompt, ActionNotify:
		p.effects = append(p.effects, rule)
	default:
		p.state = append(p.state, rule)
	}
	return false
}

// matches requires the rule's when expression and every match list to
// accept the subject. A rule with no condition at all matches everything.
func (s triageSubject) matches(rule Record) (bool, error) {
	for _, m := range triageMatchFields {
		if !matchesTriageValues(rule.Text(m.field), s.keys[m.key], m.prefix) {
			return false, nil
		}
	}
	if src := strings.TrimSpace(rule.Text("when")); src != "" {
		when, err := parseTriageExpr(src)
		if err != nil {
			return false, fmt.Errorf("when: %w", err)
		}
		if !when.eval(s.env) {
			return false, nil
		}
	}
	pattern := rule.Text("matchPattern")
	if pattern == "" {
		return true, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false, fmt.Errorf("matchPattern: %w", err)
	}
	for _, text := range s.texts {
		if text != "" && re.MatchString(text) {
			return true, nil
		}
	}
	return false, nil
}

// matchesTriageValues accepts strings and lists. Record.Text joins stored
// lists with commas, the same delimiter accepted for string input.
func matchesTriageValues(wanted string, actual []string, prefix string) bool {
	for _, val := range strings.Split(wanted, ",") {
		val = strings.TrimPrefix(strings.TrimSpace(val), prefix)
		if val == "" {
			continue
		}
		if val == "*" {
			return true
		}
		for _, candidate := range actual {
			if strings.EqualFold(val, strings.TrimPrefix(strings.TrimSpace(candidate), prefix)) {
				return true
			}
		}
	}
	return strings.TrimSpace(wanted) == ""
}

// set adds a list key to the expression env as its first value, so
// author == "x" reads naturally, and keeps every value for the match lists.
func (s *triageSubject) set(key string, values ...string) {
	if s.env == nil {
		s.env = map[string]any{}
	}
	if s.keys == nil {
		s.keys = map[string][]string{}
	}
	var kept []string
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			kept = append(kept, v)
		}
	}
	s.keys[key] = append(s.keys[key], kept...)
	if _, has := s.env[key]; !has && len(kept) > 0 {
		s.env[key] = kept[0]
	}
}
