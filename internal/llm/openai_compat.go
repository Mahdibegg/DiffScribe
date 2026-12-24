package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultOpenAIEndpoint = "https://api.openai.com/v1/chat/completions"

// OpenAICompat calls an OpenAI Chat Completions compatible endpoint.
type OpenAICompat struct {
	Name, Endpoint, APIKey, APIKeyEnv, Model, DefaultModel string
	Client                                                 *http.Client
}

var _ Provider = (*OpenAICompat)(nil)

func (p *OpenAICompat) Complete(ctx context.Context, prompt string) (string, error) {
	key := p.APIKey
	if key == "" && p.APIKeyEnv != "" {
		key = os.Getenv(p.APIKeyEnv)
	}
	if key == "" {
		return "", fmt.Errorf("%s API key is required (set %s)", p.providerName(), p.APIKeyEnv)
	}
	endpoint := p.Endpoint
	if endpoint == "" {
		endpoint = defaultOpenAIEndpoint
	}
	model := p.Model
	if strings.TrimSpace(model) == "" || strings.EqualFold(strings.TrimSpace(model), "none") {
		model = p.DefaultModel
	}
	body, err := json.Marshal(map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": prompt}}})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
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
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := strings.TrimSpace(string(data))
		if resp.StatusCode == http.StatusNotFound || strings.Contains(strings.ToLower(message), "model") && strings.Contains(strings.ToLower(message), "not found") {
			return "", fmt.Errorf("%s model %q was not found. Configure it with `gmd config llm.model %s` or pass `--model %s`", p.providerName(), model, model, model)
		}
		return "", fmt.Errorf("%s API returned HTTP %d: %s", p.providerName(), resp.StatusCode, message)
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("decode %s response: %w", p.providerName(), err)
	}
	if len(parsed.Choices) == 0 || parsed.Choices[0].Message.Content == "" {
		return "", ErrEmptyResponse
	}
	return parsed.Choices[0].Message.Content, nil
}

func (p *OpenAICompat) providerName() string {
	if p.Name != "" {
		return p.Name
	}
	return "OpenAI-compatible"
}
