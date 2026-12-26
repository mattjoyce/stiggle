package main

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/mattjoyce/stiggle/internal/cli"
)

func main() {
	// Without this, a write to a closed stdout or stderr kills the program,
	// and the exit code can stop the writer's script.
	signal.Ignore(syscall.SIGPIPE)
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
