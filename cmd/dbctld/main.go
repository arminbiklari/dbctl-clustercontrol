package main

import (
	"fmt"
	"os"

	"github.com/arminbiklari/dbctl-clustercontrol/cmd/dbctld/app"
)

func main() {
	if err := app.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
