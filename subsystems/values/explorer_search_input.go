package values

// WithActivation configures an input's resting mode. An empty mode retains the
// ordinary editor lifecycle; an explicit mode is restored without discarding text.
func (t TextInput) WithActivation(mode string, explicit bool) TextInput {
	t.inactiveMode = mode
	if explicit && mode != "" {
		t.mode = mode
	}
	return t
}

// WithChangeAction routes edits through the same action pipeline as submission.
func (t TextInput) WithChangeAction(command Command) TextInput {
	t.onChange = command
	return t
}
