package main

import (
	"fmt"

	"github.com/mahdi/DiffScribe/internal/config"
	"github.com/spf13/cobra"
)

type optsConfig struct {
	list, unset bool
}

func newConfigCommand() *cobra.Command {
	var opts optsConfig
	cmd := &cobra.Command{
		Use: "config <key> [value]", Short: "Get or edit configuration", Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runtimeResolve(cmd, args, &opts)
		},
	}
	cmd.Flags().BoolVar(&opts.list, "list", false, "List configuration values")
	cmd.Flags().BoolVar(&opts.unset, "unset", false, "Remove a configuration value")
	return cmd
}

func runtimeResolve(cmd *cobra.Command, args []string, opts *optsConfig) error {
	store := config.NewStore()
	if opts.list {
		if len(args) != 0 || opts.unset {
			return fmt.Errorf("--list cannot be combined with keys or --unset")
		}
		values, err := store.List()
		if err != nil {
			return err
		}
		for _, key := range config.Keys() {
			fmt.Fprintf(cmd.OutOrStdout(), "%s=%s\n", key, values[key])
		}
		return nil
	}
	if len(args) == 0 {
		return fmt.Errorf("provide a configuration key")
	}
	if opts.unset {
		if len(args) != 1 {
			return fmt.Errorf("--unset requires exactly one key")
		}
		return store.Unset(args[0])
	}
	if len(args) == 1 {
		value, err := store.Get(args[0])
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), value)
		return nil
	}
	return store.Set(args[0], args[1])
}
