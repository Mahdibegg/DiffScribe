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
