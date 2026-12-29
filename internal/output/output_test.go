package output

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gitdiff "github.com/Mahdibegg/go-mode-diffsum/internal/git"
	"github.com/Mahdibegg/go-mode-diffsum/internal/llm"
)

func TestJSONOutput(t *testing.T) {
	var b strings.Builder
	err := JSON(&b, llm.Result{Added: 2, Removed: 1, Files: []string{"a.go"}, Commit: "Fix: issue", Summary: "Fixes it"})
	if err != nil {
		t.Fatal(err)
	}
	var got Document
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Stats.Added != 2 || got.Stats.Removed != 1 || got.Commit != "Fix: issue" || got.Summary != "Fixes it" || len(got.Files) != 1 {
		t.Fatalf("document = %#v", got)
	}
}

func TestDiffOnlyJSONSchema(t *testing.T) {
	diff, err := gitdiff.Parse("diff --git a/cmd/gmd/root.go b/cmd/gmd/root.go\n--- a/cmd/gmd/root.go\n+++ b/cmd/gmd/root.go\n@@ -1 +1,2 @@\n-old\n+new\n+line\n")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := DiffOnly(&out, diff, true); err != nil {
		t.Fatal(err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out.String()), &document); err != nil {
		t.Fatal(err)
	}
	want := []string{"stats", "files", "diff", "truncated", "commit_rules"}
	if len(document) != len(want) {
		t.Fatalf("keys = %v", document)
	}
	for _, key := range want {
		if _, ok := document[key]; !ok {
			t.Errorf("missing key %q", key)
		}
	}
	var context DiffContext
	if err := json.Unmarshal([]byte(out.String()), &context); err != nil {
		t.Fatal(err)
	}
	if context.Stats.Added != 2 || context.Stats.Removed != 1 || len(context.Files) != 1 || context.Files[0] != "cmd/gmd/root.go" || context.Truncated || context.CommitRules.Format != "type(scope): Subject\\n\\n- Imperative bullet (max 5, no trailing period)" {
		t.Fatalf("context = %#v", context)
	}
}

func TestDryRunOutputIsFormattedText(t *testing.T) {
	var b strings.Builder
	err := DryRun(&b, DryRunPlan{Mode: "llm", Provider: "local", Model: "test-model", Output: "discord", FilesChanged: 1, Files: []string{"a.go"}, Added: 2, Removed: 1})
	if err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{"[DRY RUN]", "Mode: llm", "Provider: local", "Model: test-model", "Target output: discord", "Changes: +2/-1 across 1 files", "  - a.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q missing %q", got, want)
		}
	}
	if json.Valid([]byte(got)) {
		t.Fatalf("dry-run output unexpectedly JSON: %q", got)
	}
}

func TestCommitAndSummaryOnlyOutput(t *testing.T) {
	r := llm.Result{Commit: "feat(core): Add path\n\n- Add file", Summary: "Adds a file"}
	var commit, summary strings.Builder
	if err := CommitOnly(&commit, r); err != nil {
		t.Fatal(err)
	}
	if got, want := commit.String(), r.Commit+"\n"; got != want {
		t.Fatalf("commit output = %q, want %q", got, want)
	}
	if err := SummaryOnly(&summary, r); err != nil {
		t.Fatal(err)
	}
	if got, want := summary.String(), r.Summary+"\n"; got != want {
		t.Fatalf("summary output = %q, want %q", got, want)
	}
}

func TestDiscordEmbedPayload(t *testing.T) {
	commit := "feat(core): " + strings.Repeat("very long subject ", 20) + "\n\n- Add path\n- Fix bug"
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Embeds []struct {
				Title, Description string
				Fields             []struct{ Name, Value string }
			} `json:"embeds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		if len(body.Embeds) != 1 || len([]rune(body.Embeds[0].Title)) > 256 || !strings.HasPrefix(body.Embeds[0].Title, "feat(core):") || body.Embeds[0].Description != "Fixes it" {
			t.Errorf("payload = %#v", body)
		}
		if len(body.Embeds[0].Fields) != 2 || body.Embeds[0].Fields[0].Name != "Commit" || !strings.Contains(body.Embeds[0].Fields[0].Value, "- Add path") || body.Embeds[0].Fields[1].Name != "Changes" {
			t.Errorf("fields = %#v", body.Embeds[0].Fields)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	err := (Discord{WebhookURL: "http://mock", Client: client}).Send(context.Background(), llm.Result{Commit: commit, Summary: "Fixes it"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDiscordSplitModesAndSenderFooter(t *testing.T) {
	for _, tc := range []struct {
		name, only, sender, wantTitle, wantDescription, wantFooter string
		wantFields                                                 []string
	}{
		{name: "full", sender: " Alice ", wantTitle: "feat(core): Add path", wantDescription: "Adds a file", wantFooter: "Requested by Alice", wantFields: []string{"Commit", "Changes"}},
		{name: "commit", only: "commit", sender: "Alice", wantTitle: "feat(core): Add path", wantFooter: "Requested by Alice", wantFields: []string{"Commit", "Changes"}},
		{name: "summary", only: "summary", wantTitle: "Diff Summary", wantDescription: "Adds a file", wantFooter: "Requested by anonymous", wantFields: []string{"Changes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				var payload struct {
					Embeds []struct {
						Title       string `json:"title"`
						Description string `json:"description"`
						Fields      []struct{ Name, Value string }
						Footer      struct {
							Text string `json:"text"`
						}
					} `json:"embeds"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					return nil, err
				}
				if len(payload.Embeds) != 1 {
					t.Errorf("embeds = %#v", payload.Embeds)
					return nil, fmt.Errorf("expected one embed")
				}
				embed := payload.Embeds[0]
				if embed.Title != tc.wantTitle || embed.Description != tc.wantDescription || embed.Footer.Text != tc.wantFooter {
					t.Errorf("embed title=%q description=%q footer=%q", embed.Title, embed.Description, embed.Footer.Text)
				}
				if len(embed.Fields) != len(tc.wantFields) {
					t.Errorf("fields = %#v", embed.Fields)
				} else {
					for i, name := range tc.wantFields {
						if embed.Fields[i].Name != name {
							t.Errorf("field %d name = %q, want %q", i, embed.Fields[i].Name, name)
						}
					}
				}
				return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			})}
			err := (Discord{WebhookURL: "http://mock", Client: client, Only: tc.only, Sender: tc.sender}).Send(context.Background(), llm.Result{Commit: "feat(core): Add path", Summary: "Adds a file"})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDiscordErrorIncludesResponseSnippet(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader("invalid embed title")), Header: make(http.Header)}, nil
	})}
	err := (Discord{WebhookURL: "http://mock", Client: client}).Send(context.Background(), llm.Result{Commit: "Fix: issue", Summary: "Fixes it"})
	if err == nil || !strings.Contains(err.Error(), "HTTP 400") || !strings.Contains(err.Error(), "invalid embed title") {
		t.Fatalf("error = %v", err)
	}
}

func TestBotRelayChunksAndRetries429(t *testing.T) {
	var bodies []string
	var delays []time.Duration
	chunkAttempts := 0
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost && r.URL.Query().Get("wait") == "true" {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"msg1"}`)), Header: make(http.Header)}, nil
		}
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/messages/msg1") {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		var body struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		chunkAttempts++
		if chunkAttempts == 1 {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader(`{"retry_after":0.001}`)), Header: make(http.Header)}, nil
		}
		bodies = append(bodies, body.Content)
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	relay := BotRelay{WebhookURL: "http://mock", Sender: "alice", SessionID: func() string { return "deadbeef" }, Client: client, Sleep: func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil }}
	diff := strings.Repeat("x", 4001)
	if err := relay.Send(context.Background(), diff); err != nil {
		t.Fatal(err)
	}
	if chunkAttempts != 5 || len(bodies) != 4 || len(bodies[0]) > 1980 || len(bodies[1]) > 1980 || len(bodies[2]) > 1980 || bodies[3] != EndOfDiffMarker+"deadbeef>>>" {
		t.Fatalf("attempts=%d bodies=%q", chunkAttempts, bodies)
	}
	for _, body := range bodies[:3] {
		if !strings.HasPrefix(body, "<<<GMD_CHUNK:deadbeef:alice>>>\n") {
			t.Fatalf("chunk missing session header: %q", body)
		}
	}
	if len(delays) != 5 || delays[0] != botPingWait || delays[1] != time.Millisecond || delays[2] != time.Second || delays[3] != time.Second || delays[4] != time.Second {
		t.Fatalf("delays = %v", delays)
	}
}

func TestBotRelayAbortsAndCleansUpWhenBotOffline(t *testing.T) {
	var chunks, deletes int
	var delays []time.Duration
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodPost && r.URL.Query().Get("wait") == "true":
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"msg1"}`)), Header: make(http.Header)}, nil
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/messages/msg1"):
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"msg1"}`)), Header: make(http.Header)}, nil
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/messages/msg1"):
			deletes++
			return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		case r.Method == http.MethodPost:
			chunks++
			return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		default:
			return nil, fmt.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
	})}
	relay := BotRelay{WebhookURL: "http://mock/webhook?thread_id=42", SessionID: func() string { return "deadbeef" }, Client: client, Sleep: func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil }}
	err := relay.Send(context.Background(), "diff")
	if err == nil || !strings.Contains(err.Error(), "gmd-bot") {
		t.Fatalf("Send error = %v", err)
	}
	if chunks != 0 || deletes != 1 {
		t.Fatalf("chunks=%d deletes=%d", chunks, deletes)
	}
	if len(delays) != 1 || delays[0] != botPingWait {
		t.Fatalf("delays = %v", delays)
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
