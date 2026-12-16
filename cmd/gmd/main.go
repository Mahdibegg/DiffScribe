package main

import (
	"errors"
	"fmt"
	"os"
)

func main() {
	if err := NewRootCommand().Execute(); err != nil {
		if !errors.Is(err, errConfigWarning) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}
