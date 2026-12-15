package ui

import (
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/mtm-next/ext/files"
	"ofam.dev/mtm-next/subsystems/values"
)

// prepareMarkdownSource resolves the source shared by Markdown motion and its
// adapter. Adapters that project Markdown from an authored value can supply
// the same source their renderer uses.
func (a *PageAssembler) prepareMarkdownSource(spec *values.RegionSpec) error {
	if spec.Markdown == "" {
		if prepared, ok := a.route.Params["markdown"].(values.MarkdownContent); ok {
			spec.Markdown = string(prepared)
		} else {
			spec.Markdown = values.Args(a.route.Params).String("markdown", "")
		}
	}
	if a.loader == nil || a.loader.views == nil {
		return nil
	}
	adapter, _ := a.loader.views.Lookup(spec.ViewKey)
	source, ok := adapter.(interface {
		MarkdownText(values.ViewInput) (string, error)
	})
	if !ok || a.record == nil {
		return nil
	}
	var err error
	spec.Markdown, err = source.MarkdownText(values.ViewInput{Record: a.record, Params: spec.ViewParams})
	return err
}

// loadRecordContent resolves the content sources declared by any record region.
// Only page loading reads files; presenters consume the prepared content value.
func (a *PageAssembler) loadRecordContent(spec *values.RegionSpec) {
	params := values.Args(spec.ViewParams)
	if field := params.String("highlightField", ""); field != "" {
		spec.ViewParams = maps.Clone(spec.ViewParams)
		highlight := ""
		if setting := params.String("highlightSetting", ""); setting == "" || a.settings.Bool(setting, true) {
			highlight = firstContent(*a.record, []string{field})
		}
		spec.ViewParams["highlight"] = highlight
		if setting := params.String("highlightToneSetting", ""); setting != "" {
			spec.ViewParams["highlightTone"] = a.settings.String(setting, params.String("highlightTone", ""))
		}
	}
	if content := a.resolveSourceContent(params["sourceLookup"]); content != "" {
		spec.ViewParams = maps.Clone(spec.ViewParams)
		spec.ViewParams["sourceContent"] = content
		spec.Markdown = content
		return
	}
	fields := params.Strings("contentFields")
	codeFields := params.Strings("codeFields")
	fileFields := params.Strings("fileFields")
	if len(fields)+len(codeFields)+len(fileFields) == 0 {
		return
	}
	content := firstContent(*a.record, fields)
	if content == "" {
		if code := firstContent(*a.record, codeFields); code != "" {
			content = fencedContent(code, params.String("language", ""))
		}
	}
	var failures []string
	if content == "" {
		base := firstContent(*a.record, params.Strings("baseDirFields"))
		for _, field := range fileFields {
			path := strings.TrimSpace(a.record.Field(field).DisplayText())
			if path == "" {
				continue
			}
			u, err := url.Parse(path)
			if err == nil && u.Scheme != "" && u.Scheme != "file" {
				continue
			}
			text, err := files.ReadText(path, base)
			if err != nil {
				failures = append(failures, fmt.Sprintf("Cannot preview %s: %v", path, err))
				continue
			}
			name := path
			if u != nil && u.Scheme == "file" {
				name = u.Path
			}
			ext := strings.ToLower(filepath.Ext(name))
			content = text
			if !slices.Contains(params.Strings("markdownExtensions"), ext) {
				content = fencedContent(text, strings.TrimPrefix(ext, "."))
			}
			break
		}
	}
	if content == "" {
		content = strings.Join(failures, "\n\n")
	}
	if content == "" {
		content = params.String("emptyText", "")
	}
	spec.ViewParams = maps.Clone(spec.ViewParams)
	spec.ViewParams["content"] = content
	if spec.Kind == values.RegionMarkdown {
		spec.Markdown = content
	}
}

func firstContent(record values.Record, fields []string) string {
	for _, field := range fields {
		if text := record.Field(field).DisplayText(); strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func fencedContent(text, language string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + language + "\n" + text + "\n" + fence
}
