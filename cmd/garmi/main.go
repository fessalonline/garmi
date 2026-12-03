// Command garmi is the Garmi monorepo CLI.
package main

import (
	"os"

	"github.com/mfessal/garmi/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
