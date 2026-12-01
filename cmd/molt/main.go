// Command molt moves a developer environment to a new machine.
package main

import (
	"os"

	"github.com/leoemaxie/molt/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
