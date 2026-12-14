package daemon

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"ofam.dev/mtm-next/internal/config"
)

func turnSummaryAPIKey(cfg config.TurnSummarySettings) string {
	return strings.TrimSpace(os.Getenv(cmp.Or(cfg.APIKeyEnv, config.DefaultAPIKeyEnv(cfg.Provider))))
}

func runAPITurnSummary(ctx context.Context, cfg config.TurnSummarySettings, prompt string) (string, string, string, error) {
	base := strings.TrimRight(cmp.Or(cfg.APIBaseURL, config.DefaultBaseURL(cfg.Provider)), "/")
	if base == "" || cfg.Model == "" {
		return "", "", "", errors.New("summary API requires a base URL and model")
	}
	messages := []map[string]string{{"role": "user", "content": prompt}}
	body := map[string]any{"model": cfg.Model, "messages": messages}
	header := make(http.Header)
	header.Set("Content-Type", "application/json")
	key := turnSummaryAPIKey(cfg)
	var path string
	switch cfg.Provider {
	case "anthropic":
		path = "/messages"
		body["max_tokens"] = 300
		header.Set("anthropic-version", "2023-06-01")
		if key != "" {
			header.Set("x-api-key", key)
		}
	case "gemini":
		model := strings.TrimPrefix(cfg.Model, "models/")
		path = "/models/" + url.PathEscape(model) + ":generateContent"
		body = map[string]any{"contents": []any{map[string]any{
			"parts": []turnSummaryTextBlock{{Text: prompt}},
		}}}
		if key != "" {
			header.Set("x-goog-api-key", key)
		}
	default:
		path = "/chat/completions"
		body["temperature"] = 0.2
		if key != "" {
			header.Set("Authorization", "Bearer "+key)
		}
	}

	data, err := json.Marshal(body)
	if err != nil {
		return "", "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(data))
	if err != nil {
		return "", "", "", err
	}
	req.Header = header
	client := &http.Client{
		Timeout:       time.Duration(cfg.TimeoutSeconds) * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("summary API returned HTTP %d", resp.StatusCode)
	}

	result, err := decodeTurnSummaryAPI(io.LimitReader(resp.Body, handoffMaxOutputSize), cfg.Provider)
	if err != nil {
		return "", "", "", err
	}
	return result, cfg.Provider, cfg.Model, nil
}

type turnSummaryTextBlock struct {
	Text string `json:"text"`
}

func decodeTurnSummaryAPI(r io.Reader, provider string) (string, error) {
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Content    []turnSummaryTextBlock `json:"content"`
		Candidates []struct {
			Content struct {
				Parts []turnSummaryTextBlock `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.NewDecoder(r).Decode(&out); err != nil {
		return "", err
	}
	var text strings.Builder
	switch provider {
	case "anthropic":
		for _, block := range out.Content {
			text.WriteString(block.Text)
		}
	case "gemini":
		if len(out.Candidates) > 0 {
			for _, part := range out.Candidates[0].Content.Parts {
				text.WriteString(part.Text)
			}
		}
	default:
		if len(out.Choices) > 0 {
			text.WriteString(out.Choices[0].Message.Content)
		}
	}
	if result := strings.TrimSpace(text.String()); result != "" {
		return result, nil
	}
	return "", errors.New("summary API returned no text")
}
