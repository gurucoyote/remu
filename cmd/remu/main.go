package main

import (
	"os"

	"github.com/gurucoyote/remu/internal/app"
)

func main() {
	args := app.ArgsForProgram(os.Args[0], os.Args[1:])
	os.Exit(app.Command(args, os.Stdin, os.Stdout, os.Stderr))
}
