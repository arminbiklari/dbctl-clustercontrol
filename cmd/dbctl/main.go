package main

import (
	"os"

	"github.com/wallex/dbctl/cmd/dbctl/root"
)

func main() {
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
