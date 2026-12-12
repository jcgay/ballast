# ballast

Show what takes disk space on a Docker daemon and free it safely.

ballast is a terminal UI for people whose Docker host fills up: shared QA or CI
hosts, small servers, or a developer's own machine. It shows at once what can be
reclaimed, lets you browse where the space goes (by kind or by compose project),
and cleans images, containers and build cache in a few keystrokes. It works
against a local or remote daemon, down to Docker 18.09 (API 1.39).

![ballast browsing a Docker daemon, then removing its stopped containers](docs/demo.gif)

## Install

```sh
brew install jcgay/jcgay/ballast
```

Or with Go:

```sh
go install github.com/jcgay/ballast@latest
```

Binaries for Linux and macOS (amd64, arm64) are attached to each
[release](https://github.com/jcgay/ballast/releases).

### Run on the host

On the Docker host itself, run the image with the Docker socket and the data
root mounted, the data root read only so ballast can show the free disk space:

```sh
docker run --rm -it \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -v /var/lib/docker:/var/lib/docker:ro \
  ghcr.io/jcgay/ballast
```

Without the data root mount, ballast works the same but shows the free space as
unknown.

## Usage

```sh
ballast [--host <address>] [--context <name>] [--protect <names>] [--data-root <path>]
ballast --version
```

| Flag | Meaning |
|------|---------|
| `--host` | Docker daemon address, like `docker -H` |
| `--context` | Docker context name, like `docker --context` |
| `--protect` | comma separated names to protect (see [Protect](#protect)) |
| `--data-root` | Docker data root, to read the free disk space (defaults to the daemon's own) |
| `--version` | print the version and exit |

Without flags the daemon is resolved like the `docker` CLI: `DOCKER_HOST`,
`DOCKER_CONTEXT`, the current context, the TLS variables. `ssh://` hosts are not
supported yet.

Keys (press `?` in ballast for the list):

| Key | Action |
|-----|--------|
| `↑` `↓` `j` `k` | move |
| `enter` / `esc` | open a group or show the details of an object / back |
| `tab` | show or hide the details pane |
| `s` | sort by size, name or age |
| `g` | group by type or by compose project |
| `a` | minimum age of quick cleanups: 1h, 24h, 7d |
| `c` | choose a quick cleanup |
| `d` | delete the selected image, container or volume |
| `!` | list problems |
| `r` | rescan disk usage |
| `q` | quit |

Set `NO_COLOR` to turn colours off: every state (selected, protected, problem,
in use) also has a glyph or a word, so nothing relies on colour alone.

## Protect

Protected objects can never be deleted by ballast. Protect an object with the
Docker label `ballast.protect=true`:

```sh
docker run -d --label ballast.protect=true postgres
```

or by name, for the session, with `--protect`:

```sh
ballast --protect my-database,my-database-data
```

A name protects every container, image tag or volume whose name contains it,
whatever the case. Protecting a container also protects its image and its
volumes.

Nothing is protected by default.

## Safety

- Quick cleanups (build cache, dangling images, unused images, stopped
  containers) never include volumes. A volume is deleted one at a time, only
  when no container references it, after you type its name.
- Protected objects are never deleted.
- Running containers are never deleted, and nothing is ever forced: images and
  containers are removed as `docker rmi` and `docker rm` do, containers without
  their volumes. Like `docker rmi`, removing an image also removes its untagged
  parent images.
- Every deletion first lists what goes, with the equivalent `docker` commands,
  and asks for confirmation. Each object is checked again right before it is
  deleted: one that disappeared meanwhile is reported as already gone, and one
  Docker refuses does not stop the others.
- Sizes are estimates until the deletion is done, and shown as such.
