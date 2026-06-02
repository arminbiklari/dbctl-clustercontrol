package main

import (
	"fmt"
	"os"

	"gitlab.ecoex.ir/a.biklari/dbctl/cmd/dbctld/app"
)

func main() {
	if err := app.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
