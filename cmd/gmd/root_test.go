package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"mode":{"default":"llm"},"output":{"default":"cli"},"llm":{"provider":"local","model":"test-model"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", path)
	cmd := NewRootCommand()
	cmd.SetArgs([]string{"--output", "discord"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "gmd config discord.webhook_url <url>") {
		t.Fatalf("error = %v", err)
	}
}
