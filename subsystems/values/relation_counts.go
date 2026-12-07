package values

// RelationCountConfig declares a count badge projected alongside a record.
type RelationCountConfig struct {
	Kind    string `json:"kind,omitempty"`
	Related string `json:"related"`
	Label   string `json:"label"`
	Tone    string `json:"tone,omitempty"`
}

func (n Nav) withRelationCounts(config []RelationCountConfig) Nav {
	if len(config) == 0 {
		return n
	}
	n.relationCounts = make(map[Ref][]ChoiceOption)
	for _, record := range n.items.Items() {
		for _, rule := range config {
			if rule.Kind != "" && rule.Kind != record.Kind() {
				continue
			}
			count := record.Related(rule.Related).Len()
			n.relationCounts[record.Ref()] = append(n.relationCounts[record.Ref()], ChoiceOption{Label: rule.Label, Tone: rule.Tone, Count: count})
		}
	}
	return n
}

func (n Nav) RelationCounts(ref Ref) []ChoiceOption {
	return append([]ChoiceOption(nil), n.relationCounts[ref]...)
}
