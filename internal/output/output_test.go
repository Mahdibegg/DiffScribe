package output

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mahdi/DiffScribe/internal/llm"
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

func TestDiscordEmbedPayload(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Embeds []struct{ Title, Description string } `json:"embeds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		if len(body.Embeds) != 1 || body.Embeds[0].Title != "Fix: issue" || body.Embeds[0].Description != "Fixes it" {
			t.Errorf("payload = %#v", body)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	err := (Discord{WebhookURL: "http://mock", Client: client}).Send(context.Background(), llm.Result{Commit: "Fix: issue", Summary: "Fixes it"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBotRelayChunksAndRetries429(t *testing.T) {
	var bodies []string
	attempts := 0
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		attempts++
		if attempts == 1 {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader(`{"retry_after":0.001}`)), Header: make(http.Header)}, nil
		}
		bodies = append(bodies, body.Content)
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	relay := BotRelay{WebhookURL: "http://mock", MaxChunkLength: 3, Client: client, Sleep: func(context.Context, time.Duration) error { return nil }}
	if err := relay.Send(context.Background(), "abcdefg"); err != nil {
		t.Fatal(err)
	}
	if attempts != 5 || len(bodies) != 4 || bodies[0] != "abc" || bodies[1] != "def" || bodies[2] != "g" || bodies[3] != EndOfDiffMarker {
		t.Fatalf("attempts=%d bodies=%q", attempts, bodies)
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
