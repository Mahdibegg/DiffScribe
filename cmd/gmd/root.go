package main

import (
	"encoding/json"
	"fmt"

	"github.com/mahdi/DiffScribe/internal/config"
	gitdiff "github.com/mahdi/DiffScribe/internal/git"
	"github.com/mahdi/DiffScribe/internal/hardware"
	"github.com/mahdi/DiffScribe/internal/llm"
	"github.com/mahdi/DiffScribe/internal/output"
	"github.com/spf13/cobra"
)

func NewRootCommand() *cobra.Command {
	cfgStore := config.NewStore()
	var staged, stdin, jsonOutput, dryRun bool
	var mode, provider, model, out string
	root := &cobra.Command{Use: "gmd", Short: "Generate structured Git commit messages", SilenceUsage: true, RunE: func(cmd *cobra.Command, args []string) error {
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
		if mode == "llm" && out == "discord" && cfg.Discord.WebhookURL == "" {
			return fmt.Errorf("discord.webhook_url is required; configure it with: gmd config discord.webhook_url <url>")
		}
		if provider != "groq" && provider != "local" {
			return fmt.Errorf("invalid provider %q: expected groq or local", provider)
		}
		diff, err := gitdiff.Read(cmd.Context(), gitdiff.Options{Staged: staged, ReadStdin: stdin, Stdin: cmd.InOrStdin()})
		if err != nil {
			return err
		}
		if dryRun {
			if provider == "local" {
				hardware.WarnIfInsufficient(model)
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
			return (output.BotRelay{WebhookURL: cfg.Discord.WebhookURL, MaxChunkLength: cfg.Bot.MaxChunkLength, DelaySeconds: cfg.Bot.DelaySeconds}).Send(cmd.Context(), diff.RawBody)
		}
		var p llm.Provider
		if provider == "local" {
			hardware.WarnIfInsufficient(model)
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
