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

func TestConnectSkipTLSVerify(t *testing.T) {
	url := testdaemon.NewTLS(t, "1.47", map[string]string{
		"/version": `{"Version":"27.3.1","ApiVersion":"1.47"}`,
		"/info":    `{}`,
	})
	host := "tcp://" + strings.TrimPrefix(url, "https://")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cli, _, err := Connect(ctx, Endpoint{Name: "insecure", Host: host, SkipTLSVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	cli.Close()

	_, _, err = Connect(ctx, Endpoint{Name: "verified", Host: host, TLS: &TLSFiles{}})
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("err = %v, want a certificate error", err)
	}
}

func TestConnectMissingTLSFile(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := Connect(ctx, Endpoint{Host: "tcp://127.0.0.1:1", TLS: &TLSFiles{CA: "/nonexistent/ca.pem"}})
	if err == nil || !strings.Contains(err.Error(), "configure TLS") {
		t.Errorf("err = %v, want a TLS configuration error", err)
	}
}
