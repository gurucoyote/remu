package main

import (
	"log"

	"github.com/gurucoyote/remu/internal/app"
)

func main() {
	if err := app.NewRootCmd().Execute(); err != nil {
		log.Fatal(err)
	}
}
