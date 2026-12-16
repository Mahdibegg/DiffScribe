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

const (
	modeLLM = "llm"
	modeBot = "bot"

	providerLocal = "local"
	providerGroq  = "groq"

	outputCLI     = "cli"
	outputDiscord = "discord"
)

type optsRoot struct {
	staged, stdin, jsonOutput, dryRun bool
}

type runtimeConfig struct {
	cfg      config.Config
	mode     string
	provider string
	model    string
	out      string
}

func NewRootCommand() *cobra.Command {
	cfgStore := config.NewStore()
	var cliOptions optsRoot
	var rt runtimeConfig
	root := &cobra.Command{
		Use:           "gmd",
		Short:         "Generate structured Git commit messages",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return resolveRuntime(cmd, cfgStore, &cliOptions, &rt)
		},
	}
	root.Flags().BoolVar(&cliOptions.staged, "staged", false, "Analyze staged changes")
	root.Flags().BoolVar(&cliOptions.stdin, "stdin", false, "Read a unified diff from stdin")
	root.Flags().StringVar(&rt.mode, "mode", "", "Execution mode: llm or bot")
	root.Flags().StringVar(&rt.provider, "provider", "", "LLM provider: groq or local")
	root.Flags().StringVar(&rt.model, "model", "", "LLM model name")
	root.Flags().StringVar(&rt.out, "output", "", "Output: cli or discord")
	root.Flags().BoolVar(&cliOptions.jsonOutput, "json", false, "Write machine-readable JSON")
	root.Flags().BoolVar(&cliOptions.dryRun, "dry-run", false, "Show the generated payload without sending it")
	root.AddCommand(newConfigCommand())
	root.AddCommand(newManCommand())
	return root
}

func resolveRuntime(
	cmd *cobra.Command,
	cfgStore *config.Store,
	cliOptions *optsRoot,
	rt *runtimeConfig,
) error {
	cfg, err := cfgStore.Load()
	if err != nil {
		return err
	}
	rt.cfg = cfg
	if !cmd.Flags().Changed("mode") {
		rt.mode = rt.cfg.Mode.Default
	}
	if !cmd.Flags().Changed("provider") {
		rt.provider = rt.cfg.LLM.Provider
	}
	if !cmd.Flags().Changed("model") {
		rt.model = rt.cfg.LLM.Model
	}
	if !cmd.Flags().Changed("output") {
		rt.out = rt.cfg.Output.Default
	}
	if rt.mode != "llm" && rt.mode != "bot" {
		return fmt.Errorf("invalid mode %q: expected llm or bot", rt.mode)
	}
	if rt.out != "cli" && rt.out != "discord" {
		return fmt.Errorf("invalid output %q: expected cli or discord", rt.out)
	}
	if rt.provider != "groq" && rt.provider != "local" {
		return fmt.Errorf("invalid provider %q: expected groq or local", rt.provider)
	}
	if err := validateModeConfig(cmd.ErrOrStderr(), *rt); err != nil {
		return err
	}
	diff, err := gitdiff.Read(
		cmd.Context(),
		gitdiff.Options{Staged: cliOptions.staged, ReadStdin: cliOptions.stdin, Stdin: cmd.InOrStdin()},
	)
	if err != nil {
		return err
	}
	if cliOptions.dryRun {
		if rt.mode == "llm" && rt.provider == "local" {
			hardware.Warn(cmd.ErrOrStderr(), rt.model, hardware.TotalRAM)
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
		}{rt.mode,
			rt.provider,
			rt.model,
			rt.out,
			len(diff.Files),
			diff.Files,
			diff.Added,
			diff.Removed,
		}
		if cliOptions.jsonOutput {
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetEscapeHTML(false)
			return encoder.Encode(plan)
		}
		return output.DryRun(
			cmd.OutOrStdout(),
			output.DryRunPlan{
				Mode:         rt.mode,
				Provider:     rt.provider,
				Model:        rt.model,
				Output:       rt.out,
				FilesChanged: len(diff.Files),
				Files:        diff.Files,
				Added:        diff.Added,
				Removed:      diff.Removed,
			},
		)
	}

	// Route plan to discord to chunk buffer and process through the bot
	if rt.mode == "bot" {
		return (output.BotRelay{WebhookURL: rt.cfg.Discord.WebhookURL}).Send(cmd.Context(), diff.RawBody)
	}

	// Route plan to cli parse plan
	var p llm.Provider
	if rt.provider == "local" {
		hardware.Warn(cmd.ErrOrStderr(), rt.model, hardware.TotalRAM)
		p = &llm.Local{BaseURL: rt.cfg.LLM.LocalURL, Model: rt.model}
	} else {
		p = llm.NewGroq(rt.model)
	}
	result, err := (llm.Analyzer{Provider: p}).Analyze(cmd.Context(), diff)
	if err != nil {
		return err
	}

	// Route to different output locations
	if cliOptions.jsonOutput {
		return output.JSON(cmd.OutOrStdout(), result)
	}
	if rt.out == "discord" {
		if rt.cfg.Discord.WebhookURL == "" {
			return fmt.Errorf("discord.webhook_url is required; configure it with: gmd config discord.webhook_url <url>")
		}
		return (output.Discord{WebhookURL: rt.cfg.Discord.WebhookURL}).Send(cmd.Context(), result)
	}

	return output.CLI(cmd.OutOrStdout(), result)
}

func validateModeConfig(errOut io.Writer, rt runtimeConfig) error {
	model := strings.TrimSpace(rt.model)

	switch rt.mode {
	case modeLLM:
		if rt.provider == providerLocal && (model == "" || strings.EqualFold(model, "none")) {
			return warnConfig(errOut, "no local LLM model is set. Configure one with `gmd config llm.model <model>` or pass `--model <model>`.")
		}
		if rt.provider == providerGroq && strings.TrimSpace(os.Getenv("GROQ_API_KEY")) == "" {
			return warnConfig(errOut, "GROQ_API_KEY is not set. Export GROQ_API_KEY or switch to the local provider (`gmd config llm.provider local`).")
		}
		if rt.out == outputDiscord && strings.TrimSpace(rt.cfg.Discord.WebhookURL) == "" {
			return warnConfig(errOut, "discord.webhook_url is not set. Configure one with `gmd config discord.webhook_url <url>`.")
		}
		return nil

	case modeBot:
		var missing []string
		if strings.TrimSpace(rt.cfg.Discord.WebhookURL) == "" {
			missing = append(missing, "discord.webhook_url (gmd config discord.webhook_url <url>)")
		}
		if strings.TrimSpace(rt.cfg.Discord.ChannelID) == "" {
			missing = append(missing, "discord.channel_id (gmd config discord.channel_id <id>)")
		}
		if len(missing) > 0 {
			return warnConfig(errOut, "bot mode requires "+strings.Join(missing, " and ")+".")
		}
		return nil

	default:
		return fmt.Errorf("invalid mode %q: expected %s or %s", rt.mode, modeLLM, modeBot)
	}
}

func warnConfig(w io.Writer, message string) error {
	fmt.Fprintf(w, "\x1b[31mWARNING: %s\x1b[0m\n", message)
	return errConfigWarning
}
