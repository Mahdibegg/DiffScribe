package llm

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	gitdiff "github.com/mahdi/DiffScribe/internal/git"
)

func TestParseAndFormat(t *testing.T) {
	r, err := ParseResponse("```json\n{\"commit\":\"feat(core): add thing\\n- add path.\\n- Fix bug.\\nExtra text\",\"summary\":\"A useful change.\"}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if r.Commit != "Feat(core): add thing\n- Add path\n- Fix bug" {
		t.Fatalf("commit = %q", r.Commit)
	}
	if _, err := ParseResponse(""); err != ErrEmptyResponse {
		t.Fatalf("empty error = %v", err)
	}
	if _, err := ParseResponse(`{"commit":"x"}`); err == nil {
		t.Fatal("expected required summary error")
	}
}

func TestAnalyzerOverridesStats(t *testing.T) {
	a := Analyzer{Provider: providerFunc(func(context.Context, string) (string, error) {
		return `{"commit":"fix: repair bug","summary":"Repairs it"}`, nil
	})}
	r, err := a.Analyze(context.Background(), gitdiff.Diff{Added: 2, Removed: 3, Files: []string{"a.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Added != 2 || r.Removed != 3 || len(r.Files) != 1 || r.Commit != "Fix: repair bug" {
		t.Fatalf("result: %#v", r)
	}
}

type providerFunc func(context.Context, string) (string, error)

func (f providerFunc) Complete(c context.Context, s string) (string, error) { return f(c, s) }

func TestHTTPProviders(t *testing.T) {
	checks := []struct {
		name, body, want string
		local            bool
	}{
		{"groq", `{"choices":[{"message":{"content":"ok"}}]}`, "ok", false},
		{"local", `{"choices":[{"message":{"content":"local ok"}}]}`, "local ok", true},
	}
	for _, tc := range checks {
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if !tc.local && r.Header.Get("Authorization") != "Bearer test" {
				t.Errorf("missing authorization")
			}
			if tc.local && !strings.HasSuffix(r.URL.Path, "/v1/chat/completions") {
				t.Errorf("path %s", r.URL.Path)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
		})}
		var p Provider = &Groq{APIKey: "test", Model: "m", Endpoint: "http://mock", Client: client}
		if tc.local {
			p = &Local{BaseURL: "http://mock", Model: "m", Client: client}
		}
		got, err := p.Complete(context.Background(), "prompt")
		if err != nil || got != tc.want {
			t.Fatalf("%s got %q, %v", tc.name, got, err)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPProviderStatusError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("unavailable")), Header: make(http.Header)}, nil
	})}
	if _, err := (&Local{BaseURL: "http://mock", Client: client}).Complete(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("error = %v", err)
	}
}

func TestBuildPromptRules(t *testing.T) {
	p := BuildPrompt(gitdiff.Diff{Body: "diff", Added: 1})
	for _, part := range []string{"feat > fix > refactor > docs > chore", "at most 5 imperative", "conversational summary"} {
		if !strings.Contains(p, part) {
			t.Errorf("prompt missing %q", part)
		}
	}
	if strings.Contains(strings.ToLower(p), "shortcode") {
		t.Fatal("prompt mentions shortcodes")
	}
}
