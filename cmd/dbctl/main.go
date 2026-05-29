package main

import (
	"os"

	"gitlab.ecoex.ir/a.biklari/dbctl/cmd/dbctl/root"
)

func main() {
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
