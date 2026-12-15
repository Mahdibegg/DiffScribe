package main

import (
	"fmt"

	"github.com/mahdi/DiffScribe/internal/config"
	"github.com/spf13/cobra"
)

func NewRootCommand() *cobra.Command {
	root := &cobra.Command{Use: "gmd", Short: "Generate structured Git commit messages"}
	root.AddCommand(newConfigCommand())
	return root
}

func newConfigCommand() *cobra.Command {
	var list, unset bool
	cmd := &cobra.Command{
		Use: "config <key> [value]", Short: "Get or edit configuration", Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			store := config.NewStore()
			if list {
				if len(args) != 0 || unset {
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
			if unset {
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
		},
	}
	cmd.Flags().BoolVar(&list, "list", false, "List configuration values")
	cmd.Flags().BoolVar(&unset, "unset", false, "Remove a configuration value")
	return cmd
}
