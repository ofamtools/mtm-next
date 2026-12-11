package actions

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/trie"
)

// KeyAliasesSetting is the object setting that maps a key to the key
// evaluated in its place when no explicit binding claims it.
const KeyAliasesSetting = "keys.aliases"

// KeyAliases maps an aliased key to its target key.
type KeyAliases map[string]string

// pathKeyAliases reads the alias map from the path's settings. A responder
// passing keys through to a live terminal has no aliases: its unbound keys
// must reach the PTY unchanged.
func pathKeyAliases(path []values.Capable) KeyAliases {
	if len(path) > 0 && passThroughKeys(path[0]) {
		return nil
	}
	objects, ok := pathSettings(path).(interface{ Map(string) values.Map })
	if !ok {
		return nil
	}
	aliases := KeyAliases{}
	for key, target := range objects.Map(KeyAliasesSetting) {
		if name, ok := target.(string); ok && name != "" && name != key {
			aliases[key] = name
		}
	}
	return aliases
}

// Targets lists the keys that key stands for, nearest first, following
// chained aliases and stopping before a cycle repeats a key.
func (a KeyAliases) Targets(key string) []string {
	seen := map[string]bool{key: true}
	var targets []string
	for target, ok := a[key]; ok && !seen[target]; target, ok = a[target] {
		seen[target] = true
		targets = append(targets, target)
	}
	return targets
}

// StepExact takes the first exact-key match in precedence order, ignoring
// key classes.
func (d DispatchLevels) StepExact(chord values.Chord, key string) trie.Result[values.LiveBinding] {
	for _, lv := range d.levels {
		if res := lv.stepExact(chord.Keys(), key); res.Kind != trie.None {
			return res
		}
	}
	return trie.Result[values.LiveBinding]{}
}

// StepAlias steps the first alias target of ev that an explicit key binding
// claims, and returns the event that was matched in its place. Key classes
// never claim an alias target, so an aliased key cannot type text.
func (d DispatchLevels) StepAlias(chord values.Chord, ev values.KeyEvent, aliases KeyAliases) (trie.Result[values.LiveBinding], values.KeyEvent) {
	for _, target := range aliases.Targets(ev.Key) {
		if res := d.StepExact(chord, target); res.Kind != trie.None {
			return res, values.KeyEvent{Key: target}
		}
	}
	return trie.Result[values.LiveBinding]{}, ev
}
