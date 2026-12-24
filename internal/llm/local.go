package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Local calls the OpenAI-compatible chat-completions API exposed by Ollama
// (normally at http://localhost:11434/v1/chat/completions).
type Local struct {
	BaseURL, Model string
	Client         *http.Client
}

var _ Provider = (*Local)(nil)

func (l *Local) Complete(ctx context.Context, prompt string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(l.BaseURL), "/")
	if base == "" {
		base = "http://localhost:11434"
	}
	if strings.HasSuffix(base, "/v1") {
		base += "/chat/completions"
	} else if !strings.HasSuffix(base, "/v1/chat/completions") {
		base += "/v1/chat/completions"
	}
	model := l.Model
	body, _ := json.Marshal(map[string]any{
		"model":           model,
		"messages":        []map[string]string{{"role": "user", "content": prompt}},
		"stream":          false,
		"temperature":     0,
		"seed":            42,
		"response_format": map[string]string{"type": "json_object"},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := l.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		const bodySnippetLength = 500
		snippet := strings.TrimSpace(string(data))
		if resp.StatusCode == http.StatusNotFound {
			if models := l.listModels(ctx); len(models) > 0 {
				return "", fmt.Errorf("local model %q not found at %s (installed: %s). Run 'ollama pull %s' or 'gmd config llm.model <model>'", model, strings.TrimRight(strings.TrimSpace(l.BaseURL), "/"), strings.Join(models, ", "), model)
			}
		}
		if len(snippet) > bodySnippetLength {
			snippet = snippet[:bodySnippetLength] + "..."
		}
		return "", fmt.Errorf("local LLM returned HTTP %d: %s", resp.StatusCode, snippet)
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Response string `json:"response"`
	}
	if err = json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("decode local LLM response: %w", err)
	}
	if len(parsed.Choices) > 0 {
		return parsed.Choices[0].Message.Content, nil
	}
	if parsed.Message.Content != "" {
		return parsed.Message.Content, nil
	}
	return parsed.Response, nil
}

func (l *Local) listModels(ctx context.Context) []string {
	base := strings.TrimRight(strings.TrimSpace(l.BaseURL), "/")
	if base == "" {
		base = "http://localhost:11434"
	}
	base = strings.TrimSuffix(base, "/v1")
	client := l.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	for _, path := range []string{"/v1/models", "/api/tags"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		var parsed struct {
			Data []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"data"`
			Models []struct {
				Name  string `json:"name"`
				Model string `json:"model"`
			} `json:"models"`
		}
		if json.Unmarshal(data, &parsed) != nil {
			continue
		}
		models := make([]string, 0, len(parsed.Data)+len(parsed.Models))
		for _, item := range parsed.Data {
			name := item.ID
			if name == "" {
				name = item.Name
			}
			if name != "" {
				models = append(models, name)
			}
		}
		for _, item := range parsed.Models {
			name := item.Name
			if name == "" {
				name = item.Model
			}
			if name != "" {
				models = append(models, name)
			}
		}
		if len(models) > 0 {
			return models
		}
	}
	return nil
}