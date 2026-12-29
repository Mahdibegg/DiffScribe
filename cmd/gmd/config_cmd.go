package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Mahdibegg/go-mode-diffsum/internal/config"
	"github.com/spf13/cobra"
)

type configFlags struct{ list, unset, all, showSecrets, bot bool }

type configAction struct {
	list, all, showSecrets, bot bool
	key                         string
	value                       string
	unset                       bool
	hasValue                    bool
}

func newConfigCommand() *cobra.Command {
	var flags configFlags
	cmd := &cobra.Command{
		Use: "config KEY [VALUE]", Short: "Get or edit configuration", Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			action, err := resolveConfigAction(args, flags)
			if err != nil {
				return err
			}
			return runConfigAction(cmd.OutOrStdout(), config.NewStore(), action)
		},
	}
	cmd.Flags().BoolVar(&flags.list, "list", false, "List configuration values")
	cmd.Flags().BoolVar(&flags.unset, "unset", false, "Remove a configuration value")
	cmd.Flags().BoolVar(&flags.all, "all", false, "List all configuration values (requires --list)")
	cmd.Flags().BoolVar(&flags.showSecrets, "show-secrets", false, "Show secret values when listing configuration")
	cmd.Flags().BoolVar(&flags.bot, "bot", false, "List gmd-bot LLM settings and server environment status; in Docker, use the bot's mounted config")
	return cmd
}

func resolveConfigAction(args []string, flags configFlags) (configAction, error) {
	if flags.bot {
		if !flags.list {
			return configAction{}, fmt.Errorf("--bot can only be used with --list")
		}
		if flags.all {
			return configAction{}, fmt.Errorf("--bot cannot be combined with --all")
		}
		if flags.unset || len(args) != 0 {
			return configAction{}, fmt.Errorf("--bot cannot be combined with keys or --unset")
		}
	}
	if flags.list {
		if len(args) != 0 || flags.unset {
			return configAction{}, fmt.Errorf("--list cannot be combined with keys or --unset")
		}
		return configAction{list: true, all: flags.all, showSecrets: flags.showSecrets, bot: flags.bot}, nil
	}
	if flags.all || flags.showSecrets {
		return configAction{}, fmt.Errorf("--all and --show-secrets require --list")
	}
	if len(args) == 0 {
		return configAction{}, fmt.Errorf("provide a configuration key")
	}
	if flags.unset {
		if len(args) != 1 {
			return configAction{}, fmt.Errorf("--unset requires exactly one key")
		}
		return configAction{key: args[0], unset: true}, nil
	}
	if len(args) == 1 {
		return configAction{key: args[0]}, nil
	}
	return configAction{key: args[0], value: args[1], hasValue: true}, nil
}

func runConfigAction(out io.Writer, store *config.Store, action configAction) error {
	if action.list {
		cfg, err := store.Load()
		if err != nil {
			return err
		}
		if action.bot {
			return listBotConfig(out, cfg)
		}
		keys := config.KeysForConfig(cfg)
		if action.all {
			keys = config.Keys()
		}
		for _, key := range keys {
			value, err := store.Get(key)
			if err != nil {
				return err
			}
			if key == "discord.webhook_url" && !action.showSecrets && value != "" {
				value = maskWebhook(value)
			}
			if _, err := fmt.Fprintf(out, "%s=%s\n", key, value); err != nil {
				return err
			}
		}
		return nil
	}
	if action.unset {
		return store.Unset(action.key)
	}
	if action.hasValue {
		return store.Set(action.key, action.value)
	}
	value, err := store.Get(action.key)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, value)
	return err
}

func listBotConfig(out io.Writer, cfg config.Config) error {
	keys := []string{"llm.provider", "llm.model"}
	switch cfg.LLM.Provider {
	case "local":
		keys = append(keys, "llm.local_url")
	case "custom":
		keys = append(keys, "llm.api_url")
	}
	values := map[string]string{
		"llm.provider":  cfg.LLM.Provider,
		"llm.model":     cfg.LLM.Model,
		"llm.local_url": cfg.LLM.LocalURL,
		"llm.api_url":   cfg.LLM.APIURL,
	}
	for _, key := range keys {
		if _, err := fmt.Fprintf(out, "%s=%s\n", key, values[key]); err != nil {
			return err
		}
	}
	for _, key := range []string{"DISCORD_TOKEN", "DISCORD_CHANNEL_ID", apiKeyEnv(cfg.LLM.Provider)} {
		if key == "" {
			continue
		}
		state := "missing"
		if os.Getenv(key) != "" {
			state = "set"
		}
		if _, err := fmt.Fprintf(out, "env: %s (%s)\n", key, state); err != nil {
			return err
		}
	}
	return nil
}

func apiKeyEnv(provider string) string {
	switch provider {
	case "openai":
		return "OPENAI_API_KEY"
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "openrouter":
		return "OPENROUTER_API_KEY"
	case "custom":
		return "GMD_API_KEY"
	default:
		return ""
	}
}

func maskWebhook(value string) string {
	const prefixLength = 12
	if len(value) <= prefixLength {
		return "***"
	}
	return value[:prefixLength] + "/***"
}
