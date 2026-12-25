package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mahdi/DiffScribe/internal/config"
)

func runConfigCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := NewRootCommand()
	cmd.SetArgs(append([]string{"config"}, args...))
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.Execute()
	return out.String(), err
}

func TestConfigListModeAndProviderFiltering(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want []string
		omit []string
	}{
		{"local", `{"mode":{"default":"llm"},"output":{"default":"cli"},"llm":{"provider":"local","model":"m","local_url":"http://local"}}`, []string{"mode.default=llm", "llm.local_url=http://local"}, []string{"llm.api_url", "discord.webhook_url"}},
		{"custom discord", `{"mode":{"default":"llm"},"output":{"default":"discord"},"llm":{"provider":"custom","model":"m","api_url":"http://custom"},"discord":{"webhook_url":"https://discord.invalid/secret"}}`, []string{"llm.api_url=http://custom", "discord.webhook_url=https://disc/***"}, []string{"llm.local_url", "discord.channel_id"}},
		{"bot", `{"mode":{"default":"bot"},"discord":{"channel_id":"123","webhook_url":"https://discord.invalid/secret"}}`, []string{"discord.webhook_url=https://disc/***", "user.discord_name="}, []string{"output.default", "llm.provider", "llm.local_url", "discord.channel_id"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.json), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GMD_CONFIG_PATH", path)
			got, err := runConfigCLI(t, "--list")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("list %q missing %q", got, want)
				}
			}
			for _, omit := range tc.omit {
				if strings.Contains(got, omit) {
					t.Errorf("list %q unexpectedly contains %q", got, omit)
				}
			}
			if strings.Contains(got, "/secret") {
				t.Fatalf("webhook secret exposed: %q", got)
			}
		})
	}
}

func TestConfigListAllAndShowSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	store := &config.Store{Path: path}
	if err := store.Set("output.default", "discord"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("discord.webhook_url", "https://discord.invalid/secret-token"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GMD_CONFIG_PATH", path)
	got, err := runConfigCLI(t, "--list", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, "=") != len(config.Keys()) || strings.Contains(got, "secret-token") {
		t.Fatalf("--all output = %q", got)
	}
	got, err = runConfigCLI(t, "--list", "--show-secrets")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "https://discord.invalid/secret-token") {
		t.Fatalf("show-secrets output = %q", got)
	}
	got, err = runConfigCLI(t, "discord.webhook_url")
	if err != nil || !strings.Contains(got, "secret-token") {
		t.Fatalf("single-key get = %q, %v", got, err)
	}
}

func TestConfigGetSetUnsetAndInvalidFlagCombinations(t *testing.T) {
	t.Setenv("GMD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	if _, err := runConfigCLI(t, "discord.channel_id"); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
		t.Fatalf("channel ID get error = %v", err)
	}
	if _, err := runConfigCLI(t, "discord.channel_id", "123"); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
		t.Fatalf("channel ID set error = %v", err)
	}
	if _, err := runConfigCLI(t, "user.discord_name", "alice"); err != nil {
		t.Fatal(err)
	}
	got, err := runConfigCLI(t, "user.discord_name")
	if err != nil || strings.TrimSpace(got) != "alice" {
		t.Fatalf("get = %q, %v", got, err)
	}
	if _, err := runConfigCLI(t, "--unset", "user.discord_name"); err != nil {
		t.Fatal(err)
	}
	got, err = runConfigCLI(t, "user.discord_name")
	if err != nil || strings.TrimSpace(got) != "" {
		t.Fatalf("unset value = %q, %v", got, err)
	}
	for _, args := range [][]string{{"--list", "user.discord_name"}, {"--list", "--unset", "user.discord_name"}, {"--all"}, {"--show-secrets"}, {"--list", "--all", "--show-secrets", "user.discord_name"}} {
		if _, err := runConfigCLI(t, args...); err == nil {
			t.Errorf("config %v unexpectedly succeeded", args)
		}
	}
}
