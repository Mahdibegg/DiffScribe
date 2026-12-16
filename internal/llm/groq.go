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

const GroqEndpoint = "https://api.groq.com/openai/v1/chat/completions"

type Groq struct {
	APIKey, Model, Endpoint string
	Client                  *http.Client
}

func NewGroq(model string) *Groq { return &Groq{APIKey: os.Getenv("GROQ_API_KEY"), Model: model} }
func (g *Groq) Complete(ctx context.Context, prompt string) (string, error) {
	key := g.APIKey
	if key == "" {
		key = os.Getenv("GROQ_API_KEY")
	}
	if key == "" {
		return "", fmt.Errorf("GROQ_API_KEY is required")
	}
	endpoint := g.Endpoint
	if endpoint == "" {
		endpoint = GroqEndpoint
	}
	model := g.Model
	if strings.TrimSpace(model) == "" || strings.EqualFold(strings.TrimSpace(model), "none") {
		model = "openai/gpt-oss-20b"
	}
	body, _ := json.Marshal(map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": prompt}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	client := g.Client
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
		return "", fmt.Errorf("Groq API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err = json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("decode Groq response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", ErrEmptyResponse
	}
	return parsed.Choices[0].Message.Content, nil
}
