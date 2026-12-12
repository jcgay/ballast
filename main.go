package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ballast", flag.ContinueOnError)
	fs.SetOutput(stderr)
	showVersion := fs.Bool("version", false, "print the version and exit")
	// Declared now, used by later tasks.
	fs.String("host", "", "Docker daemon address")
	fs.String("context", "", "Docker context name")
	fs.String("protect", "", "comma separated objects to protect")
	fs.String("data-root", "", "Docker data root, to resolve disk usage")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stdout, "ballast %s\n", version)
		return 0
	}
	fmt.Fprintln(stderr, "ballast: not implemented yet")
	return 1
}
