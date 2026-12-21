package main

import (
	"os"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], nil))
}
