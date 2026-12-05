package main

import (
	"log"

	"github.com/esar/tools/go/ptyshare/internal/app"
)

func main() {
	if err := app.NewRootCmd().Execute(); err != nil {
		log.Fatal(err)
	}
}
