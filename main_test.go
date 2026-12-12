package main

import (
	"bytes"
	"testing"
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
