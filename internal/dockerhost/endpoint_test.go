package dockerhost

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeContext(t *testing.T, dir, name, host string, tls bool) {
	t.Helper()
	sum := sha256.Sum256([]byte(name))
	id := hex.EncodeToString(sum[:])
	meta := filepath.Join(dir, "contexts", "meta", id)
	if err := os.MkdirAll(meta, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"Name":"` + name + `","Endpoints":{"docker":{"Host":"` + host + `","SkipTLSVerify":false}}}`
	if err := os.WriteFile(filepath.Join(meta, "meta.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if !tls {
		return
	}
	td := filepath.Join(dir, "contexts", "tls", id, "docker")
	if err := os.MkdirAll(td, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"ca.pem", "cert.pem", "key.pem"} {
		if err := os.WriteFile(filepath.Join(td, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	writeContext(t, dir, "remote", "tcp://remote.example:2376", true)
	writeContext(t, dir, "sshctx", "ssh://u@h", false)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"currentContext":"remote"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	tests := []struct {
		name    string
		flags   Flags
		env     map[string]string
		dir     string
		host    string
		ctx     string
		fromEnv bool
		tls     bool
		errMsg  string
	}{
		{name: "host flag", flags: Flags{Host: "tcp://a:1"}, dir: dir, host: "tcp://a:1"},
		{name: "context flag", flags: Flags{Context: "remote"}, dir: dir, host: "tcp://remote.example:2376", ctx: "remote", tls: true},
		{name: "DOCKER_HOST", env: map[string]string{"DOCKER_HOST": "tcp://b:2"}, dir: dir, host: "tcp://b:2", fromEnv: true},
		{name: "DOCKER_CONTEXT", env: map[string]string{"DOCKER_CONTEXT": "remote"}, dir: dir, host: "tcp://remote.example:2376", ctx: "remote", tls: true},
		{name: "current context", dir: dir, host: "tcp://remote.example:2376", ctx: "remote", tls: true},
		{name: "default context falls to DOCKER_HOST", flags: Flags{Context: "default"}, env: map[string]string{"DOCKER_HOST": "tcp://c:3"}, dir: dir, host: "tcp://c:3", fromEnv: true},
		{name: "empty config dir", dir: t.TempDir(), host: "unix:///var/run/docker.sock"},
		{name: "unknown context", flags: Flags{Context: "nope"}, dir: dir, errMsg: `context "nope" not found`},
		{name: "ssh", flags: Flags{Context: "sshctx"}, dir: dir, errMsg: `ssh:// hosts are not supported yet (context "sshctx")`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.flags, env(tt.env), tt.dir)
			if tt.errMsg != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errMsg) {
					t.Fatalf("err = %v, want containing %q", err, tt.errMsg)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Host != tt.host || got.Name != tt.ctx || got.FromEnv != tt.fromEnv {
				t.Fatalf("got %+v", got)
			}
			if (got.TLS != nil) != tt.tls {
				t.Fatalf("TLS = %+v, want present=%v", got.TLS, tt.tls)
			}
			if tt.tls && !strings.HasSuffix(got.TLS.CA, "ca.pem") {
				t.Fatalf("CA = %q", got.TLS.CA)
			}
		})
	}
}

func TestConfigDir(t *testing.T) {
	if got := ConfigDir(func(string) string { return "/x" }); got != "/x" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("HOME", "/home/u")
	if got := ConfigDir(func(string) string { return "" }); got != filepath.Join("/home/u", ".docker") {
		t.Fatalf("got %q", got)
	}
}
