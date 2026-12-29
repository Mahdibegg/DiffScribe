package main

import (
	"fmt"
	"io"

	"github.com/Mahdibegg/go-mode-diffsum/internal/llm"
	"github.com/spf13/cobra"
)

func newFormatCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "format",
		Short:  "Normalize a commit message from stdin",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return err
			}
			formatted := llm.FormatCommit(string(raw))
			if formatted == "" {
				return fmt.Errorf("no commit message provided on stdin")
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), formatted)
			return err
		},
	}
}
