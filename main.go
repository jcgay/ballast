package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jcgay/ballast/internal/dockerhost"
	"github.com/jcgay/ballast/internal/hostdisk"
	"github.com/jcgay/ballast/internal/tui"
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
	host := fs.String("host", "", "Docker daemon address")
	dockerContext := fs.String("context", "", "Docker context name")
	protect := fs.String("protect", "", "comma separated objects to protect")
	dataRootFlag := fs.String("data-root", "", "Docker data root, to resolve disk usage")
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
	ep, err := dockerhost.Resolve(dockerhost.Flags{Host: *host, Context: *dockerContext}, os.Getenv, dockerhost.ConfigDir(os.Getenv))
	if err != nil {
		fmt.Fprintf(stderr, "ballast: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fmt.Fprintf(stderr, "connecting to %s…\n", ep.Host) // the ping can wait 10 s; the TUI's alt screen hides this line
	cli, srv, err := dockerhost.Connect(ctx, ep)
	if err != nil {
		fmt.Fprintf(stderr, "ballast: %v\n", err)
		return 1
	}
	defer cli.Close()
	dataRoot := hostdisk.DataRoot(*dataRootFlag, srv.DockerRootDir, srv.ID, strings.HasPrefix(ep.Host, "unix://"))
	if _, err := tea.NewProgram(tui.New(cli, srv, usage.ParseProtect(*protect), dataRoot), tea.WithEnvironment(environ(os.Environ()))).Run(); err != nil {
		fmt.Fprintf(stderr, "ballast: %v\n", err)
		return 1
	}
	return 0
}

// environ turns any non-empty NO_COLOR into NO_COLOR=1, as no-color.org asks:
// colorprofile parses it with strconv.ParseBool, so NO_COLOR=yes kept colours.
func environ(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "NO_COLOR="); ok && v != "" {
			kv = "NO_COLOR=1"
		}
		out = append(out, kv)
	}
	return out
}
