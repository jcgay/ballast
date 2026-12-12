# ballast: design

Date: 2026-12-12. Status: approved.

## Intent

`ballast` is a terminal UI (TUI) that shows what takes disk space on a Docker
daemon and frees it safely. The name: you drop ballast to stay afloat.

It serves two moments:

1. **The disk is full** (CI can no longer pull images, deployments fail): see
   at once what can be reclaimed and clean it fast, without risk of losing data.
2. **Now and then**: explore what takes space and spot problems before the disk
   fills up.

It is a public, generic open source tool. Nothing in it is specific to one
company or one set of hosts.

### Why

The author runs shared QA Docker hosts. Existing tools fall short:

- `lazydocker` manages containers well but has no disk view, cannot sort images
  by size and has no build cache view.
- `dodu` (github.com/tyutyutyu/dodu) has a hierarchical, ncdu-like view the
  author liked, but lacks the global picture: free disk space, what each kind of
  cleanup would reclaim, an age threshold, protected objects.
- A web monitor was built for the author's hosts (a Node app with a page per
  host). It has the right global picture and the right safety rules, but the
  author prefers a TUI that uses their local Docker client configuration.

`ballast` combines the hierarchical exploration of dodu with the global picture
and safety rules of that monitor.

## Goals

- Talk to any Docker daemon the way the `docker` CLI does: `DOCKER_HOST`, TLS
  environment variables, Docker contexts (`--context`, `DOCKER_CONTEXT`, the
  current context in `~/.docker/config.json`).
- Run in two modes:
  - **local**: a binary on the user's machine, pointing at a remote or local
    daemon;
  - **on the host**, like ctop: a container image started on the host itself,
    with the Docker socket mounted, e.g.
    `docker run --rm -ti -v /var/run/docker.sock:/var/run/docker.sock -v /var/lib/docker:/var/lib/docker:ro ghcr.io/jcgay/ballast`.
- Home screen = global summary on top, hierarchical exploration below (see UI).
- Quick cleanups with an estimate of what each one reclaims, filtered by a
  minimum age.
- Per-object deletion from the hierarchy.
- Point out anomalies ("problems") instead of leaving the user to find them.
- Work against old daemons (API 1.39 / Docker 18.09 must work) and slow ones
  (`/system/df` can take 2 to 3 minutes on a host with ~150 containers).

## Non-goals

- Not a general Docker manager: no start/stop/restart, no logs viewer, no exec,
  no compose up/down, no networks. lazydocker already does that.
- No `ssh://` daemon hosts in the first version (needs the docker CLI connection
  helper). Contexts using `ssh://` are reported as unsupported.
- No Windows containers / Windows daemon support in the first version.
- No history or graphs over time; ballast shows the current state.
- No configuration file in the first version: flags, environment and Docker
  labels are enough.

## Anti-goals (failure even if it works)

- **Losing data.** Volumes never enter a quick cleanup. Nothing is forced.
- **Deleting something the user did not see.** Every deletion shows exactly
  what will be removed, and the equivalent `docker` commands, before it runs.
- **Freezing on a slow daemon.** The UI must stay responsive while
  `/system/df` runs; a slow scan shows progress (elapsed time), not a frozen
  screen.
- **Lying about sizes.** Shared image layers must not be counted twice; an
  estimate is labelled as an estimate.

## Constraints

- Language: Go. Repository `github.com/jcgay/ballast`, under
  `~/dev/golang/src/github.com/jcgay/ballast`.
- Git author `Jean-Christophe Gay <contact@jeanchristophegay.com>`, gitmoji
  commit messages (`✨ Add ...`, `🐛 Fix ...`), like the author's `glane` and
  `compote` repositories.
- Project tooling mirrored from `glane`: `mise.toml` (go version, build, test,
  vet, format, check tasks), Renovate, GitHub Actions `ci.yml` and
  `release.yml`, GoReleaser publishing to the `jcgay/homebrew-jcgay` tap.
- Docs in English.
- `PRODUCT.md` (and later `DESIGN.md`) come from the `impeccable` skill, to be
  configured and run on the repository once this design is approved, before
  the UI work.

## Approaches considered

### Talking to the daemon

| Option | Trade-off |
|---|---|
| **A. Official Go SDK `github.com/moby/moby/client` + own Docker context resolution** (chosen) | Light. The SDK handles `DOCKER_HOST`, `DOCKER_TLS_VERIFY`, `DOCKER_CERT_PATH`, `DOCKER_API_VERSION`, API version negotiation (on by default) and the unix socket. It does not read Docker contexts: ballast reads `~/.docker/config.json` and `~/.docker/contexts/meta/<sha256(name)>/meta.json` plus the context TLS files itself. No `ssh://`. |
| B. Reuse `github.com/docker/cli` | Exact `docker` behaviour (contexts, ssh, config) but a very large dependency tree and a much bigger binary and image. |
| C. Drive the `docker` CLI binary (`docker system df -v --format json`) | Works with any wrapper script as-is, but depends on CLI text output, which is poorer than the API and changes across versions; the image must ship the `docker` binary. |

Chosen: **A**. Users with wrapper scripts create a Docker context once.

### TUI library

| Option | Trade-off |
|---|---|
| **Bubble Tea v2 + Lip Gloss + Bubbles** (chosen) | Current Go standard, full control over rendering (summary band, bars, colours). The tree view is written by hand. |
| tview | Tree and table widgets built in, faster start, but a fixed, less polished look. |

Chosen: **Bubble Tea**, because the summary band and the hierarchy are the
core of the product and need fine control.

## Decided behaviour

### Connection

Resolution order, same as `docker`: `--host` flag, then `--context` flag, then
`DOCKER_HOST`, then `DOCKER_CONTEXT`, then the current context of
`~/.docker/config.json`, then the platform default socket. The header always
shows which daemon is used (context name or endpoint) and its Docker version.

Old daemons: `github.com/moby/moby/client` v0.6.4 refuses to negotiate below
API 1.40 (`client.MinAPIVersion`), which would exclude Docker 18.09 (API 1.39).
It accepts a version fixed with `client.WithAPIVersion` and converts the
legacy `/system/df` shape itself, so ballast pings first and pins the daemon's
version when it is below 1.40.

### Data

One `/system/df` call (SDK `DiskUsage`, verbose) gives images, containers,
volumes and build cache. Everything else is derived from it, plus container
inspection only where needed (see Problems).

- Image size: total size, and **unique size** = `Size - SharedSize` (what
  deleting it frees if shared layers stay used). The images total uses the
  daemon's `LayersSize`, so shared layers count once.
- Container size: writable layer (`SizeRw`).
- Volume size: `UsageData.Size`; unknown (-1) is shown as unknown.
- Build cache: each record, `InUse`, `Shared`, size, last used.

Because `/system/df` can take minutes, the scan runs in the background, the
last result stays displayed with its age ("scanned 3 min ago"), `r` starts a
new scan. Docker refuses concurrent `/system/df` calls: never run two at once.

First launch (author's call, from the "disk is full, act fast" goal): ballast
does not wait for `/system/df` to show something. It first reads the fast
endpoints (`/images/json`, `/containers/json` without sizes, `/volumes`) and
shows the hierarchy with the image sizes they give and the other sizes marked
"computing…", with the elapsed time of the running df. Sizes, estimates and
the build cache fill in when df returns. Quick cleanups are enabled only once
df has returned, since their estimates depend on it. Nothing is cached on
disk.

### Free disk space

Free and total space of the filesystem holding the Docker data root is shown
only when ballast can read it: in host mode, with the data root mounted read
only (path from `docker info` `DockerRootDir`, overridable by `--data-root`).
Otherwise the header shows "free space: unknown (run on the host to see it)".
ballast never starts a container on the host on its own.

### Protection

- A Docker label `ballast.protect=true` on an image, container or volume
  protects it from every cleanup and every deletion in ballast. On a container,
  it also protects the image the container uses and the volumes it mounts.
- `--protect name1,name2` protects by compose project name (label
  `com.docker.compose.project`), or by a substring of a container name, an
  image tag or a volume name. Nothing is protected by default.
- Both forms protect the same closure (author's call, on the safe side): a
  protected container also protects the image it uses and the volumes it
  mounts, whether it is protected by label, by project name or by name
  substring. A protected project therefore protects the images of its
  containers even if those images carry no compose label.
- Protected objects stay visible, marked as protected, and are excluded from
  estimates.

### Quick cleanups

Shown in the summary band with their estimate for the current minimum age
(`1h`, `24h` default, `7d`; cycled with a key):

| Cleanup | Removes | Estimate |
|---|---|---|
| Build cache | build cache records not in use, last used before the age | sum of their sizes |
| Dangling images | untagged images used by no container, created before the age | sum of unique sizes |
| Unused images | tagged images used by no container, created before the age | sum of unique sizes |
| Stopped containers | containers `exited`, `created` or `dead`, created before the age | sum of writable layers |

Never volumes. Protected objects are excluded.

Build cache exception (author's call): the Engine API cannot delete one build
cache record; the only call is `POST /build/prune` with filters, and the daemon
decides at run time what it removes. The build cache cleanup is therefore one
prune of unused records filtered by age (`docker builder prune --filter
until=24h`), and its confirmation screen says so: it shows the records expected
to go and the estimate, labelled as Docker's decision, and after the prune it
reports the space Docker says it reclaimed. Build cache records cannot be
deleted one by one from the hierarchy. The builder checks which prune filters
API 1.39 accepts and degrades to the closest safe filter, never to `--all`
without an age.

Running a cleanup: a confirmation screen lists every object that will be
removed, the estimate, and the equivalent `docker` commands (copyable, e.g.
`docker rmi <tag> ...`, `docker builder prune ...`). After confirmation,
ballast re-checks each object right before deleting it (still unused, still
not protected), deletes one by one without force (no `force`, no `v=1` for
containers' volumes), shows progress, reports what failed and why, then
rescans.

### Per-object deletion

From the hierarchy, an image or a container can be deleted after a confirmation showing the equivalent command. A volume can be
deleted only if no container references it, and only after typing its name.
Docker's own refusals (image in use, container running) are shown as-is;
ballast never forces.

### Problems

ballast flags anomalies, shown as a marker in the hierarchy and as a count in
the summary band with a way to list them:

- volumes not referenced by any container (`RefCount == 0`);
- containers whose writable layer is large (something writes inside the
  container instead of a volume);
- an image repository with many versions on the host;
- in host mode only, container log files that are large (readable under the
  mounted data root; the API does not expose log size).

### UI

```
build-host (tcp://build-host.example:2376) · Docker 20.10 · scanned 2 min ago
Disk 412/500 GB (82 %) · free 88 GB
Reclaimable (> 24h): cache 6.0 GB · dangling 4.7 · unused 12.3 · stopped 0.8   [c] clean
Problems: 3 unused volumes · 1 large container layer                          [!] list
────────────────────────────────────────────────────────────────────────────
▸ Images      48.8 GB  91 ████████████████
  Volumes      7.7 GB  30 ███
  Containers   6.3 GB  95 ██
  Build cache  6.0 GB  51 ██
────────────────────────────────────────────────────────────────────────────
enter open · esc back · s sort · g group · a age · d delete · c clean · r rescan · ? help
```

- Hierarchy grouped **by type** (images, containers, volumes, build cache), or
  **by compose project** (project, then its images, containers, volumes;
  objects with no project under "(no project)"). A key toggles grouping.
- Sorted by size, descending, by default; the size used for sorting is the one
  displayed. Other sorts: name, age.
- A details pane for the selected object: ID, tags, created, sizes (total,
  unique, shared), used by, project, protection, problems.
- Long names are truncated in the list (full name in details), never wrapped.
- Sizes in decimal units, like `docker system df`.

## Left to the builder

- Package layout, the exact key bindings beyond those above, colours and
  styling details (to be informed by `impeccable` / `DESIGN.md`).
- Thresholds for "large" writable layer, "many versions" and "large" logs, with
  sensible defaults.
- How the context TLS files are loaded and how unsupported contexts are
  reported.
- Test strategy, with the constraint that size estimates, protection rules and
  cleanup selection are unit tested on recorded `/system/df` payloads (one from
  an old API 1.39 daemon at least).
- Image base and size (static binary on `scratch` or distroless), and the image
  registry (proposed: `ghcr.io/jcgay/ballast`, published by the release
  workflow).
- Whether a non-interactive mode (`ballast scan --json`) is worth adding later.
