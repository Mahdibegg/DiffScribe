package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type response struct {
	Commit  json.RawMessage `json:"commit"`
	Summary string          `json:"summary"`
}

type commitObject struct {
	Type    string          `json:"type"`
	Scope   string          `json:"scope"`
	Subject string          `json:"subject"`
	Header  string          `json:"header"`
	Title   string          `json:"title"`
	Body    json.RawMessage `json:"body"`
	Bullets json.RawMessage `json:"bullets"`
	Changes json.RawMessage `json:"changes"`
}

var jsonBlock = regexp.MustCompile(`(?s)\{.*\}`)

// ParseResponse extracts a JSON object, falling back to the first brace-delimited
// block when the provider wraps it in prose or a markdown fence.
func ParseResponse(raw string) (Result, error) {
	var r response
	s := strings.TrimSpace(raw)
	if s == "" {
		return Result{}, ErrEmptyResponse
	}
	block := extractJSONBlock(s)
	if block == "" {
		block = s
	}
	if err := json.Unmarshal([]byte(block), &r); err != nil {
		fallback := jsonBlock.FindString(s)
		if fallback == "" || fallback == block {
			return Result{}, fmt.Errorf("parse LLM response: %w", err)
		}
		if fallbackErr := json.Unmarshal([]byte(fallback), &r); fallbackErr != nil {
			return Result{}, fmt.Errorf("parse LLM response: %w", fallbackErr)
		}
	}
	commit, err := normalizeCommit(r.Commit)
	if err != nil {
		return Result{}, fmt.Errorf("parse LLM commit: %w", err)
	}
	r.Summary = strings.TrimSpace(r.Summary)
	commit = strings.TrimSpace(commit)
	if commit == "" || r.Summary == "" {
		return Result{}, errors.New("LLM response must include non-empty commit and summary")
	}
	commit = FormatCommit(commit)
	return Result{Commit: commit, Summary: r.Summary}, nil
}

func normalizeCommit(raw json.RawMessage) (string, error) {
	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		return value, nil
	}
	var obj commitObject
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", fmt.Errorf("expected a string or object: %w", err)
	}
	header := strings.TrimSpace(obj.Header)
	if header == "" {
		header = strings.TrimSpace(obj.Title)
	}
	if header == "" && obj.Subject != "" {
		header = strings.TrimSpace(obj.Type)
		if obj.Scope != "" {
			header += "(" + strings.TrimSpace(obj.Scope) + ")"
		}
		if header != "" {
			header += ": "
		}
		header += strings.TrimSpace(obj.Subject)
	}
	if header == "" {
		return "", errors.New("object must include header, title, or type and subject")
	}
	parts := []string{header}
	for _, rawList := range []json.RawMessage{obj.Body, obj.Bullets, obj.Changes} {
		if len(rawList) == 0 || string(rawList) == "null" {
			continue
		}
		var bullet string
		if json.Unmarshal(rawList, &bullet) == nil {
			if strings.TrimSpace(bullet) != "" {
				parts = append(parts, "- "+strings.TrimSpace(bullet))
			}
			continue
		}
		var bullets []string
		if json.Unmarshal(rawList, &bullets) == nil {
			for _, b := range bullets {
				if strings.TrimSpace(b) != "" {
					parts = append(parts, "- "+strings.TrimSpace(b))
				}
			}
		}
	}
	return strings.Join(parts, "\n"), nil
}

func extractJSONBlock(s string) string {
	for start := 0; start < len(s); start++ {
		if s[start] != '{' {
			continue
		}
		depth, inString, escaped := 0, false, false
		for i := start; i < len(s); i++ {
			c := s[i]
			if inString {
				if escaped {
					escaped = false
				} else if c == '\\' {
					escaped = true
				} else if c == '"' {
					inString = false
				}
				continue
			}
			switch c {
			case '"':
				inString = true
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					return s[start : i+1]
				}
			}
		}
	}
	return ""
}

// FormatCommit normalizes subject and bullet capitalization, removes terminal
// punctuation from bullets, limits them to five, and discards later text.
func FormatCommit(commit string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(commit), "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return ""
	}
	first := capitalize(strings.TrimSpace(lines[0]))
	if first == "" {
		return ""
	}
	out := []string{first}
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "*") {
			break
		}
		line = strings.TrimSpace(strings.TrimLeft(line, "-* "))
		line = capitalize(line)
		line = strings.TrimRight(line, ".!? ")
		if line != "" {
			out = append(out, "- "+line)
		}
		if len(out) == 6 {
			break
		}
	}
	return strings.Join(out, "\n")
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 'a' - 'A'
	}
	return string(r)
}
