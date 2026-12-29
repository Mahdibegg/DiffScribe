package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	return &Store{Path: filepath.Join(t.TempDir(), "nested", "config.json")}
}

func TestDefaults(t *testing.T) {
	c := Defaults()
	if c.Mode.Default != "llm" || c.Output.Default != "cli" || c.LLM.Provider != "local" || c.LLM.Model != "None" || c.LLM.LocalURL != "http://localhost:11434" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestKeysForConfig(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Config)
		want []string
	}{
		{"llm local cli", func(*Config) {}, []string{"mode.default", "output.default", "llm.provider", "llm.model", "llm.local_url"}},
		{"llm custom discord", func(c *Config) { c.LLM.Provider = "custom"; c.Output.Default = "discord" }, []string{"mode.default", "output.default", "llm.provider", "llm.model", "llm.api_url", "discord.webhook_url", "user.discord_name"}},
		{"bot", func(c *Config) { c.Mode.Default = "bot" }, []string{"mode.default", "discord.webhook_url", "user.discord_name"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Defaults()
			tt.edit(&c)
			got := KeysForConfig(c)
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("KeysForConfig() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCorruptConfigIsNotOverwritten(t *testing.T) {
	s := testStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		t.Fatal(err)
	}
	const content = "{broken"
	if err := os.WriteFile(s.Path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := s.Load()
	if err == nil || !strings.Contains(err.Error(), "read config") {
		t.Fatalf("Load() error = %v", err)
	}
	if err := s.Set("user.discord_name", "changed"); err == nil {
		t.Fatal("Set() unexpectedly succeeded")
	}
	after, readErr := os.ReadFile(s.Path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(after) != content {
		t.Fatalf("config was overwritten: %q", after)
	}
}

func TestStoreGetSetUnsetAndJSON(t *testing.T) {
	s := testStore(t)
	if got, err := s.Get("mode.default"); err != nil || got != "llm" {
		t.Fatalf("default Get = %q, %v", got, err)
	}
	if err := s.Set("user.discord_name", "testuser"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("llm.api_url", "http://127.0.0.1:9000/v1/chat/completions"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get("llm.api_url"); err != nil || got != "http://127.0.0.1:9000/v1/chat/completions" {
		t.Fatalf("api_url = %q, %v", got, err)
	}
	if got, err := s.Get("user.discord_name"); err != nil || got != "testuser" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if err := s.Set("output.default", "discord"); err != nil {
		t.Fatal(err)
	}
	if err := s.Unset("output.default"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("output.default"); got != "cli" {
		t.Fatalf("unset value = %q", got)
	}
	b, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if _, err := os.Stat(s.Path); err != nil {
		t.Fatal(err)
	}
}

func TestListAndUnknownKeys(t *testing.T) {
	s := testStore(t)
	values, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != len(Keys()) {
		t.Fatalf("unexpected list: %#v", values)
	}
	if _, err := s.Get("bad.key"); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
		t.Fatalf("expected unknown-key error, got %v", err)
	}
	if err := s.Set("bad.key", "x"); err == nil {
		t.Fatal("expected unknown-key error")
	}
	if _, err := s.Get("discord.channel_id"); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
		t.Errorf("Get(discord.channel_id) error = %v", err)
	}
	if err := s.Set("discord.channel_id", "123"); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
		t.Errorf("Set(discord.channel_id) error = %v", err)
	}
	if err := s.Unset("discord.channel_id"); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
		t.Errorf("Unset(discord.channel_id) error = %v", err)
	}
	for _, key := range []string{"bot.max_chunk_length", "bot.delay_seconds"} {
		if _, err := s.Get(key); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
			t.Errorf("Get(%q) error = %v", key, err)
		}
		if err := s.Set(key, "1"); err == nil || !strings.Contains(err.Error(), "unknown configuration key") {
			t.Errorf("Set(%q) error = %v", key, err)
		}
	}
}

func TestNewStoreWithNonexistentConfigPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "nested", "config.json")
	s := &Store{Path: path}

	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("test config directory already exists: %v", err)
	}
	values, err := s.List()
	if err != nil {
		t.Fatalf("List() with missing config: %v", err)
	}
	if values["mode.default"] != "llm" || values["output.default"] != "cli" {
		t.Fatalf("List() returned unexpected defaults: %#v", values)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("List() unexpectedly created config file: %v", err)
	}

	if err := s.Set("user.discord_name", "testuser"); err != nil {
		t.Fatalf("Set() with missing config directory: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("config file was not created: %v", err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("config path is not a regular file: %s", info.Mode())
	}
}

func TestInvalidValues(t *testing.T) {
	s := testStore(t)
	for _, tc := range [][2]string{{"mode.default", "wrong"}, {"output.default", "wrong"}, {"llm.provider", "wrong"}} {
		if err := s.Set(tc[0], tc[1]); err == nil {
			t.Errorf("Set(%q, %q) succeeded", tc[0], tc[1])
		}
	}
}

func TestAtomicWriteLeavesValidConfig(t *testing.T) {
	s := testStore(t)
	if err := s.Set("llm.model", "model-x"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(s.Path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(s.Path) {
		t.Fatalf("temporary file remains: %v", entries)
	}
	if _, err := s.Load(); err != nil {
		t.Fatal(err)
	}
}
