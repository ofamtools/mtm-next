package setup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func applyTarget(t targetSpec, p, tr, tag, body string, opts Options, purge bool) (Action, error) {
	if t.Format == "files" {
		act, err := syncFiles(assetsFS, t.Asset, p, opts, purge)
		act.Component, act.Target = t.Component, t.Name
		return act, err
	}
	act, raw, err := Action{Component: t.Component, Target: t.Name, Path: p}, []byte(nil), error(nil)
	if raw, err = os.ReadFile(p); err != nil && !os.IsNotExist(err) {
		return act, err
	}
	out, ch, perr := []byte(nil), false, error(nil)
	switch t.Format {
	case "marker":
		out, ch = patchMarker(raw, tag, body, purge)
	case "json_mcp", "json_path":
		v := pick(t.Format == "json_path", t.Value, pick(tr == MCPTransportStdio, any(t.Stdio), any(t.HTTP)))
		out, ch, perr = patchJSON(raw, t.JSONPath, v, nil, "", "", purge)
	case "json_hooks":
		out, ch, perr = patchJSON(raw, t.JSONPath, nil, t.Events, t.MatchKey, t.MatchSubstr, purge)
	case "toml_mcp":
		out, ch = patchTOML(raw, t.Section, "", "", pick(tr == MCPTransportStdio, t.StdioLines, t.HTTPLines), purge)
	case "toml_kv":
		v, _ := t.Value.(string)
		out, ch = patchTOML(raw, t.Section, t.Key, v, nil, purge)
	default:
		perr = fmt.Errorf("unknown format %q", t.Format)
	}
	if perr != nil {
		return act, fmt.Errorf("%s: %w", p, perr)
	}
	act.Status = fileStatus(raw != nil, ch, opts, purge)
	if !ch || opts.Check || opts.DryRun {
		return act, nil
	}
	if purge && len(out) == 0 {
		err = os.Remove(p)
		return act, pick(os.IsNotExist(err), nil, err)
	}
	return act, writeFileAtomic(p, out, os.FileMode(pick(t.Format == "marker", 0o644, 0o600)))
}

func fileStatus(exists, changed bool, opts Options, purge bool) string {
	if !changed {
		return StatusUnchanged
	}
	if purge {
		return pick(opts.DryRun, StatusWouldPurge, StatusPurged)
	}
	return pick(opts.Check, pick(exists, StatusOutdated, StatusMissing), pick(opts.DryRun, pick(exists, StatusWouldUpdate, StatusWouldCreate), pick(exists, StatusUpdated, StatusCreated)))
}

func patchMarker(raw []byte, tag, body string, purge bool) ([]byte, bool) {
	begin, end, s := "<!-- "+tag+":begin -->", "<!-- "+tag+":end -->", string(raw)
	blk := begin + "\n" + strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(body), begin), end)) + "\n" + end + "\n"
	pre, rest, ok1 := strings.Cut(s, begin)
	if _, post, ok2 := strings.Cut(rest, end); ok1 && ok2 {
		pre, post = strings.TrimRight(pre, "\n"), strings.TrimLeft(post, "\r\n")
		if purge {
			out := strings.Trim(pre+"\n\n"+post, "\n")
			return pick(strings.TrimSpace(out) != "", []byte(out+"\n"), nil), true
		}
		out := pick(strings.TrimSpace(pre) == "", blk, pre+"\n\n"+blk) + pick(post == "", "", "\n"+post)
		return []byte(out), !bytes.Equal(raw, []byte(out))
	}
	out := pick(strings.TrimSpace(s) == "", blk, strings.TrimRight(s, "\n")+"\n\n"+blk)
	return pick(purge, raw, []byte(out)), !purge && !bytes.Equal(raw, []byte(out))
}

func patchJSON(raw []byte, keys []string, val any, events map[string][]any, mk, ms string, purge bool) ([]byte, bool, error) {
	trimmed, root := bytes.TrimSpace(raw), map[string]any{}
	if len(trimmed) == 0 && purge {
		return raw, false, nil
	}
	if len(trimmed) > 0 && (json.Unmarshal(trimmed, &root) != nil || root == nil) {
		return nil, false, fmt.Errorf("invalid JSON object")
	}
	wk, cur, ch := pick(events != nil, keys, keys[:len(keys)-1]), root, false
	trail := make([]map[string]any, 0, len(wk))
	for _, k := range wk {
		if cur[k] == nil {
			if purge {
				return raw, false, nil
			}
			cur[k] = map[string]any{}
		}
		next, ok := cur[k].(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("field %q is not an object", k)
		}
		trail, cur = append(trail, cur), next
	}
	if events != nil {
		for _, name := range slices.Sorted(maps.Keys(events)) {
			existing, ok := cur[name].([]any)
			if cur[name] != nil && !ok {
				return nil, false, fmt.Errorf("invalid hooks.%s", name)
			}
			kept := slices.DeleteFunc(slices.Clone(existing), func(it any) bool {
				b := string(mustJSON(it))
				return strings.Contains(b, `"`+mk+`":`) && strings.Contains(b, ms)
			})
			if next := pick(purge, kept, append(kept, events[name]...)); (len(existing) > 0 || len(next) > 0) && !bytes.Equal(mustJSON(existing), mustJSON(next)) {
				delete(cur, name)
				if len(next) > 0 {
					cur[name] = next
				}
				ch = true
			}
		}
	} else if last := keys[len(keys)-1]; purge {
		_, ch = cur[last]
		delete(cur, last)
	} else if prev, ok := cur[last]; !ok || !bytes.Equal(mustJSON(prev), mustJSON(val)) {
		cur[last], ch = val, true
	}
	if !ch {
		return raw, false, nil
	}
	for i := len(trail) - 1; purge && i >= 0 && len(cur) == 0; i-- {
		delete(trail[i], wk[i])
		cur = trail[i]
	}
	if purge && len(root) == 0 {
		return nil, true, nil
	}
	b, err := json.MarshalIndent(root, "", "  ")
	return append(b, '\n'), err == nil, err
}

func patchTOML(raw []byte, section, key, value string, body []string, purge bool) ([]byte, bool) {
	lines := pick(len(bytes.TrimSpace(raw)) == 0, []string(nil), strings.Split(strings.TrimRight(string(raw), "\n"), "\n"))
	strip := func(l string) string { t, _, _ := strings.Cut(strings.TrimSpace(l), "#"); return strings.TrimSpace(t) }
	start, end := -1, len(lines)
	for i, l := range lines {
		t := strip(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !strings.ContainsAny(t, "=,") {
			if start >= 0 {
				end = i
				break
			} else if t == "["+section+"]" {
				start = i
			}
		}
	}
	if start < 0 && purge {
		return raw, false
	}
	sec := pick(key == "" && !purge, body, []string(nil))
	if key != "" {
		var kept []string
		for _, l := range lines[max(start+1, 0):pick(start >= 0, end, 0)] {
			if k, _, ok := strings.Cut(strip(l), "="); (!ok || strings.TrimSpace(k) != key) && strings.TrimSpace(l) != "" {
				kept = append(kept, l)
			}
		}
		sec = pick(purge, kept, append(kept, key+" = "+value))
	}
	next := slices.Concat(lines[:max(start, 0)], lines[end:])
	if len(sec) > 0 {
		blk := append([]string{"[" + section + "]"}, sec...)
		next = pick(start >= 0, slices.Concat(lines[:max(start, 0)], blk, pick(end < len(lines), slices.Concat([]string{""}, lines[end:]), nil)), slices.Concat(lines, pick(len(lines) > 0, []string{""}, nil), blk))
	}
	s := strings.TrimSpace(strings.Join(next, "\n"))
	return pick(s != "", []byte(s+"\n"), nil), pick(s != "", !bytes.Equal(raw, []byte(s+"\n")), len(raw) > 0)
}

func syncFiles(fsys fs.FS, src, dst string, opts Options, purge bool) (Action, error) {
	act, ch, ex := Action{Path: dst}, 0, 0
	err := fs.WalkDir(fsys, src, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, src), "/")
		df := pick(rel == "", dst, filepath.Join(dst, filepath.FromSlash(rel)))
		cur, rerr := os.ReadFile(df)
		if rerr != nil && !os.IsNotExist(rerr) {
			return rerr
		}
		if purge && rerr == nil {
			ch++
			if !opts.DryRun {
				err := os.Remove(df)
				for dir := filepath.Dir(df); err == nil && dir != dst && strings.HasPrefix(dir, dst+string(filepath.Separator)) && os.Remove(dir) == nil; dir = filepath.Dir(dir) {
				}
				return err
			}
		} else if !purge {
			want, err := fs.ReadFile(fsys, p)
			if err != nil {
				return err
			}
			if rerr == nil {
				ex++
			}
			if rerr != nil || !bytes.Equal(cur, want) {
				ch++
				if !opts.Check && !opts.DryRun {
					return writeFileAtomic(df, want, 0o644)
				}
			}
		}
		return nil
	})
	act.Status, act.Detail = fileStatus(ex > 0, ch > 0, opts, purge), pick(ch > 0, fmt.Sprintf("%d file(s)", ch), "")
	return act, err
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), ".mtm-setup-*")
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(perm)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), dst)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func canonicalPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if t, err := os.Readlink(p); err == nil {
		p = filepath.Clean(pick(filepath.IsAbs(t), t, filepath.Join(filepath.Dir(p), t)))
	}
	r, err := filepath.EvalSymlinks(filepath.Dir(p))
	return pick(err == nil, filepath.Join(r, filepath.Base(p)), filepath.Clean(p))
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
