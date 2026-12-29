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
	firstLine := strings.TrimSpace(lines[0])
	first := firstLine
	if colon := strings.IndexRune(firstLine, ':'); colon >= 0 {
		prefix := strings.ToLower(strings.TrimSpace(firstLine[:colon]))
		subject := strings.TrimSpace(firstLine[colon+1:])
		first = prefix + ": " + cleanSubject(subject)
	} else {
		first = cleanSubject(first)
	}
	if first == "" {
		return ""
	}
	bullets := make([]string, 0, 5)
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "*") {
			break
		}
		line = strings.TrimSpace(strings.TrimLeft(line, "-* "))
		line = cleanSubject(line)
		if line != "" {
			bullets = append(bullets, "- "+line)
		}
		if len(bullets) == 5 {
			break
		}
	}
	if len(bullets) == 0 {
		return first
	}
	return first + "\n\n" + strings.Join(bullets, "\n")
}

// EnsureScope adds a scope to an unscoped Conventional Commit header, inferring
// it from the changed files. Existing scopes and non-Conventional headers are
// left unchanged.
func EnsureScope(commit string, files []string) string {
	lines := strings.SplitN(strings.ReplaceAll(strings.TrimSpace(commit), "\r\n", "\n"), "\n", 2)
	if len(lines) == 0 {
		return commit
	}
	header := strings.TrimSpace(lines[0])
	colon := strings.Index(header, ":")
	if colon < 0 {
		return commit
	}
	prefix := strings.TrimSpace(header[:colon])
	if prefix == "" || strings.ContainsAny(prefix, "() \t") {
		return commit
	}
	for _, r := range prefix {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return commit
		}
	}
	scope := inferScope(files)
	header = strings.ToLower(prefix) + "(" + scope + "):" + header[colon+1:]
	if len(lines) == 1 {
		return header
	}
	return header + "\n" + lines[1]
}

func inferScope(files []string) string {
	scopes := make(map[string]struct{})
	for _, file := range files {
		file = strings.Trim(strings.ReplaceAll(file, "\\", "/"), "/")
		if file == "" {
			continue
		}
		parts := strings.Split(file, "/")
		scope := parts[0]
		if len(parts) > 1 && (parts[0] == "cmd" || parts[0] == "internal") {
			scope = parts[1]
			if parts[0] == "cmd" && scope == "gmd" {
				scope = "cli"
			} else if parts[0] == "cmd" && strings.HasPrefix(scope, "gmd-") {
				scope = strings.TrimPrefix(scope, "gmd-")
			}
		}
		if len(parts) == 1 {
			scope = "core"
		}
		scope = strings.ToLower(scope)
		if scope != "" {
			scopes[scope] = struct{}{}
		}
	}
	if len(scopes) != 1 {
		return "core"
	}
	for scope := range scopes {
		return scope
	}
	return "core"
}

func cleanSubject(s string) string {
	s = strings.TrimSpace(strings.TrimRight(s, ".!? "))
	return capitalize(s)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	return string(r)
}
