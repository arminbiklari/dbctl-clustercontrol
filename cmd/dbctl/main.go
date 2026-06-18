package main

import (
	"os"

	"github.com/arminbiklari/dbctl-clustercontrol/cmd/dbctl/root"
)

func main() {
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
