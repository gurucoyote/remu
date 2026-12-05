package main

import (
	"fmt"
	"os"

	"github.com/gurucoyote/remu/internal/app"
)

func main() {
	if err := app.NewRootCmd().Execute(); err != nil {
		if msg := err.Error(); msg != "" {
			fmt.Fprintf(os.Stderr, "remu: %s\n", msg)
		}
		os.Exit(app.ExitCode(err))
	}
}
