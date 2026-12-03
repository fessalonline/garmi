// Command garmi is the Garmi monorepo CLI.
package main

import (
	"os"

	"github.com/fessalonline/garmi/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
