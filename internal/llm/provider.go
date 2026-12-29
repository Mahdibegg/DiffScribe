// Package llm provides providers and response processing for diff analysis.
package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	gitdiff "github.com/Mahdibegg/go-mode-diffsum/internal/git"
)

var ErrEmptyResponse = errors.New("LLM returned an empty response")

// Result is the stable structured output returned by an analyzer.
type Result struct {
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Files   []string `json:"files"`
	Commit  string   `json:"commit"`
	Summary string   `json:"summary"`
}

// Provider returns a raw model response; Analyzer owns prompt construction and
// response validation so providers have the same behavior.
type Provider interface {
	Complete(context.Context, string) (string, error)
}

type Analyzer struct{ Provider Provider }

func (a Analyzer) Analyze(ctx context.Context, diff gitdiff.Diff) (Result, error) {
	if a.Provider == nil {
		return Result{}, errors.New("LLM provider is required")
	}
	if len(diff.Files) == 0 && strings.TrimSpace(diff.Body) == "" && strings.TrimSpace(diff.RawBody) == "" {
		return Result{}, &FormattedError{Title: "No changes found", Action: "Stage changes with 'git add' or pass '--stdin' / '--ref <ref>'."}
	}
	raw, err := a.Provider.Complete(ctx, BuildPrompt(diff))
	if err != nil {
		if errors.Is(err, ErrEmptyResponse) {
			return Result{}, invalidResponseError()
		}
		return Result{}, fmt.Errorf("analyze diff: %w", err)
	}
	out, err := ParseResponse(raw)
	if err != nil {
		return Result{}, invalidResponseError()
	}
	out.Commit = EnsureScope(out.Commit, diff.Files)
	out.Added, out.Removed, out.Files = diff.Added, diff.Removed, append([]string(nil), diff.Files...)
	return out, nil
}

func invalidResponseError() error {
	return &FormattedError{Title: "Invalid response from model", Details: "The model did not return valid commit JSON.", Action: "Retry or switch to a more capable model."}
}
