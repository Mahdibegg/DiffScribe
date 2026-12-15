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
	if model == "" {
		model = "openai/gpt-oss-20b"
	}
	body, _ := json.Marshal(map[string]any{
		"model":           model,
		"messages":        []map[string]string{{"role": "user", "content": prompt}},
		"stream":          false,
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
