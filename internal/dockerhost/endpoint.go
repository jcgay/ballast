// Package dockerhost resolves which Docker daemon to talk to, like the docker CLI.
package dockerhost

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const defaultSocket = "unix:///var/run/docker.sock"

type Flags struct{ Host, Context string }

type TLSFiles struct{ CA, Cert, Key string }

type Endpoint struct {
	Name          string    // context name, or "" when from --host/DOCKER_HOST/default
	Host          string    // e.g. tcp://h:2376, unix:///var/run/docker.sock
	TLS           *TLSFiles // nil when no TLS material
	SkipTLSVerify bool
}

// ConfigDir returns $DOCKER_CONFIG or ~/.docker.
func ConfigDir(getenv func(string) string) string {
	if d := getenv("DOCKER_CONFIG"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".docker")
}

// Resolve picks the endpoint: --host, --context, DOCKER_HOST, DOCKER_CONTEXT,
// currentContext of config.json, then the default socket.
func Resolve(f Flags, getenv func(string) string, configDir string) (Endpoint, error) {
	ep, err := resolve(f, getenv, configDir)
	if err == nil && strings.HasPrefix(ep.Host, "ssh://") {
		return Endpoint{}, fmt.Errorf("ssh:// hosts are not supported yet (%s)", ep.Host)
	}
	return ep, err
}

func resolve(f Flags, getenv func(string) string, configDir string) (Endpoint, error) {
	if f.Host != "" {
		return hostFlag(f.Host, getenv, configDir), nil
	}
	name := f.Context
	if name == "" {
		if h := getenv("DOCKER_HOST"); h != "" {
			return hostFlag(h, getenv, configDir), nil
		}
		name = getenv("DOCKER_CONTEXT")
	}
	if name == "" {
		name = currentContext(configDir)
	}
	if name == "" || name == "default" {
		if h := getenv("DOCKER_HOST"); h != "" {
			return hostFlag(h, getenv, configDir), nil
		}
		return Endpoint{Host: defaultSocket}, nil
	}
	return loadContext(configDir, name)
}

// hostFlag reads the TLS variables as `docker -H` does for --host and DOCKER_HOST:
// DOCKER_TLS_VERIFY or DOCKER_TLS turns TLS on, with the certificates of
// DOCKER_CERT_PATH (default: the config dir) that exist; without
// DOCKER_TLS_VERIFY the server is not verified. DOCKER_CERT_PATH alone does not
// turn TLS on.
func hostFlag(host string, getenv func(string) string, configDir string) Endpoint {
	ep := Endpoint{Host: host}
	verify := getenv("DOCKER_TLS_VERIFY") != ""
	dir := getenv("DOCKER_CERT_PATH")
	if !verify && getenv("DOCKER_TLS") == "" {
		return ep
	}
	if dir == "" {
		dir = configDir
	}
	ep.TLS = &TLSFiles{CA: existing(dir, "ca.pem"), Cert: existing(dir, "cert.pem"), Key: existing(dir, "key.pem")}
	ep.SkipTLSVerify = !verify
	return ep
}

func existing(dir, f string) string {
	p := filepath.Join(dir, f)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func currentContext(configDir string) string {
	b, err := os.ReadFile(filepath.Join(configDir, "config.json"))
	if err != nil {
		return ""
	}
	var c struct {
		CurrentContext string `json:"currentContext"`
	}
	_ = json.Unmarshal(b, &c)
	return c.CurrentContext
}

func loadContext(configDir, name string) (Endpoint, error) {
	sum := sha256.Sum256([]byte(name))
	id := hex.EncodeToString(sum[:])
	b, err := os.ReadFile(filepath.Join(configDir, "contexts", "meta", id, "meta.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return Endpoint{}, fmt.Errorf("context %q not found", name)
	}
	if err != nil {
		return Endpoint{}, fmt.Errorf("read context %q: %w", name, err)
	}
	var m struct {
		Endpoints map[string]struct {
			Host          string
			SkipTLSVerify bool
		}
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return Endpoint{}, fmt.Errorf("parse context %q: %w", name, err)
	}
	d, ok := m.Endpoints["docker"]
	if !ok || d.Host == "" {
		return Endpoint{}, fmt.Errorf("context %q has no docker endpoint", name)
	}
	if strings.HasPrefix(d.Host, "ssh://") {
		return Endpoint{}, fmt.Errorf("ssh:// hosts are not supported yet (context %q)", name)
	}
	ep := Endpoint{Name: name, Host: d.Host, SkipTLSVerify: d.SkipTLSVerify}
	dir := filepath.Join(configDir, "contexts", "tls", id, "docker")
	t := TLSFiles{CA: existing(dir, "ca.pem"), Cert: existing(dir, "cert.pem"), Key: existing(dir, "key.pem")}
	if t != (TLSFiles{}) {
		ep.TLS = &t
	}
	return ep, nil
}
