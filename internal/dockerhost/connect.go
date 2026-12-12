package dockerhost

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"

	"github.com/docker/go-connections/tlsconfig"

	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"
)

// Server describes the daemon ballast is connected to.
type Server struct {
	Name          string // ep.Name, or ep.Host when empty
	Host          string // ep.Host
	Version       string // e.g. "18.09.7"
	APIVersion    string // the version the client uses
	DockerRootDir string
	ID            string // daemon ID, matches <DockerRootDir>/engine-id since Docker 23.0
}

// Connect dials the endpoint. The client refuses to negotiate below
// client.MinAPIVersion, so daemons older than that are pinned to their own
// API version after an un-negotiated ping.
func Connect(ctx context.Context, ep Endpoint) (*client.Client, Server, error) {
	unreachable := func(err error) (*client.Client, Server, error) {
		return nil, Server{}, fmt.Errorf("cannot reach Docker at %s: %w", ep.Host, err)
	}
	opts, err := options(ep)
	if err != nil {
		return nil, Server{}, err
	}
	cli, err := client.New(opts...)
	if err != nil {
		return nil, Server{}, err
	}
	ping, err := cli.Ping(ctx, client.PingOptions{})
	if err != nil {
		cli.Close()
		return unreachable(err)
	}
	if versions.LessThan(ping.APIVersion, client.MinAPIVersion) {
		cli.Close()
		if cli, err = client.New(append(opts, client.WithAPIVersion(ping.APIVersion))...); err != nil {
			return nil, Server{}, err
		}
	} else if _, err = cli.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true}); err != nil {
		cli.Close()
		return unreachable(err)
	}
	v, err := cli.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		cli.Close()
		return unreachable(err)
	}
	info, err := cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		cli.Close()
		return unreachable(err)
	}
	name := ep.Name
	if name == "" {
		name = ep.Host
	}
	return cli, Server{Name: name, Host: ep.Host, Version: v.Version, APIVersion: cli.ClientVersion(), DockerRootDir: info.Info.DockerRootDir, ID: info.Info.ID}, nil
}

func options(ep Endpoint) ([]client.Opt, error) {
	if ep.TLS == nil && !ep.SkipTLSVerify {
		return []client.Opt{client.WithHost(ep.Host)}, nil
	}
	// Our own transport: client.WithTLSClientConfig cannot skip verification.
	var t TLSFiles
	if ep.TLS != nil {
		t = *ep.TLS
	}
	cfg, err := tlsconfig.Client(tlsconfig.Options{
		CAFile:             t.CA,
		CertFile:           t.Cert,
		KeyFile:            t.Key,
		InsecureSkipVerify: ep.SkipTLSVerify,
		ExclusiveRootPools: true,
		MinVersion:         tls.VersionTLS12,
	})
	if err != nil {
		return nil, fmt.Errorf("configure TLS: %w", err)
	}
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, CheckRedirect: client.CheckRedirect}
	// WithHost configures the transport, so it comes after WithHTTPClient.
	return []client.Opt{client.WithHTTPClient(hc), client.WithHost(ep.Host)}, nil
}
