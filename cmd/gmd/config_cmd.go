package main

import (
	"fmt"
	"io"

	"github.com/mahdi/DiffScribe/internal/config"
	"github.com/spf13/cobra"
)

type configFlags struct{ list, unset bool }

type configAction struct {
	list     bool
	key      string
	value    string
	unset    bool
	hasValue bool
}

func newConfigCommand() *cobra.Command {
	var flags configFlags
	cmd := &cobra.Command{
		Use: "config <key> [value]", Short: "Get or edit configuration", Args: cobra.MaximumNArgs(2),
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
	return cmd
}

func resolveConfigAction(args []string, flags configFlags) (configAction, error) {
	if flags.list {
		if len(args) != 0 || flags.unset {
			return configAction{}, fmt.Errorf("--list cannot be combined with keys or --unset")
		}
		return configAction{list: true}, nil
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
		values, err := store.List()
		if err != nil {
			return err
		}
		for _, key := range config.Keys() {
			if _, err := fmt.Fprintf(out, "%s=%s\n", key, values[key]); err != nil {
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
