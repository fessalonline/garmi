// Command garmi is the Garmi monorepo CLI.
package main

import (
	"os"

	"garmi.dev/garmi/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
