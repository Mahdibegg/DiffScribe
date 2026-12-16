package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mahdi/DiffScribe/internal/config"
	gitdiff "github.com/mahdi/DiffScribe/internal/git"
	"github.com/mahdi/DiffScribe/internal/hardware"
	"github.com/mahdi/DiffScribe/internal/llm"
	"github.com/mahdi/DiffScribe/internal/output"
	"github.com/spf13/cobra"
)

var errConfigWarning = errors.New("configuration warning")

func NewRootCommand() *cobra.Command {
	cfgStore := config.NewStore()
	var staged, stdin, jsonOutput, dryRun bool
	var mode, provider, model, out string
	root := &cobra.Command{Use: "gmd", Short: "Generate structured Git commit messages", SilenceUsage: true, SilenceErrors: true, RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := cfgStore.Load()
		if err != nil {
			return err
		}
		if !cmd.Flags().Changed("mode") {
			mode = cfg.Mode.Default
		}
		if !cmd.Flags().Changed("provider") {
			provider = cfg.LLM.Provider
		}
		if !cmd.Flags().Changed("model") {
			model = cfg.LLM.Model
		}
		if !cmd.Flags().Changed("output") {
			out = cfg.Output.Default
		}
		if mode != "llm" && mode != "bot" {
			return fmt.Errorf("invalid mode %q: expected llm or bot", mode)
		}
		if out != "cli" && out != "discord" {
			return fmt.Errorf("invalid output %q: expected cli or discord", out)
		}
		if provider != "groq" && provider != "local" {
			return fmt.Errorf("invalid provider %q: expected groq or local", provider)
		}
		if err := validateModeConfig(cmd, cfg, mode, provider, model, out); err != nil {
			return err
		}
		diff, err := gitdiff.Read(cmd.Context(), gitdiff.Options{Staged: staged, ReadStdin: stdin, Stdin: cmd.InOrStdin()})
		if err != nil {
			return err
		}
		if dryRun {
			if mode == "llm" && provider == "local" {
				hardware.Warn(cmd.ErrOrStderr(), model, hardware.TotalRAM)
			}
			plan := struct {
				Mode         string   `json:"mode"`
				Provider     string   `json:"provider"`
				Model        string   `json:"model"`
				Output       string   `json:"output"`
				FilesChanged int      `json:"files_changed"`
				Files        []string `json:"files"`
				Added        int      `json:"added"`
				Removed      int      `json:"removed"`
			}{mode, provider, model, out, len(diff.Files), diff.Files, diff.Added, diff.Removed}
			if jsonOutput {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetEscapeHTML(false)
				return encoder.Encode(plan)
			}
			return output.DryRun(cmd.OutOrStdout(), output.DryRunPlan{Mode: mode, Provider: provider, Model: model, Output: out, FilesChanged: len(diff.Files), Files: diff.Files, Added: diff.Added, Removed: diff.Removed})
		}
		if mode == "bot" {
			return (output.BotRelay{WebhookURL: cfg.Discord.WebhookURL}).Send(cmd.Context(), diff.RawBody)
		}
		var p llm.Provider
		if provider == "local" {
			hardware.Warn(cmd.ErrOrStderr(), model, hardware.TotalRAM)
			p = &llm.Local{BaseURL: cfg.LLM.LocalURL, Model: model}
		} else {
			p = llm.NewGroq(model)
		}
		result, err := (llm.Analyzer{Provider: p}).Analyze(cmd.Context(), diff)
		if err != nil {
			return err
		}
		if jsonOutput {
			return output.JSON(cmd.OutOrStdout(), result)
		}
		if out == "discord" {
			if cfg.Discord.WebhookURL == "" {
				return fmt.Errorf("discord.webhook_url is required; configure it with: gmd config discord.webhook_url <url>")
			}
			return (output.Discord{WebhookURL: cfg.Discord.WebhookURL}).Send(cmd.Context(), result)
		}
		return output.CLI(cmd.OutOrStdout(), result)
	}}
	root.Flags().BoolVar(&staged, "staged", false, "Analyze staged changes")
	root.Flags().BoolVar(&stdin, "stdin", false, "Read a unified diff from stdin")
	root.Flags().StringVar(&mode, "mode", "", "Execution mode: llm or bot")
	root.Flags().StringVar(&provider, "provider", "", "LLM provider: groq or local")
	root.Flags().StringVar(&model, "model", "", "LLM model name")
	root.Flags().StringVar(&out, "output", "", "Output: cli or discord")
	root.Flags().BoolVar(&jsonOutput, "json", false, "Write machine-readable JSON")
	root.Flags().BoolVar(&dryRun, "dry-run", false, "Show the generated payload without sending it")
	root.AddCommand(newConfigCommand())
	root.AddCommand(newManCommand())
	return root
}

func validateModeConfig(cmd *cobra.Command, cfg config.Config, mode, provider, model, out string) error {
	model = strings.TrimSpace(model)
	if mode == "llm" {
		if provider == "local" && (model == "" || strings.EqualFold(model, "none")) {
			return warnConfig(cmd.ErrOrStderr(), "no local LLM model is set. Configure one with `gmd config llm.model <model>` or pass `--model <model>`.")
		}
		if provider == "groq" && strings.TrimSpace(os.Getenv("GROQ_API_KEY")) == "" {
			return warnConfig(cmd.ErrOrStderr(), "GROQ_API_KEY is not set. Export GROQ_API_KEY or switch to the local provider (`gmd config llm.provider local`).")
		}
		if out == "discord" && strings.TrimSpace(cfg.Discord.WebhookURL) == "" {
			return warnConfig(cmd.ErrOrStderr(), "discord.webhook_url is not set. Configure one with `gmd config discord.webhook_url <url>`.")
		}
		return nil
	}
	missing := make([]string, 0, 2)
	if strings.TrimSpace(cfg.Discord.WebhookURL) == "" {
		missing = append(missing, "discord.webhook_url (gmd config discord.webhook_url <url>)")
	}
	if strings.TrimSpace(cfg.Discord.ChannelID) == "" {
		missing = append(missing, "discord.channel_id (gmd config discord.channel_id <id>)")
	}
	if len(missing) > 0 {
		return warnConfig(cmd.ErrOrStderr(), "bot mode requires "+strings.Join(missing, " and ")+".")
	}
	return nil
}

func warnConfig(w io.Writer, message string) error {
	fmt.Fprintf(w, "\x1b[31mWARNING: %s\x1b[0m\n", message)
	return errConfigWarning
}
