package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jcgay/ballast/internal/dockerhost"
	"github.com/jcgay/ballast/internal/usage"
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
	host := fs.String("host", "", "Docker daemon address")
	dockerContext := fs.String("context", "", "Docker context name")
	protect := fs.String("protect", "", "comma separated objects to protect")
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
	_ = usage.ParseProtect(*protect) // wired into the TUI later
	ep, err := dockerhost.Resolve(dockerhost.Flags{Host: *host, Context: *dockerContext}, os.Getenv, dockerhost.ConfigDir(os.Getenv))
	if err != nil {
		fmt.Fprintf(stderr, "ballast: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cli, _, err := dockerhost.Connect(ctx, ep)
	if err != nil {
		fmt.Fprintf(stderr, "ballast: %v\n", err)
		return 1
	}
	defer cli.Close()
	fmt.Fprintln(stderr, "ballast: not implemented yet")
	return 1
}
