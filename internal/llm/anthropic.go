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

const defaultAnthropicEndpoint = "https://api.anthropic.com/v1/messages"

type Anthropic struct {
	APIKey, Model, Endpoint string
	Client                  *http.Client
}

var _ Provider = (*Anthropic)(nil)

func (p *Anthropic) Complete(ctx context.Context, prompt string) (string, error) {
	if strings.TrimSpace(p.APIKey) == "" {
		return "", &FormattedError{Title: "Authentication failed", Details: "Anthropic API key is required.", Action: "Set the ANTHROPIC_API_KEY environment variable."}
	}
	endpoint := p.Endpoint
	if endpoint == "" {
		endpoint = defaultAnthropicEndpoint
	}
	body, err := json.Marshal(map[string]any{
		"model": p.Model, "max_tokens": 4096,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", p.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("Content-Type", "application/json")
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", networkError("Anthropic", endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := ExtractProviderErrorMessage(data)
		if resp.StatusCode == http.StatusNotFound || strings.Contains(strings.ToLower(message), "model") {
			return "", &FormattedError{Title: "Model not found", Details: message, Action: "Choose a supported model whose name starts with 'claude-' and update llm.model."}
		}
		return "", providerHTTPError("Anthropic", p.Model, "ANTHROPIC_API_KEY", resp.StatusCode, data, resp.Header.Get("Retry-After"), nil)
	}
	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("decode Anthropic response: %w", err)
	}
	var result strings.Builder
	for _, block := range parsed.Content {
		if block.Type == "text" {
			result.WriteString(block.Text)
		}
	}
	if result.Len() == 0 {
		return "", ErrEmptyResponse
	}
	return result.String(), nil
}
