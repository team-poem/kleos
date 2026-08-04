// Command kleos preserves the AI agent conversations behind your commits.
// Deeds vanish; the record endures.
package main

import (
	"fmt"
	"os"

	"github.com/team-poem/kleos/internal/cli"
)

func main() {
	if err := cli.Execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
