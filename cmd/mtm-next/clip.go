package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

const clipUsage = `usage: mtm-next clip <put|list|get|copy>
  put  [content...|-] [--title T] [--kind text|path|url|code|ref] [--author owner|agent] [--project ID] [--copy]
  list [--project ID] [--author owner|agent] [--kind KIND] [--limit N]
  get  [id]   print a clip's content (the newest without an id)
  copy [id]   copy a clip to the system clipboard (the newest without an id)
every command takes --json and database selection flags`

// clipArgs are the flags the clip commands share.
type clipArgs struct {
	flags                        *flag.FlagSet
	words                        []string
	db                           databaseFlags
	title, kind, author, project string
	limit                        int
	copy, asJSON                 bool
}

// parseClipArgs reads flags and words in any order; everything after "--" is
// a word.
func parseClipArgs(name string, args []string, stdout io.Writer) (clipArgs, error) {
	var c clipArgs
	c.flags = flag.NewFlagSet("mtm-next clip "+name, flag.ContinueOnError)
	c.flags.SetOutput(stdout)
	c.db.register(c.flags)
	c.flags.BoolVar(&c.asJSON, "json", false, "emit JSON output")
	if name == "put" || name == "list" {
		c.flags.StringVar(&c.project, "project", "", "project or task ID")
		c.flags.StringVar(&c.author, "author", "", "owner or agent")
		c.flags.StringVar(&c.kind, "kind", "", strings.Join(data.ClipKinds, ", "))
	}
	if name == "put" {
		c.flags.StringVar(&c.title, "title", "", "one-line label (derived from the content when omitted)")
		c.flags.BoolVar(&c.copy, "copy", false, "also copy the content to the system clipboard")
	}
	if name == "list" {
		c.flags.IntVar(&c.limit, "limit", 0, "keep the newest N clips (0 = all)")
	}
	var literal []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, literal = args[:i], args[i+1:]
	}
	for {
		if err := c.flags.Parse(args); err != nil {
			return c, err
		}
		if c.flags.NArg() == 0 {
			break
		}
		c.words, args = append(c.words, c.flags.Arg(0)), c.flags.Args()[1:]
	}
	c.words = append(c.words, literal...)
	return c, nil
}

func runClip(args []string, stdin io.Reader, stdout io.Writer, system clipboard.Host) error {
	if len(args) == 0 {
		return errors.New(clipUsage)
	}
	run, known := map[string]func(clipArgs, *data.Store, io.Reader, io.Writer, clipboard.Host) error{
		"put": clipPut, "list": clipList, "get": clipGet, "copy": clipCopy,
	}[args[0]]
	if !known {
		return fmt.Errorf("unknown clip command %q\n%s", args[0], clipUsage)
	}
	c, err := parseClipArgs(args[0], args[1:], stdout)
	if err != nil {
		return ignoreHelp(err)
	}
	cfg, err := config.New(c.db.configDirectory())
	if err != nil {
		return err
	}
	resolution, err := c.db.resolve(cfg)
	if err != nil {
		return err
	}
	defer resolution.Cleanup()
	if err := prepareDatabaseDirectory(resolution); err != nil {
		return err
	}
	store, err := records.OpenStore(resolution.Path)
	if err != nil {
		return err
	}
	defer store.Close()
	return run(c, store, stdin, stdout, system)
}

func clipPut(c clipArgs, store *data.Store, stdin io.Reader, stdout io.Writer, system clipboard.Host) error {
	content := strings.Join(c.words, " ")
	if content == "-" {
		raw, err := io.ReadAll(stdin)
		if err != nil {
			return err
		}
		content = strings.TrimRight(string(raw), "\n")
	}
	if strings.TrimSpace(content) == "" {
		return errors.New("usage: mtm-next clip put <content...> (or - to read stdin)")
	}
	// A shell inside a pane is an agent's; any other is the owner's.
	author, actor := data.ClipAuthorOwner, "user"
	if os.Getenv("MTM_PANE_ID") != "" {
		author, actor = data.ClipAuthorAgent, "agent"
	}
	put, err := records.New(store).PutClip(data.ClipInput{
		Title: c.title, Content: content, Kind: c.kind, AuthorKind: cmp.Or(c.author, author), Project: c.project,
	}, os.Getenv("MTM_PANE_ID"), os.Getenv("MTM_TASK_ID"), actor)
	if err != nil {
		return err
	}
	clip := put["clip"].(data.Record)
	if c.copy {
		if err := system.Copy(content); err != nil {
			return fmt.Errorf("clip %s was shared, but not copied: %w", clip.ID, err)
		}
	}
	if c.asJSON {
		return writeClipJSON(stdout, clip)
	}
	_, err = fmt.Fprintf(stdout, "clipped clip:%s  %s\n", clip.ID, clip.Text("title"))
	return err
}

func clipList(c clipArgs, store *data.Store, _ io.Reader, stdout io.Writer, _ clipboard.Host) error {
	clips, err := store.ListClips(data.ClipFilter{Project: c.project, AuthorKind: c.author, ClipKind: c.kind, Limit: c.limit})
	if err != nil {
		return err
	}
	if c.asJSON {
		return writeClipJSON(stdout, clips)
	}
	for _, clip := range clips {
		if _, err := fmt.Fprintf(stdout, "%s  %-5s  %-4s  %s\n", clip.ID, clip.Text("authorKind"), clip.Text("clipKind"), clip.Text("title")); err != nil {
			return err
		}
	}
	return nil
}

// clipNamed is the clip the words name, or the newest without one.
func clipNamed(c clipArgs, store *data.Store) (*data.Record, error) {
	switch len(c.words) {
	case 0:
		clips, err := store.ListClips(data.ClipFilter{Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(clips) == 0 {
			return nil, errors.New("the shared clipboard is empty")
		}
		return &clips[0], nil
	case 1:
		return store.GetClip(c.words[0])
	}
	return nil, errors.New("give one clip ID, or none for the newest clip")
}

func clipGet(c clipArgs, store *data.Store, _ io.Reader, stdout io.Writer, _ clipboard.Host) error {
	clip, err := clipNamed(c, store)
	if err != nil {
		return err
	}
	if c.asJSON {
		return writeClipJSON(stdout, clip)
	}
	_, err = fmt.Fprintln(stdout, clip.Text("content"))
	return err
}

func clipCopy(c clipArgs, store *data.Store, _ io.Reader, stdout io.Writer, system clipboard.Host) error {
	clip, err := clipNamed(c, store)
	if err != nil {
		return err
	}
	if err := system.Copy(clip.Text("content")); err != nil {
		return err
	}
	saved, err := records.New(store).Reader().Load(values.Ref{Kind: data.KindClip, ID: clip.ID})
	if err != nil {
		return err
	}
	if _, err := saved.Patch(map[string]any{"copiedAt": time.Now().UTC().Format(data.TimeFormat)}); err != nil {
		return err
	}
	if c.asJSON {
		return writeClipJSON(stdout, clip)
	}
	_, err = fmt.Fprintf(stdout, "copied clip:%s  %s\n", clip.ID, clip.Text("title"))
	return err
}

func writeClipJSON(stdout io.Writer, value any) error {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
