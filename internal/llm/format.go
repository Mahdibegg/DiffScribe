package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type response struct {
	Commit  string `json:"commit"`
	Summary string `json:"summary"`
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
	r.Commit, r.Summary = strings.TrimSpace(r.Commit), strings.TrimSpace(r.Summary)
	if r.Commit == "" || r.Summary == "" {
		return Result{}, errors.New("LLM response must include non-empty commit and summary")
	}
	r.Commit = FormatCommit(r.Commit)
	return Result{Commit: r.Commit, Summary: r.Summary}, nil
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
