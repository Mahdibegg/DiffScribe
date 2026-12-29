package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gitdiff "github.com/Mahdibegg/go-mode-diffsum/internal/git"
)

func TestParseAndFormat(t *testing.T) {
	r, err := ParseResponse("```json\n{\"commit\":\"feat(core): add thing\\n- add path.\\n- Fix bug.\\nExtra text\",\"summary\":\"A useful change.\"}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if r.Commit != "feat(core): Add thing\n\n- Add path\n- Fix bug" {
		t.Fatalf("commit = %q", r.Commit)
	}
	if _, err := ParseResponse(""); err != ErrEmptyResponse {
		t.Fatalf("empty error = %v", err)
	}
	if _, err := ParseResponse(`{"commit":"x"}`); err == nil {
		t.Fatal("expected required summary error")
	}
}

func TestFormatCommitUppercasePrefixAndBulletLimit(t *testing.T) {
	got := FormatCommit("FEAT(API): add endpoint.\n- first.\n- second!\n- third?\n- fourth\n- fifth\n- sixth\nTrailing prose")
	want := "feat(api): Add endpoint\n\n- First\n- Second\n- Third\n- Fourth\n- Fifth"
	if got != want {
		t.Fatalf("FormatCommit() = %q, want %q", got, want)
	}
}

func TestParseResponsePreservesBracesInsideJSONString(t *testing.T) {
	got, err := ParseResponse(`{"commit":"fix: handle empty struct","summary":"Fix empty struct {} handling"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary != "Fix empty struct {} handling" {
		t.Fatalf("summary = %q", got.Summary)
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
	if r.Added != 2 || r.Removed != 3 || len(r.Files) != 1 || r.Commit != "fix(core): Repair bug" {
		t.Fatalf("result: %#v", r)
	}
}

func TestEnsureScope(t *testing.T) {
	tests := []struct {
		name, commit, want string
		files              []string
	}{
		{"keeps model scope", "fix(api): Repair route", "fix(api): Repair route", []string{"cmd/gmd-bot/main.go"}},
		{"infers bot", "fix: Repair route", "fix(bot): Repair route", []string{"cmd/gmd-bot/main.go"}},
		{"infers internal package", "feat: Add parser", "feat(llm): Add parser", []string{"internal/llm/format.go"}},
		{"ambiguous files use core", "chore: Update files", "chore(core): Update files", []string{"cmd/gmd/root.go", "internal/llm/provider.go"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := EnsureScope(tc.commit, tc.files); got != tc.want {
				t.Errorf("EnsureScope() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAnalyzerNormalizesNestedCommitObject(t *testing.T) {
	a := Analyzer{Provider: providerFunc(func(context.Context, string) (string, error) {
		return `{"commit":{"type":"feat","scope":"parser","subject":"support nested output","bullets":["decode object fields","keep summary"]},"summary":"Handles structured model output."}`, nil
	})}
	r, err := a.Analyze(context.Background(), gitdiff.Diff{Body: "diff"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Commit != "feat(parser): Support nested output\n\n- Decode object fields\n- Keep summary" {
		t.Fatalf("commit = %q", r.Commit)
	}
}

type providerFunc func(context.Context, string) (string, error)

func (f providerFunc) Complete(c context.Context, s string) (string, error) { return f(c, s) }

func TestHTTPProviders(t *testing.T) {
	checks := []struct {
		name, body, want string
		local            bool
	}{
		{"openai-compatible", `{"choices":[{"message":{"content":"ok"}}]}`, "ok", false},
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
		var p Provider = &OpenAICompat{Name: "mock", APIKey: "test", Model: "m", Endpoint: "http://mock", Client: client}
		if tc.local {
			p = &Local{BaseURL: "http://mock", Model: "m", Client: client}
		}
		got, err := p.Complete(context.Background(), "prompt")
		if err != nil || got != tc.want {
			t.Fatalf("%s got %q, %v", tc.name, got, err)
		}
	}
}

func TestAnthropicMessagesRequest(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("x-api-key") != "secret" || r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Errorf("unexpected headers: %v", r.Header)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"content":[{"type":"text","text":"first "},{"type":"tool_use","text":"ignored"},{"type":"text","text":"second"}]}`)), Header: make(http.Header)}, nil
	})}
	got, err := (&Anthropic{APIKey: "secret", Model: "claude-test", Endpoint: "http://mock", Client: client}).Complete(context.Background(), "prompt")
	if err != nil || got != "first second" {
		t.Fatalf("Complete() = %q, %v", got, err)
	}
}

func TestOpenAICompat404SuggestsModelConfiguration(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("not found")), Header: make(http.Header)}, nil
	})}
	_, err := (&OpenAICompat{Name: "Test", APIKey: "key", Model: "missing", Endpoint: "http://mock", Client: client}).Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "gmd config llm.model <model>") || !strings.Contains(err.Error(), "--model <model>") {
		t.Fatalf("error = %v", err)
	}
}

func TestLocal404ListsInstalledModels(t *testing.T) {
	var calls []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		if r.Method == http.MethodPost {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("missing")), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"models":[{"name":"llama3:latest"},{"name":"qwen2.5"}]}`)), Header: make(http.Header)}, nil
	})}
	_, err := (&Local{BaseURL: "http://mock", Model: "missing", Client: client}).Complete(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "llama3:latest, qwen2.5") || !strings.Contains(err.Error(), "ollama pull missing") {
		t.Fatalf("error = %v", err)
	}
	if strings.Join(calls, ",") != "/v1/chat/completions,/v1/models" {
		t.Fatalf("calls = %v", calls)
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

func TestLocalParsesPrefixedJSONResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("request path = %q", r.URL.Path)
		}
		var request struct {
			ResponseFormat struct {
				Type string `json:"type"`
			} `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if request.ResponseFormat.Type != "json_object" {
			t.Errorf("response_format.type = %q", request.ResponseFormat.Type)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `I've analyzed the changes: {"commit":"fix(core): repair parsing","summary":"Handles prefixed JSON"}`}}}})
	}))
	defer server.Close()

	provider := &Local{BaseURL: server.URL + "/v1/", Model: "test-model"}
	result, err := (Analyzer{Provider: provider}).Analyze(context.Background(), gitdiff.Diff{Body: "diff", Files: []string{"a.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Commit != "fix(core): Repair parsing" || result.Summary != "Handles prefixed JSON" {
		t.Fatalf("result = %#v", result)
	}
}

func TestBuildPromptRules(t *testing.T) {
	p := BuildPrompt(gitdiff.Diff{Body: "diff", Added: 1})
	for _, part := range []string{"type(scope): Subject", "lowercase", "primary changed package, module, or directory", "feat > fix > refactor > docs > chore", "at most 5 imperative", "conversational summary"} {
		if !strings.Contains(p, part) {
			t.Errorf("prompt missing %q", part)
		}
	}
	if strings.Contains(strings.ToLower(p), "shortcode") {
		t.Fatal("prompt mentions shortcodes")
	}
}
