package main

import (
	"os"

	"github.com/gurucoyote/remu/internal/app"
)

func main() {
	os.Exit(app.Command(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
