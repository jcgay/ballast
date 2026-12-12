package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/jcgay/ballast/internal/testdaemon"
)

func TestVersionFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"--version"}, &out, &errOut); code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %q)", code, errOut.String())
	}
	if got, want := out.String(), "ballast dev\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestRunUnknownContext(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("DOCKER_CONTEXT", "")
	var out, errOut bytes.Buffer
	if code := run([]string{"--context", "nope"}, &out, &errOut); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	got := errOut.String()
	if !strings.HasPrefix(got, `ballast: context "nope" not found`) || strings.Count(got, "\n") != 1 {
		t.Errorf("stderr = %q", got)
	}
}

// A paused daemon makes the ping wait up to 10 s: the user must see what
// ballast is waiting for.
func TestRunSaysWhatItConnectsTo(t *testing.T) {
	host := "tcp" + strings.TrimPrefix(testdaemon.New(t, "1.47", nil), "http") // no /version: the connection fails after the ping
	var out, errOut bytes.Buffer
	if code := run([]string{"--host", host}, &out, &errOut); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if want := "connecting to " + host + "…\n"; !strings.HasPrefix(errOut.String(), want) {
		t.Errorf("stderr = %q, want it to start with %q", errOut.String(), want)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestEnvironNoColor(t *testing.T) {
	got := environ([]string{"TERM=xterm", "NO_COLOR=yes"})
	if !slices.Equal(got, []string{"TERM=xterm", "NO_COLOR=1"}) {
		t.Errorf("got %q", got)
	}
	got = environ([]string{"NO_COLOR="})
	if !slices.Equal(got, []string{"NO_COLOR="}) {
		t.Errorf("empty NO_COLOR: got %q", got)
	}
}
