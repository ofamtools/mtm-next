package values

// Diagnostic is a pure presentation value returned by a registered analyzer.
// It travels with ViewInput, independently of caller-authored parameters.
type Diagnostic struct {
	Summary string
	Detail  string
	Tone    string
}
