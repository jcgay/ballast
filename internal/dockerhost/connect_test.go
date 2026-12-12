package dockerhost

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jcgay/ballast/internal/testdaemon"
)

func connectTo(t *testing.T, api, version string) (Server, error) {
	t.Helper()
	url := testdaemon.New(t, api, map[string]string{
		"/version": `{"Version":"` + version + `","ApiVersion":"` + api + `"}`,
		"/info":    `{"ID":"ABCD:1234","DockerRootDir":"/var/lib/docker"}`,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cli, s, err := Connect(ctx, Endpoint{Host: "tcp://" + strings.TrimPrefix(url, "http://")})
	if err == nil {
		cli.Close()
	}
	return s, err
}

func TestConnectPinsOldAPI(t *testing.T) {
	s, err := connectTo(t, "1.39", "18.09.7")
	if err != nil {
		t.Fatal(err)
	}
	if s.APIVersion != "1.39" || s.Version != "18.09.7" || s.DockerRootDir != "/var/lib/docker" || s.ID != "ABCD:1234" {
		t.Errorf("server = %+v", s)
	}
}

func TestConnectNegotiatesNewAPI(t *testing.T) {
	s, err := connectTo(t, "1.47", "27.3.1")
	if err != nil {
		t.Fatal(err)
	}
	if s.APIVersion != "1.47" {
		t.Errorf("APIVersion = %q, want 1.47", s.APIVersion)
	}
}

func TestConnectUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := Connect(ctx, Endpoint{Host: "tcp://127.0.0.1:1"})
	if err == nil || !strings.HasPrefix(err.Error(), "cannot reach Docker at tcp://127.0.0.1:1") {
		t.Errorf("err = %v", err)
	}
}

// docker -H applies DOCKER_CERT_PATH and DOCKER_TLS_VERIFY, so --host must too.
func TestConnectHostFlagUsesTLSEnv(t *testing.T) {
	t.Setenv("DOCKER_CERT_PATH", t.TempDir()) // no ca.pem, cert.pem or key.pem inside
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := Connect(ctx, Endpoint{Host: "tcp://127.0.0.1:1"})
	if err == nil || !strings.Contains(err.Error(), "configure TLS") {
		t.Errorf("err = %v, want a TLS configuration error", err)
	}
}

func TestConnectContextIgnoresTLSEnv(t *testing.T) {
	t.Setenv("DOCKER_CERT_PATH", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := Connect(ctx, Endpoint{Name: "plain", Host: "tcp://127.0.0.1:1"})
	if err == nil || strings.Contains(err.Error(), "configure TLS") {
		t.Errorf("err = %v, want an unreachable error", err)
	}
}
