package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"unicode"
)

// FormattedError carries a user-facing error without provider-specific wire data.
type FormattedError struct {
	Title, Details, Action string
	Models                 []string
}

func (e *FormattedError) Error() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "ERROR: %s", e.Title)
	if e.Details != "" {
		fmt.Fprintf(&b, "\nDetails: %s", e.Details)
	}
	if e.Action != "" {
		fmt.Fprintf(&b, "\nAction: %s", e.Action)
	}
	if len(e.Models) > 0 {
		fmt.Fprintf(&b, "\nAvailable models: %s", strings.Join(e.Models, ", "))
	}
	return b.String()
}

func FormatCLIError(err error) string {
	if err == nil {
		return ""
	}
	var formatted *FormattedError
	if errors.As(err, &formatted) {
		return "\x1b[31mERROR: " + formatted.Title + "\x1b[0m" + strings.TrimPrefix(formatted.Error(), "ERROR: "+formatted.Title)
	}
	return "\x1b[31mERROR: " + cleanMessage(err.Error(), 200) + "\x1b[0m"
}

func FormatDiscordError(err error) (title, description string) {
	var formatted *FormattedError
	if errors.As(err, &formatted) {
		title = cleanMessage(formatted.Title, 256)
		description = strings.TrimPrefix(formatted.Error(), "ERROR: "+formatted.Title)
		description = strings.TrimSpace(strings.TrimPrefix(description, "\n"))
	} else {
		title, description = "Analysis failed", cleanMessage(err.Error(), 4000)
	}
	if title == "" {
		title = "Analysis failed"
	}
	return truncate(title, 256), truncate(description, 4000)
}

// ExtractProviderErrorMessage extracts useful text from common provider JSON
// responses while keeping arbitrary wire data out of user-facing errors.
func ExtractProviderErrorMessage(body []byte) string {
	var v map[string]any
	if len(body) > 0 && json.Unmarshal(body, &v) == nil {
		for _, key := range []string{"error", "message"} {
			if value, ok := v[key]; ok {
				if s, ok := value.(string); ok && strings.TrimSpace(s) != "" {
					return cleanMessage(s, 200)
				}
				if obj, ok := value.(map[string]any); ok {
					if s, ok := obj["message"].(string); ok && strings.TrimSpace(s) != "" {
						return cleanMessage(s, 200)
					}
				}
			}
		}
	}
	return cleanMessage(string(body), 200)
}

func providerHTTPError(provider, model, apiKeyEnv string, status int, body []byte, retryAfter string, models []string) error {
	message := ExtractProviderErrorMessage(body)
	lower := strings.ToLower(message)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return &FormattedError{Title: "Authentication failed", Details: message, Action: "Check the " + apiKeyEnv + " environment variable."}
	}
	if status == http.StatusTooManyRequests {
		details := message
		if retryAfter != "" {
			details = strings.TrimSpace(details + " (Retry-After: " + cleanMessage(retryAfter, 40) + ")")
		}
		return &FormattedError{Title: "Rate limit exceeded", Details: details, Action: "Wait a moment and retry, or switch provider/model."}
	}
	if status == http.StatusNotFound || strings.Contains(lower, "model_not_found") || strings.Contains(lower, "model not found") {
		return &FormattedError{Title: "Model not found", Details: message, Action: "Set a valid model with 'gmd config llm.model <model>' or '--model <model>'.", Models: models}
	}
	if status >= 500 && status <= 504 {
		return &FormattedError{Title: fmt.Sprintf("LLM provider error (HTTP %d)", status), Details: message, Action: "Retry or check the provider status."}
	}
	return &FormattedError{Title: provider + " request failed", Details: message, Action: "Check the provider settings and try again."}
}

func networkError(provider, endpoint string, err error) error {
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) || errors.Is(err, context.DeadlineExceeded) {
			return &FormattedError{Title: "Cannot reach " + provider + " at " + endpoint, Details: cleanMessage(err.Error(), 200), Action: "Ensure Ollama/your LLM server is running or check llm.local_url / llm.api_url."}
		}
	}
	return err
}

func cleanMessage(s string, limit int) string {
	s = strings.TrimSpace(s)
	lower := strings.ToLower(s)
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") || strings.HasPrefix(lower, "<html") || strings.Contains(lower, "traceback (most recent call last)") || strings.Contains(lower, "\ngoroutine ") || strings.Contains(lower, "\n at ") {
		s = "The provider returned an unreadable error response."
	}
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return truncate(b.String(), limit)
}

func truncate(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	if limit <= 3 {
		return string(r[:limit])
	}
	return string(r[:limit-3]) + "..."
}
