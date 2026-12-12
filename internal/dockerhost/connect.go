package dockerhost

import (
	"context"
	"fmt"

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
//
// ep.SkipTLSVerify is not honoured: the client has no option for it.
func Connect(ctx context.Context, ep Endpoint) (*client.Client, Server, error) {
	unreachable := func(err error) (*client.Client, Server, error) {
		return nil, Server{}, fmt.Errorf("cannot reach Docker at %s: %w", ep.Host, err)
	}
	cli, err := client.New(options(ep)...)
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
		if cli, err = client.New(append(options(ep), client.WithAPIVersion(ping.APIVersion))...); err != nil {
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

func options(ep Endpoint) []client.Opt {
	if ep.FromEnv {
		return []client.Opt{client.FromEnv}
	}
	if ep.TLS != nil {
		return []client.Opt{client.WithHost(ep.Host), client.WithTLSClientConfig(ep.TLS.CA, ep.TLS.Cert, ep.TLS.Key)}
	}
	if ep.Name == "" {
		// --host or the default socket: like `docker -H`, take DOCKER_CERT_PATH and
		// DOCKER_TLS_VERIFY. Not DOCKER_API_VERSION, which would defeat the pin in Connect.
		// It replaces the transport, so it comes before WithHost.
		return []client.Opt{client.WithTLSClientConfigFromEnv(), client.WithHost(ep.Host)}
	}
	return []client.Opt{client.WithHost(ep.Host)}
}
