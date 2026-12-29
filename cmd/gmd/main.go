package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/Mahdibegg/go-mode-diffsum/internal/llm"
)

func main() {
	if err := NewRootCommand().Execute(); err != nil {
		if !errors.Is(err, errConfigWarning) {
			fmt.Fprintln(os.Stderr, llm.FormatCLIError(err))
		}
		os.Exit(1)
	}
}
