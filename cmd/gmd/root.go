package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Mahdibegg/go-mode-diffsum/internal/config"
	gitdiff "github.com/Mahdibegg/go-mode-diffsum/internal/git"
	"github.com/Mahdibegg/go-mode-diffsum/internal/hardware"
	"github.com/Mahdibegg/go-mode-diffsum/internal/llm"
	"github.com/Mahdibegg/go-mode-diffsum/internal/output"
	"github.com/spf13/cobra"
)

var version = "dev"

var errConfigWarning = errors.New("configuration warning")

const (
	modeLLM       = "llm"
	modeBot       = "bot"
	providerLocal = "local"
	outputCLI     = "cli"
	outputDiscord = "discord"
)

type rootFlags struct {
	staged, stdin, jsonOutput, dryRun  bool
	commitOnly, summaryOnly            bool
	diffOnly                           bool
	mode, provider, model, output, ref string
}

type runtimePlan struct {
	cfg                           config.Config
	mode, provider, model, output string
}

// runtimeConfig and validateModeConfig retain the package's existing test seam.
type runtimeConfig struct {
	cfg                        config.Config
	mode, provider, model, out string
}

func supportedModes() []string {
	return []string{modeLLM, modeBot}
}

func supportedOutputs() []string {
	return []string{outputCLI, outputDiscord}
}

func validateModeConfig(errOut io.Writer, rt runtimeConfig) error {
	return validateRuntime(
		errOut,
		runtimePlan{
			cfg:      rt.cfg,
			mode:     rt.mode,
			provider: rt.provider,
			model:    rt.model,
			output:   rt.out,
		},
	)
}

func NewRootCommand() *cobra.Command {
	store := config.NewStore()
	var flags rootFlags
	root := &cobra.Command{
		Use:           "gmd",
		Short:         "Generate structured Git commit messages",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if flags.diffOnly {
				if flags.commitOnly || flags.summaryOnly || (cmd.Flags().Changed("mode") && flags.mode == modeBot) {
					return fmt.Errorf("--diff-only cannot be combined with --commit-only, --summary-only, or --mode bot")
				}
				if flags.staged && flags.stdin {
					return fmt.Errorf("--staged and --stdin are mutually exclusive")
				}
				if flags.ref != "" && (flags.stdin || flags.staged) {
					return fmt.Errorf("--ref cannot be combined with --stdin or --staged")
				}
				diff, err := gitdiff.Read(cmd.Context(), gitdiff.Options{Staged: flags.staged, Ref: flags.ref, ReadStdin: flags.stdin, Stdin: cmd.InOrStdin()})
				if err != nil {
					return err
				}
				return output.DiffOnly(cmd.OutOrStdout(), diff, flags.jsonOutput)
			}
			if flags.staged && flags.stdin {
				return fmt.Errorf("--staged and --stdin are mutually exclusive")
			}
			if flags.ref != "" && (flags.stdin || flags.staged) {
				return fmt.Errorf("--ref cannot be combined with --stdin or --staged")
			}
			if flags.commitOnly && flags.summaryOnly {
				return fmt.Errorf("--commit-only and --summary-only are mutually exclusive")
			}
			// Define the plan and validate the full plan: models, modes, providers.
			plan, err := resolveRuntime(cmd, store, flags)
			if err != nil {
				return err
			}
			if flags.commitOnly || flags.summaryOnly {
				if flags.jsonOutput || flags.dryRun || plan.mode == modeBot {
					return fmt.Errorf("--commit-only and --summary-only require llm mode and cannot be combined with --json or --dry-run")
				}
			}

			if err := validateRuntime(cmd.ErrOrStderr(), plan); err != nil {
				return err
			}

			diff, err := gitdiff.Read(
				cmd.Context(),
				gitdiff.Options{
					Staged:    flags.staged,
					Ref:       flags.ref,
					ReadStdin: flags.stdin,
					Stdin:     cmd.InOrStdin(),
				},
			)
			if err != nil {
				return err
			}

			if flags.dryRun {
				return runDryRun(cmd.OutOrStdout(), cmd.ErrOrStderr(), plan, diff, flags.jsonOutput)
			}

			if plan.mode == modeBot {
				return runBotMode(cmd.Context(), plan, diff)
			}
			return runLLMMode(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), plan, diff, flags.jsonOutput, flags.commitOnly, flags.summaryOnly)
		},
	}
	root.InitDefaultVersionFlag()
	root.Flags().BoolVar(&flags.staged, "staged", false, "Analyze staged changes")
	root.Flags().BoolVar(&flags.stdin, "stdin", false, "Read a unified diff from stdin")
	root.Flags().StringVar(&flags.ref, "ref", "", "Analyze changes from a Git ref or ref range")
	root.Flags().StringVar(&flags.mode, "mode", "", "Execution mode: llm or bot")
	root.Flags().StringVar(&flags.provider, "provider", "", "LLM provider")
	root.Flags().StringVar(&flags.model, "model", "", "LLM model name")
	root.Flags().StringVar(&flags.output, "output", "", "Output: cli or discord")
	root.Flags().BoolVar(&flags.jsonOutput, "json", false, "Write machine-readable JSON")
	root.Flags().BoolVar(&flags.dryRun, "dry-run", false, "Show the generated payload without sending it")
	root.Flags().BoolVar(&flags.commitOnly, "commit-only", false, "Print only the generated commit message")
	root.Flags().BoolVar(&flags.summaryOnly, "summary-only", false, "Print only the generated summary")
	root.Flags().BoolVar(&flags.diffOnly, "diff-only", false, "Print diff context and commit rules for a host AI agent")
	root.AddCommand(newConfigCommand())
	root.AddCommand(newManCommand())
	root.AddCommand(newFormatCommand())
	return root
}

// Runtime plan building and validation

func resolveRuntime(cmd *cobra.Command, store *config.Store, flags rootFlags) (runtimePlan, error) {
	cfg, err := store.Load()
	if err != nil {
		return runtimePlan{}, err
	}
	plan := runtimePlan{cfg: cfg, mode: cfg.Mode.Default, provider: cfg.LLM.Provider, model: cfg.LLM.Model, output: cfg.Output.Default}
	resolvePlan(cmd, &plan, flags)
	return checkPlanSupported(plan)
}

func resolvePlan(cmd *cobra.Command, plan *runtimePlan, flags rootFlags) {
	if cmd.Flags().Changed("mode") {
		plan.mode = flags.mode
	}
	if cmd.Flags().Changed("provider") {
		plan.provider = flags.provider
	}
	if cmd.Flags().Changed("model") {
		plan.model = flags.model
	}
	if cmd.Flags().Changed("output") {
		plan.output = flags.output
	}
}

func checkPlanSupported(plan runtimePlan) (runtimePlan, error) {
	if !contains(supportedModes(), plan.mode) {
		return runtimePlan{}, fmt.Errorf("invalid mode %s: expected llm or bot", plan.mode)
	}
	if !contains(supportedOutputs(), plan.output) {
		return runtimePlan{}, fmt.Errorf("invalid output %q: expected cli or discord", plan.output)
	}
	if !contains(llm.SupportedProviders(), plan.provider) {
		return runtimePlan{}, fmt.Errorf("invalid provider %q: expected %s", plan.provider, strings.Join(llm.SupportedProviders(), " or "))
	}
	return plan, nil
}

func validateRuntime(errOut io.Writer, plan runtimePlan) error {
	if plan.mode == modeLLM {
		if msg := llm.ValidateProvider(providerConfig(plan)); msg != "" {
			return warnConfig(errOut, msg)
		}
		if plan.output == outputDiscord && strings.TrimSpace(plan.cfg.Discord.WebhookURL) == "" {
			return warnConfig(errOut, "discord.webhook_url is not set. Configure one with `gmd config discord.webhook_url <url>`.")
		}
		return nil
	}
	var missing []string
	if strings.TrimSpace(plan.cfg.Discord.WebhookURL) == "" {
		missing = append(missing, "discord.webhook_url (gmd config discord.webhook_url <url>)")
	}
	if len(missing) > 0 {
		return warnConfig(errOut, "bot mode requires "+strings.Join(missing, " and ")+".")
	}
	return nil
}

func providerConfig(plan runtimePlan) llm.ProviderConfig {
	return llm.ProviderConfig{Provider: plan.provider, Model: plan.model, LocalURL: plan.cfg.LLM.LocalURL, APIURL: plan.cfg.LLM.APIURL}
}

// Modes

func runDryRun(stdout, stderr io.Writer, plan runtimePlan, diff gitdiff.Diff, jsonOut bool) error {
	if plan.mode == modeLLM && plan.provider == providerLocal {
		hardware.Warn(stderr, plan.model, hardware.TotalRAM)
	}
	dry := output.DryRunPlan{Mode: plan.mode, Provider: plan.provider, Model: plan.model, Output: plan.output, FilesChanged: len(diff.Files), Files: diff.Files, Added: diff.Added, Removed: diff.Removed}
	if jsonOut {
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(struct {
			Mode         string   `json:"mode"`
			Provider     string   `json:"provider"`
			Model        string   `json:"model"`
			Output       string   `json:"output"`
			FilesChanged int      `json:"files_changed"`
			Files        []string `json:"files"`
			Added        int      `json:"added"`
			Removed      int      `json:"removed"`
		}{dry.Mode, dry.Provider, dry.Model, dry.Output, dry.FilesChanged, dry.Files, dry.Added, dry.Removed})
	}
	return output.DryRun(stdout, dry)
}

func runBotMode(ctx context.Context, plan runtimePlan, diff gitdiff.Diff) error {
	return (output.BotRelay{WebhookURL: plan.cfg.Discord.WebhookURL, Sender: plan.cfg.User.DiscordName}).Send(ctx, diff.RawBody)
}

func runLLMMode(ctx context.Context, stdout, stderr io.Writer, plan runtimePlan, diff gitdiff.Diff, jsonOut, commitOnly, summaryOnly bool) error {
	if plan.provider == providerLocal {
		hardware.Warn(stderr, plan.model, hardware.TotalRAM)
	}
	provider, err := llm.NewProvider(providerConfig(plan))
	if err != nil {
		return err
	}
	result, err := (llm.Analyzer{Provider: provider}).Analyze(ctx, diff)
	if err != nil {
		return err
	}
	if jsonOut {
		return output.JSON(stdout, result)
	}
	if plan.output == outputDiscord {
		only := ""
		if commitOnly {
			only = "commit"
		} else if summaryOnly {
			only = "summary"
		}
		return (output.Discord{WebhookURL: plan.cfg.Discord.WebhookURL, Sender: plan.cfg.User.DiscordName, Only: only}).Send(ctx, result)
	}
	if commitOnly {
		return output.CommitOnly(stdout, result)
	}
	if summaryOnly {
		return output.SummaryOnly(stdout, result)
	}
	return output.CLI(stdout, result)
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func warnConfig(w io.Writer, message string) error {
	fmt.Fprintf(w, "\x1b[31mWARNING: %s\x1b[0m\n", message)
	return errConfigWarning
}
