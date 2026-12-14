package harness

import (
	"cmp"
	"path/filepath"
	"strings"
)

// ResolveModel chooses the explicit selector or the configured default. The
// lookup returns a model record's launch name, or the literal selector when
// it does not refer to a record.
func (e Entry) ResolveModel(explicit string, lookup func(string) (string, error)) (string, error) {
	model := cmp.Or(strings.TrimSpace(explicit), strings.TrimSpace(e.DefaultModel))
	if model == "" || lookup == nil {
		return model, nil
	}
	return lookup(model)
}

// WithModel applies the configured model selector to the launch command.
// Existing model options in the command are replaced before appending a prompt.
func (e Entry) WithModel(model string) Entry {
	flag := strings.TrimSpace(e.ModelFlag)
	if model == "" || flag == "" || len(e.Command) == 0 {
		return e
	}
	args := make([]string, 0, len(e.Command)+2)
	args = append(args, e.Command[0])
	rest := e.Command[1:]
	for len(rest) > 0 && rest[0] != "--" {
		option, _, assigned := strings.Cut(rest[0], "=")
		switch {
		case !modelOption(option, flag):
			args = append(args, rest[0])
			rest = rest[1:]
		case !assigned && len(rest) > 1 && !strings.HasPrefix(rest[1], "-"):
			rest = rest[2:]
		default:
			rest = rest[1:]
		}
	}
	args = append(args, flag, model)
	e.Command = append(args, rest...)
	return e
}

func modelOption(option, configured string) bool {
	return option == configured || ((configured == "--model" || configured == "-m") && (option == "--model" || option == "-m"))
}

// InsertModelInCommand adds a selector to a direct shell invocation of this
// harness. Any explicit model argument already in the custom command wins.
func (e Entry) InsertModelInCommand(command, model string) string {
	flag := strings.TrimSpace(e.ModelFlag)
	if model == "" || flag == "" || len(e.Command) == 0 {
		return command
	}
	words, ok := literalCommandWords(command)
	if !ok || len(words) == 0 || filepath.Base(words[0].text) != filepath.Base(e.Command[0]) {
		return command
	}
	at := len(command)
	for _, word := range words[1:] {
		if word.text == "--" {
			at = word.start
			break
		}
		option, _, _ := strings.Cut(word.text, "=")
		if modelOption(option, flag) {
			return command
		}
	}
	next := strings.TrimRight(command[:at], " \t") + " " + ShellJoin([]string{flag, model})
	if at < len(command) {
		next += " " + command[at:]
	}
	return next
}

type shellWord struct {
	start int
	text  string
}

// literalCommandWords reads shell-quoted argv without evaluating expansions.
// A shell expression with its own control syntax is already a complete program.
func literalCommandWords(command string) ([]shellWord, bool) {
	var words []shellWord
	for i := 0; i < len(command); {
		if command[i] == ' ' || command[i] == '\t' {
			i++
			continue
		}
		start := i
		var word strings.Builder
		var quote byte
		for ; i < len(command); i++ {
			ch := command[i]
			if quote == 0 && (ch == ' ' || ch == '\t') {
				break
			}
			switch {
			case quote == ch:
				quote = 0
			case quote == 0 && (ch == '\'' || ch == '"'):
				quote = ch
			case quote != '\'' && ch == '\\':
				i++
				if i == len(command) || command[i] == '\n' {
					return nil, false
				}
				word.WriteByte(command[i])
			case quote != '\'' && (ch == '$' || ch == '`'):
				return nil, false
			case quote == 0 && strings.ContainsRune("\n\r;&|<>()#*?[]{}", rune(ch)):
				return nil, false
			default:
				word.WriteByte(ch)
			}
		}
		if quote != 0 {
			return nil, false
		}
		words = append(words, shellWord{start: start, text: word.String()})
	}
	return words, true
}
