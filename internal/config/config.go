package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Mode struct {
		Default string `json:"default"`
	} `json:"mode"`
	Output struct {
		Default string `json:"default"`
	} `json:"output"`
	LLM struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		LocalURL string `json:"local_url"`
	} `json:"llm"`
	Discord struct {
		WebhookURL string `json:"webhook_url"`
		ChannelID  string `json:"channel_id"`
	} `json:"discord"`
	User struct {
		DiscordName string `json:"discord_name"`
	} `json:"user"`
	Bot struct {
		MaxChunkLength int `json:"max_chunk_length"`
		DelaySeconds   int `json:"delay_seconds"`
	} `json:"bot"`
}

func Defaults() Config {
	var c Config
	c.Mode.Default = "llm"
	c.Output.Default = "cli"
	c.LLM.Provider = "groq"
	c.LLM.Model = "openai/gpt-oss-20b"
	c.LLM.LocalURL = "http://localhost:11434"
	c.Bot.MaxChunkLength = 1980
	c.Bot.DelaySeconds = 1
	return c
}

func Keys() []string {
	return []string{"mode.default", "output.default", "llm.provider", "llm.model", "llm.local_url", "discord.webhook_url", "discord.channel_id", "user.discord_name", "bot.max_chunk_length", "bot.delay_seconds"}
}

type Store struct{ Path string }

func NewStore() *Store { return &Store{Path: ConfigPath()} }
func ConfigPath() string {
	if path := os.Getenv("GMD_CONFIG_PATH"); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "gmd", "config.json")
	}
	return filepath.Join(home, ".config", "gmd", "config.json")
}

func (s *Store) Load() (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("read config %s: %w", s.Path, err)
	}
	return c, nil
}

func (s *Store) Get(key string) (string, error) {
	if !known(key) {
		return "", fmt.Errorf("unknown configuration key %q", key)
	}
	c, err := s.Load()
	if err != nil {
		return "", err
	}
	return get(c, key), nil
}

func (s *Store) List() (map[string]string, error) {
	c, err := s.Load()
	if err != nil {
		return nil, err
	}
	r := make(map[string]string, len(Keys()))
	for _, k := range Keys() {
		r[k] = get(c, k)
	}
	return r, nil
}

func (s *Store) Set(key, value string) error {
	if !known(key) {
		return fmt.Errorf("unknown configuration key %q", key)
	}
	if err := validate(key, value); err != nil {
		return err
	}
	c, err := s.Load()
	if err != nil {
		return err
	}
	if err := assign(&c, key, value); err != nil {
		return err
	}
	return s.save(c)
}

func (s *Store) Unset(key string) error {
	if !known(key) {
		return fmt.Errorf("unknown configuration key %q", key)
	}
	c, err := s.Load()
	if err != nil {
		return err
	}
	d := Defaults()
	if err := assign(&c, key, get(d, key)); err != nil {
		return err
	}
	return s.save(c)
}

func (s *Store) save(c Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".config-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(append(data, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, s.Path); err != nil {
		return err
	}
	return nil
}

func known(key string) bool {
	for _, k := range Keys() {
		if key == k {
			return true
		}
	}
	return false
}
func validate(key, value string) error {
	switch key {
	case "mode.default":
		if value != "llm" && value != "bot" {
			return fmt.Errorf("invalid value %q for %s: expected llm or bot", value, key)
		}
	case "output.default":
		if value != "cli" && value != "discord" {
			return fmt.Errorf("invalid value %q for %s: expected cli or discord", value, key)
		}
	case "llm.provider":
		if value != "groq" && value != "local" {
			return fmt.Errorf("invalid value %q for %s: expected groq or local", value, key)
		}
	case "bot.max_chunk_length", "bot.delay_seconds":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid value %q for %s: expected a positive integer", value, key)
		}
	}
	return nil
}
func get(c Config, k string) string {
	switch k {
	case "mode.default":
		return c.Mode.Default
	case "output.default":
		return c.Output.Default
	case "llm.provider":
		return c.LLM.Provider
	case "llm.model":
		return c.LLM.Model
	case "llm.local_url":
		return c.LLM.LocalURL
	case "discord.webhook_url":
		return c.Discord.WebhookURL
	case "discord.channel_id":
		return c.Discord.ChannelID
	case "user.discord_name":
		return c.User.DiscordName
	case "bot.max_chunk_length":
		return strconv.Itoa(c.Bot.MaxChunkLength)
	case "bot.delay_seconds":
		return strconv.Itoa(c.Bot.DelaySeconds)
	default:
		return ""
	}
}
func assign(c *Config, k, v string) error {
	switch k {
	case "mode.default":
		c.Mode.Default = v
	case "output.default":
		c.Output.Default = v
	case "llm.provider":
		c.LLM.Provider = v
	case "llm.model":
		c.LLM.Model = v
	case "llm.local_url":
		c.LLM.LocalURL = v
	case "discord.webhook_url":
		c.Discord.WebhookURL = v
	case "discord.channel_id":
		c.Discord.ChannelID = v
	case "user.discord_name":
		c.User.DiscordName = v
	case "bot.max_chunk_length":
		n, _ := strconv.Atoi(v)
		c.Bot.MaxChunkLength = n
	case "bot.delay_seconds":
		n, _ := strconv.Atoi(v)
		c.Bot.DelaySeconds = n
	default:
		return fmt.Errorf("unknown configuration key %q", k)
	}
	return nil
}

func (c Config) String() string { b, _ := json.Marshal(c); return strings.TrimSpace(string(b)) }
