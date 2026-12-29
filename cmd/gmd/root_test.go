package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahdibegg/go-mode-diffsum/internal/config"
	"github.com/spf13/cobra"
)

func writeTestConfig(t *testing.T, cfg config.Config) {
	t.Helper()

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", configPath)
}

func TestDryRunMakesNoHTTPRequests(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	config := `{"mode":{"default":"llm"},"output":{"default":"discord"},"llm":{"provider":"local","model":"test-model","local_url":"` + server.URL + `"},"discord":{"webhook_url":"` + server.URL + `"}}`
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", configPath)

	diff := "diff --git a/file.go b/file.go\n--- a/file.go\n+++ b/file.go\n@@ -1 +1,2 @@\n-old\n+new\n+line\n"
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--dry-run", "--json", "--stdin"})
	cmd.SetIn(strings.NewReader(diff))
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v (stderr: %s)", err, stderr.String())
	}
	if requests != 0 {
		t.Fatalf("dry run made %d HTTP requests", requests)
	}
	var plan struct {
		Mode         string   `json:"mode"`
		Provider     string   `json:"provider"`
		Model        string   `json:"model"`
		Output       string   `json:"output"`
		FilesChanged int      `json:"files_changed"`
		Files        []string `json:"files"`
		Added        int      `json:"added"`
		Removed      int      `json:"removed"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
		t.Fatalf("decode plan %q: %v", stdout.String(), err)
	}
	if plan.Mode != "llm" || plan.Provider != "local" || plan.Model != "test-model" || plan.Output != "discord" || plan.FilesChanged != 1 || len(plan.Files) != 1 || plan.Files[0] != "file.go" || plan.Added != 2 || plan.Removed != 1 {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestDiffOnlyJSONWorksWithoutConfigOrProviderKeys(t *testing.T) {
	t.Setenv("GMD_CONFIG_PATH", filepath.Join(t.TempDir(), "missing", "config.json"))
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	diff := "diff --git a/file.go b/file.go\n--- a/file.go\n+++ b/file.go\n@@ -1 +1,2 @@\n-old\n+new\n+line\n"
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--diff-only", "--json", "--stdin"})
	cmd.SetIn(strings.NewReader(diff))
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v (stderr: %s)", err, stderr.String())
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(stdout.Bytes(), &document); err != nil {
		t.Fatalf("decode output %q: %v", stdout.String(), err)
	}
	for _, key := range []string{"stats", "files", "diff", "truncated", "commit_rules"} {
		if _, ok := document[key]; !ok {
			t.Errorf("missing key %q in %v", key, document)
		}
	}
	if len(document) != 5 {
		t.Fatalf("top-level keys = %v", document)
	}
}

func TestDiffOnlyFlagConflicts(t *testing.T) {
	for _, args := range [][]string{
		{"--diff-only", "--commit-only"},
		{"--diff-only", "--summary-only"},
		{"--diff-only", "--mode", "bot"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			cmd := NewRootCommand()
			cmd.SetArgs(args)
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			if err := cmd.Execute(); err == nil {
				t.Fatalf("args %v unexpectedly succeeded", args)
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout on invalid flags = %q", stdout.String())
			}
		})
	}
}

func TestCommitOnlyAndSummaryOnlyOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"commit":"feat(core): Add path\n\n- Add file","summary":"Adds a file"}`}}}})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	config := `{"llm":{"provider":"local","model":"test-model","local_url":"` + server.URL + `"}}`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", path)
	diff := "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"
	for _, tc := range []struct{ flag, want string }{{"--commit-only", "feat(core): Add path\n\n- Add file\n"}, {"--summary-only", "Adds a file\n"}} {
		t.Run(tc.flag, func(t *testing.T) {
			cmd := NewRootCommand()
			cmd.SetArgs([]string{tc.flag, "--stdin"})
			cmd.SetIn(strings.NewReader(diff))
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("execute: %v (%s)", err, stderr.String())
			}
			if stdout.String() != tc.want {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tc.want)
			}
		})
	}
}

func TestCommitSummaryAndRefFlagConflicts(t *testing.T) {
	for _, args := range [][]string{
		{"--commit-only", "--summary-only"},
		{"--commit-only", "--json"},
		{"--summary-only", "--dry-run"},
		{"--commit-only", "--mode", "bot"},
		{"--ref", "HEAD", "--stdin"},
		{"--ref", "HEAD", "--staged"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			cmd := NewRootCommand()
			cmd.SetArgs(args)
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			if err := cmd.Execute(); err == nil {
				t.Fatalf("args %v unexpectedly succeeded", args)
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout on invalid flags = %q", stdout.String())
			}
		})
	}
}

func TestSplitOnlyDiscordOutput(t *testing.T) {
	var got []struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Fields      []struct {
			Name string `json:"name"`
		} `json:"fields"`
		Footer struct {
			Text string `json:"text"`
		} `json:"footer"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hook" {
			var payload struct {
				Embeds []struct {
					Title       string `json:"title"`
					Description string `json:"description"`
					Fields      []struct {
						Name string `json:"name"`
					} `json:"fields"`
					Footer struct {
						Text string `json:"text"`
					} `json:"footer"`
				} `json:"embeds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode webhook: %v", err)
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if len(payload.Embeds) != 1 {
				t.Errorf("embeds = %#v", payload.Embeds)
				http.Error(w, "bad embeds", http.StatusBadRequest)
				return
			}
			got = append(got, payload.Embeds[0])
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"commit":"feat(core): Add path\n\n- Add file","summary":"Adds a file"}`}}}})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	config := `{"user":{"discord_name":"Alice"},"llm":{"provider":"local","model":"test-model","local_url":"` + server.URL + `"},"discord":{"webhook_url":"` + server.URL + `/hook"}}`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", path)
	diff := "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"
	for _, tc := range []struct {
		flag, title, description string
		fields                   []string
	}{
		{"--summary-only", "Diff Summary", "Adds a file", []string{"Changes"}},
		{"--commit-only", "feat(core): Add path", "", []string{"Commit", "Changes"}},
	} {
		cmd := NewRootCommand()
		cmd.SetArgs([]string{tc.flag, "--output", "discord", "--stdin"})
		cmd.SetIn(strings.NewReader(diff))
		var stdout, stderr bytes.Buffer
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%s execute: %v (%s)", tc.flag, err, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("%s wrote stdout %q", tc.flag, stdout.String())
		}
		if len(got) != 1 {
			t.Fatalf("%s captured %d embeds", tc.flag, len(got))
		}
		embed := got[0]
		if embed.Title != tc.title || embed.Description != tc.description || embed.Footer.Text != "Requested by Alice" {
			t.Errorf("%s embed = %#v", tc.flag, embed)
		}
		if len(embed.Fields) != len(tc.fields) {
			t.Fatalf("%s fields = %#v", tc.flag, embed.Fields)
		}
		for i, name := range tc.fields {
			if embed.Fields[i].Name != name {
				t.Errorf("%s field %d = %q, want %q", tc.flag, i, embed.Fields[i].Name, name)
			}
		}
		got = got[:0]
	}
}

func TestFormatCommand(t *testing.T) {
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"format"})
	cmd.SetIn(strings.NewReader("FEAT(API): add endpoint.\n- first."))
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), "feat(api): Add endpoint\n\n- First\n"; got != want {
		t.Fatalf("format output = %q, want %q", got, want)
	}

	cmd = NewRootCommand()
	cmd.SetArgs([]string{"format"})
	cmd.SetIn(strings.NewReader(" \n"))
	stdout.Reset()
	cmd.SetOut(&stdout)
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "no commit message provided on stdin") {
		t.Fatalf("empty format error = %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("empty format wrote stdout %q", stdout.String())
	}
}

func TestDryRunDefaultsToFormattedText(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{"mode":{"default":"llm"},"output":{"default":"cli"},"llm":{"provider":"local","model":"test-model"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", configPath)
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--dry-run", "--stdin"})
	cmd.SetIn(strings.NewReader("diff --git a/file.go b/file.go\n--- a/file.go\n+++ b/file.go\n@@ -1 +1,2 @@\n-old\n+new\n+line\n"))
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	got := stdout.String()
	for _, want := range []string{"[DRY RUN]", "Mode: llm", "Provider: local", "Model: test-model", "Target output: cli", "Changes: +2/-1 across 1 files", "Changed files:", "  - file.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q missing %q", got, want)
		}
	}
	if json.Valid(stdout.Bytes()) {
		t.Fatalf("dry-run output unexpectedly JSON: %q", got)
	}
}

func TestOutputFlagOverridesConfiguredDefault(t *testing.T) {
	for _, tc := range []struct{ flag, configured, want string }{
		{"cli", "discord", "cli"}, {"discord", "cli", "discord"},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			config := `{"mode":{"default":"llm"},"output":{"default":"` + tc.configured + `"},"llm":{"provider":"local","model":"test-model"},"discord":{"webhook_url":"https://example.invalid/webhook"}}`
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GMD_CONFIG_PATH", path)
			cmd := NewRootCommand()
			cmd.SetArgs([]string{"--dry-run", "--json", "--stdin", "--output", tc.flag})
			cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			var plan struct {
				Output string `json:"output"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
				t.Fatal(err)
			}
			if plan.Output != tc.want {
				t.Fatalf("output = %q, want %q", plan.Output, tc.want)
			}
		})
	}
}

func TestDiscordOutputRequiresWebhookConfiguration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"commit":"fix: repair issue","summary":"Repair the issue"}`}}}})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "config.json")
	config := `{"mode":{"default":"llm"},"output":{"default":"cli"},"llm":{"provider":"local","model":"test-model","local_url":"` + server.URL + `"}}`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", path)
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--output", "discord", "--stdin"})
	cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	if err == nil || err != errConfigWarning || !strings.Contains(stderr.String(), "\x1b[31mWARNING: discord.webhook_url is not set") {
		t.Fatalf("error = %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("pre-flight failure wrote stdout: %q", stdout.String())
	}
}

func TestZeroConfigDryRunUsesLocalDefaultsAndWarnsOnStderr(t *testing.T) {
	t.Setenv("GMD_CONFIG_PATH", filepath.Join(t.TempDir(), "missing", "config.json"))
	t.Setenv("GROQ_API_KEY", "")
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--dry-run", "--json", "--stdin"})
	cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected pre-flight configuration error")
	}
	if stdout.Len() != 0 {
		t.Fatalf("pre-flight failure wrote stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "\x1b[31mWARNING: no local LLM model is set") || !strings.Contains(stderr.String(), "gmd config llm.model <model>") || !strings.Contains(stderr.String(), "--model <model>") {
		t.Fatalf("missing unset-model warning in stderr: %q", stderr.String())
	}
}

func TestDryRunDoesNotRequireWebhookOrProviderKey(t *testing.T) {
	t.Setenv("GMD_CONFIG_PATH", filepath.Join(t.TempDir(), "missing", "config.json"))
	t.Setenv("OPENAI_API_KEY", "test-key")
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{"llm":{"provider":"local","model":"test-model"},"discord":{"webhook_url":"https://example.invalid/hook","channel_id":"123"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", configPath)
	for _, args := range [][]string{{"--dry-run", "--output", "discord"}, {"--dry-run", "--provider", "openai"}, {"--dry-run", "--mode", "bot"}} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			cmd := NewRootCommand()
			cmd.SetArgs(append(args, "--json", "--stdin"))
			cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("execute: %v (stderr: %s)", err, stderr.String())
			}
			if !json.Valid(stdout.Bytes()) {
				t.Fatalf("invalid JSON output: %q", stdout.String())
			}
		})
	}
}

func TestLiveLocalUnsetModelBlocksBeforeJSONOrHTTP(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	configPath := filepath.Join(t.TempDir(), "config.json")
	config := `{"llm":{"provider":"local","model":"None","local_url":"` + server.URL + `"}}`
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", configPath)
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--json", "--stdin"})
	cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected pre-flight configuration error")
	}
	if stdout.Len() != 0 {
		t.Fatalf("pre-flight failure wrote stdout: %q", stdout.String())
	}
	if requests != 0 {
		t.Fatalf("pre-flight failure made %d HTTP requests", requests)
	}
	if !strings.Contains(stderr.String(), "\x1b[31mWARNING: no local LLM model is set") {
		t.Fatalf("missing warning in stderr: %q", stderr.String())
	}
}

func TestPreflightRejectsMissingLocalModelForLiveDryRunAndJSON(t *testing.T) {
	for _, tc := range []struct {
		name  string
		model string
		args  []string
	}{{"live-none", "None", []string{"--stdin"}}, {"dry-run-empty", "", []string{"--dry-run", "--stdin"}}, {"json-none", "None", []string{"--dry-run", "--json", "--stdin"}}} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			configPath := filepath.Join(t.TempDir(), "config.json")
			config := `{"mode":{"default":"llm"},"output":{"default":"cli"},"llm":{"provider":"local","model":"` + tc.model + `","local_url":"` + server.URL + `"}}`
			if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GMD_CONFIG_PATH", configPath)
			cmd := NewRootCommand()
			cmd.SetArgs(tc.args)
			cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			if err := cmd.Execute(); err == nil {
				t.Fatal("expected pre-flight configuration error")
			}
			if stdout.Len() != 0 || requests != 0 {
				t.Fatalf("stdout=%q HTTP requests=%d", stdout.String(), requests)
			}
			if !strings.HasPrefix(stderr.String(), "\x1b[31mWARNING:") {
				t.Fatalf("stderr = %q", stderr.String())
			}
		})
	}
}

func TestPreflightRejectsOpenAIWithoutAPIKeyForLiveAndDryRun(t *testing.T) {
	for _, args := range [][]string{{"--stdin"}, {"--dry-run", "--json", "--stdin"}} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			t.Setenv("OPENAI_API_KEY", "  ")
			configPath := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(configPath, []byte(`{"mode":{"default":"llm"},"output":{"default":"cli"},"llm":{"provider":"openai","model":"llama"}}`), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GMD_CONFIG_PATH", configPath)
			cmd := NewRootCommand()
			cmd.SetArgs(args)
			cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			if err := cmd.Execute(); err == nil {
				t.Fatal("expected pre-flight configuration error")
			}
			if stdout.Len() != 0 {
				t.Fatalf("pre-flight failure wrote stdout: %q", stdout.String())
			}
			if !strings.Contains(stderr.String(), "\x1b[31mWARNING: OPENAI_API_KEY is not set") {
				t.Fatalf("stderr = %q", stderr.String())
			}
		})
	}
}

func TestStagedAndStdinConflictFailsBeforeReadingInput(t *testing.T) {
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--staged", "--stdin"})
	cmd.SetIn(strings.NewReader("not a diff"))
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("execute error = %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestMissingLocalModelKeepsStdoutEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			http.Error(w, "model not found", http.StatusNotFound)
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"llama3:latest"},{"id":"qwen2.5"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	for _, jsonOutput := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%t", jsonOutput), func(t *testing.T) {
			cfg := config.Defaults()
			cfg.LLM.Model = "missing-model"
			cfg.LLM.LocalURL = server.URL
			writeTestConfig(t, cfg)
			args := []string{"--stdin"}
			if jsonOutput {
				args = append(args, "--json")
			}
			cmd := NewRootCommand()
			cmd.SetArgs(args)
			cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			err := cmd.Execute()
			if err == nil {
				t.Fatal("expected model-not-found error")
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout = %q", stdout.String())
			}
			for _, want := range []string{"llama3:latest", "qwen2.5", "ollama pull missing-model"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q missing %q", err.Error(), want)
				}
			}
		})
	}
}

func TestPreflightRejectsBotModeWithoutWebhook(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config string
		want   []string
	}{{"missing webhook", `{}`, []string{"discord.webhook_url"}}} {
		t.Run(tc.name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(configPath, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GMD_CONFIG_PATH", configPath)
			cmd := NewRootCommand()
			cmd.SetArgs([]string{"--mode", "bot", "--dry-run", "--json", "--stdin"})
			cmd.SetIn(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -0,0 +1 @@\n+x\n"))
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			if err := cmd.Execute(); err != errConfigWarning {
				t.Fatalf("execute error = %v", err)
			}
			if stdout.Len() != 0 {
				t.Fatalf("pre-flight failure wrote stdout: %q", stdout.String())
			}
			if !strings.HasPrefix(stderr.String(), "\x1b[31mWARNING:") || !strings.Contains(stderr.String(), "gmd config") {
				t.Fatalf("stderr = %q", stderr.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr.String(), want) {
					t.Fatalf("stderr = %q, missing %q", stderr.String(), want)
				}
			}
		})
	}
}

func TestValidateModeConfig(t *testing.T) {
	var stderr bytes.Buffer
	rt := runtimeConfig{
		mode:     modeLLM,
		provider: providerLocal,
		model:    "None",
	}

	err := validateModeConfig(&stderr, rt)
	if !errors.Is(err, errConfigWarning) {
		t.Fatalf("got error %v, want %v", err, errConfigWarning)
	}
	if !strings.Contains(stderr.String(), "\x1b[31mWARNING:") {
		t.Fatalf("stderr = %q, want red WARNING", stderr.String())
	}
}

func TestRejectsInvalidMode(t *testing.T) {
	tests := []struct {
		name       string
		configMode string
		args       []string
	}{
		{
			name:       "from config",
			configMode: "INVALID_MODE",
			args:       []string{},
		},
		{
			name:       "from flag",
			configMode: "llm",
			args:       []string{"--mode", "INVALID_MODE"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fmt.Sprintf(
				`{"mode":{"default":%q},"output":{"default":"cli"},"llm":{"provider":"local","model":"test-model","local_url":""},"discord":{"webhook_url":""}}`,
				tc.configMode,
			)
			configPath := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(configPath, []byte(cfg), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GMD_CONFIG_PATH", configPath)

			cmd := NewRootCommand()
			cmd.SetArgs(tc.args)
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)

			err := cmd.Execute()
			if err == nil {
				t.Fatalf("expected error for invalid mode, got nil")
			}
			if !strings.Contains(err.Error(), "invalid mode") || !strings.Contains(err.Error(), "INVALID_MODE") {
				t.Fatalf("err = %q, want message mentioning invalid mode and %q", err.Error(), "INVALID_MODE")
			}
			if stdout.Len() != 0 {
				t.Fatalf("expected empty stdout, got %q", stdout.String())
			}
		})
	}
}

func TestRejectsInvalidOutputLocation(t *testing.T) {
	tests := []struct {
		name       string
		configMode string
		provider   string
		output     string
		args       []string
	}{
		{
			name:       "from config",
			configMode: "llm",
			provider:   "local",
			output:     "INVALID_OUTPUT",
			args:       []string{},
		},
		{
			name:       "from flag",
			configMode: "llm",
			provider:   "local",
			output:     outputCLI,
			args:       []string{"--output", "INVALID_OUTPUT"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.Mode.Default = tc.configMode
			cfg.LLM.Provider = tc.provider
			cfg.LLM.Model = "test-model"
			cfg.Output.Default = tc.output
			writeTestConfig(t, cfg)

			cmd := NewRootCommand()
			cmd.SetArgs(tc.args)
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)

			err := cmd.Execute()
			if err == nil {
				t.Fatalf("expected error for invalid output, got nil")
			}
			if !strings.Contains(err.Error(), "invalid output") || !strings.Contains(err.Error(), "INVALID_OUTPUT") {
				t.Fatalf("err = %q, want message mentioning invalid output and %q", err.Error(), "INVALID_OUTPUT")
			}
			if stdout.Len() != 0 {
				t.Fatalf("expected empty stdout, got %q", stdout.String())
			}
		})
	}
}

func TestResolveRuntimeFlagPrecedence(t *testing.T) {
	tests := []struct {
		name       string
		mutateCfg  func(*config.Config)
		args       []string
		unflagged  func(*rootFlags)
		wantMode   string
		wantProv   string
		wantModel  string
		wantOutput string
		wantErr    string
	}{
		{
			name: "no flags keeps config values",
			mutateCfg: func(c *config.Config) {
				c.Mode.Default = "bot"
				c.LLM.Provider = "openai"
				c.LLM.Model = "cfg-model"
				c.Output.Default = "discord"
			},
			args:       []string{},
			wantMode:   "bot",
			wantProv:   "openai",
			wantModel:  "cfg-model",
			wantOutput: "discord",
		},
		{
			name: "all flags override config values",
			mutateCfg: func(c *config.Config) {
				c.Mode.Default = "llm"
				c.LLM.Provider = "local"
				c.LLM.Model = "cfg-model"
				c.Output.Default = "cli"
			},
			args: []string{
				"--mode", "bot",
				"--provider", "openai",
				"--model", "flag-model",
				"--output", "discord",
			},
			wantMode:   "bot",
			wantProv:   "openai",
			wantModel:  "flag-model",
			wantOutput: "discord",
		},
		{
			name: "partial flags override only changed fields",
			mutateCfg: func(c *config.Config) {
				c.Mode.Default = "llm"
				c.LLM.Provider = "local"
				c.LLM.Model = "cfg-model"
				c.Output.Default = "cli"
			},
			args:       []string{"--model", "flag-model", "--output", "discord"},
			wantMode:   "llm",
			wantProv:   "local",
			wantModel:  "flag-model",
			wantOutput: "discord",
		},
		{
			name: "explicit empty model flag overrides config",
			mutateCfg: func(c *config.Config) {
				c.Mode.Default = "llm"
				c.LLM.Provider = "local"
				c.LLM.Model = "cfg-model"
				c.Output.Default = "cli"
			},
			args:       []string{"--model", ""},
			wantMode:   "llm",
			wantProv:   "local",
			wantModel:  "",
			wantOutput: "cli",
		},
		{
			name: "unchanged flags ignore pre-populated rootFlags fields",
			mutateCfg: func(c *config.Config) {
				c.Mode.Default = "llm"
				c.LLM.Provider = "local"
				c.LLM.Model = "cfg-model"
				c.Output.Default = "cli"
			},
			args: []string{"--output", "discord"},
			unflagged: func(f *rootFlags) {
				f.mode = "bot"
				f.model = "stale-model"
			},
			wantMode:   "llm",
			wantProv:   "local",
			wantModel:  "cfg-model",
			wantOutput: "discord",
		},
		{
			name: "valid flag overrides invalid config value",
			mutateCfg: func(c *config.Config) {
				c.Mode.Default = "INVALID_MODE"
				c.LLM.Provider = "local"
				c.LLM.Model = "cfg-model"
				c.Output.Default = "cli"
			},
			args:       []string{"--mode", "bot"},
			wantMode:   "bot",
			wantProv:   "local",
			wantModel:  "cfg-model",
			wantOutput: "cli",
		},
		{
			name: "invalid flag overrides valid config and fails",
			mutateCfg: func(c *config.Config) {
				c.Mode.Default = "llm"
				c.LLM.Provider = "local"
				c.LLM.Model = "cfg-model"
				c.Output.Default = "cli"
			},
			args:    []string{"--output", "INVALID_OUTPUT"},
			wantErr: "invalid output",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Defaults()
			if tc.mutateCfg != nil {
				tc.mutateCfg(&cfg)
			}
			writeTestConfig(t, cfg)

			var flags rootFlags
			cmd := &cobra.Command{Use: "gmd"}
			cmd.Flags().StringVar(&flags.mode, "mode", "", "")
			cmd.Flags().StringVar(&flags.provider, "provider", "", "")
			cmd.Flags().StringVar(&flags.model, "model", "", "")
			cmd.Flags().StringVar(&flags.output, "output", "", "")
			if err := cmd.Flags().Parse(tc.args); err != nil {
				t.Fatalf("parse flags: %v", err)
			}
			if tc.unflagged != nil {
				tc.unflagged(&flags)
			}

			plan, err := resolveRuntime(cmd, config.NewStore(), flags)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveRuntime returned unexpected error: %v", err)
			}

			if plan.mode != tc.wantMode || plan.provider != tc.wantProv || plan.model != tc.wantModel || plan.output != tc.wantOutput {
				t.Fatalf(
					"plan = {mode:%q provider:%q model:%q output:%q}, want {mode:%q provider:%q model:%q output:%q}",
					plan.mode, plan.provider, plan.model, plan.output,
					tc.wantMode, tc.wantProv, tc.wantModel, tc.wantOutput,
				)
			}
		})
	}
}
