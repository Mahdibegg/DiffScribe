package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
		return "", &FormattedError{Title: "Authentication failed", Details: p.providerName() + " API key is required.", Action: "Set the " + p.APIKeyEnv + " environment variable."}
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
		return "", networkError(p.providerName(), endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var models []string
		message := strings.ToLower(ExtractProviderErrorMessage(data))
		if resp.StatusCode == http.StatusNotFound || strings.Contains(message, "model_not_found") || strings.Contains(message, "model not found") {
			models = p.listModels(ctx, endpoint, key)
		}
		return "", providerHTTPError(p.providerName(), model, p.APIKeyEnv, resp.StatusCode, data, resp.Header.Get("Retry-After"), models)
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

func (p *OpenAICompat) listModels(ctx context.Context, endpoint, key string) []string {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/chat/completions") {
		path = strings.TrimSuffix(path, "/chat/completions")
	}
	parsed.Path = strings.TrimRight(path, "/") + "/models"
	parsed.RawQuery = ""
	parsed.Fragment = ""
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload) != nil {
		return nil
	}
	models := make([]string, 0, len(payload.Data))
	for _, item := range payload.Data {
		if item.ID != "" {
			models = append(models, item.ID)
		}
	}
	return models
}

func (p *OpenAICompat) providerName() string {
	if p.Name != "" {
		return p.Name
	}
	return "OpenAI-compatible"
}
