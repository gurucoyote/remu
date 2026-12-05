package main

import (
	"fmt"
	"os"

	"github.com/gurucoyote/remu/internal/app"
)

func main() {
	if err := app.NewRootCmd().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "remu: %v\n", err)
		os.Exit(app.ExitCode(err))
	}
}
