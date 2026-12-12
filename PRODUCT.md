# Product

<!-- impeccable:product-schema 1 -->

## Platform

terminal

(A terminal UI, outside the web/ios/android/adaptive values: the surface is a
character grid drawn by Bubble Tea, not a browser or a native toolkit.)

## Stack

Go, Bubble Tea v2 with Lip Gloss and Bubbles for the UI, the official Docker
SDK `github.com/moby/moby/client` for the daemon. Shipped as a static binary
(GoReleaser, Homebrew tap `jcgay/homebrew-jcgay`) and as a container image
(`ghcr.io/jcgay/ballast`). See
`docs/superpowers/specs/2026-12-12-ballast-design.md`.

## Users

Two audiences, served equally:

- **People who run Docker hosts that fill up**: shared QA or CI hosts, small
  servers, where many projects and pipelines pull images, build and deploy.
  They reach a full disk without warning, often from a pipeline failure, and
  need to free space quickly without breaking someone else's deployment. They
  also come back now and then to understand what keeps growing.
- **Developers on their own machine** whose local daemon (Docker Desktop,
  OrbStack, Colima, a plain Linux daemon) slowly fills its disk with images,
  build cache and forgotten containers.

Both are comfortable in a terminal and with the `docker` CLI.

## Product Purpose

Show what takes disk space on a Docker daemon and free it safely.

Two moments:

1. **The disk is full**: see at once what can be reclaimed, and clean it in a
   few keystrokes without risk of losing data.
2. **Exploration**: browse where the space goes, grouped by kind or by compose
   project, and spot problems (unused volumes, containers writing into their
   own layer, many versions of one image, huge logs) before the disk fills.

Success: in the "disk full" moment, the user frees the space they need within
a minute or two of opening ballast, and never deletes data they meant to keep.

## Positioning

ballast joins two things no neighbouring tool has together: a hierarchical,
ncdu-like exploration of Docker storage, and the global picture an operator
needs to act (free disk space when known, what each cleanup would reclaim past
a minimum age, protected objects, anomalies). `lazydocker` manages containers
but has no disk view; `dodu` explores storage but lacks the global picture;
`docker system df` and `prune` give numbers and actions with no exploration and
no safety net beyond a yes/no prompt.

## Operating Context

- Run from the user's machine against a local or remote daemon, resolved like
  the `docker` CLI: `--host`, `--context`, `DOCKER_HOST`, `DOCKER_CONTEXT`, the
  current Docker context, TLS variables.
- Or started on the host itself as a container, like ctop, with the Docker
  socket and (optionally) the Docker data root mounted read only.
- Often used over SSH, in a small terminal split, sometimes under stress while
  a pipeline is blocked.
- Some daemons are old (API 1.39 / Docker 18.09) or slow (`/system/df` taking
  2 to 3 minutes with ~150 containers).

## Capabilities and Constraints

- Hierarchy by type (images, containers, volumes, build cache) or by compose
  project, sorted by size; details pane per object.
- Quick cleanups with estimates for a minimum age (1h, 24h, 7d): unused build
  cache, dangling images, unused images, stopped containers. Never volumes.
- Per-object deletion of images and containers after confirmation; a volume
  only when unreferenced and after typing its name. Nothing is ever forced.
- Every deletion shows what goes and the equivalent `docker` commands first,
  and re-checks each object right before deleting it.
- Protection by Docker label `ballast.protect=true` or `--protect <names>`;
  nothing protected by default.
- Free disk space only when readable (host mode with the data root mounted);
  otherwise shown as unknown.
- Out of scope: container lifecycle, logs viewer, exec, networks, `ssh://`
  hosts, Windows daemons, history over time, configuration file.
- Open: how free space is reported for Docker Desktop style daemons running in
  a VM, where the relevant disk is the VM's.

## Brand Commitments

- Name: **ballast** (lowercase), after the weight a ship drops to stay afloat.
- Interface and documentation in English only.
- Voice: plain and factual, like the `docker` CLI; states sizes, counts and
  consequences, never alarmist.

## Evidence on Hand

None yet: no users, benchmarks or screenshots. The design was informed by a
real shared host (~70 GB of Docker data: 49 GB images, 8 GB volumes, 6 GB
containers, 6 GB build cache) but no public claim should rest on it.

## Product Principles

1. **Never lose data.** Volumes stay out of bulk cleanups, nothing is forced,
   protected objects are untouchable.
2. **Show before acting.** Every deletion lists what goes and the equivalent
   `docker` commands, and estimates are labelled as estimates.
3. **Fast to the answer when the disk is full.** Something useful is on screen
   at once, even when the daemon is slow.
4. **Honest numbers.** Shared layers count once; unknown is shown as unknown.
5. **Stay a disk tool.** Leave general container management to other tools.

## Accessibility & Inclusion

- Fully usable without colour: honour `NO_COLOR`; no state is conveyed by
  colour alone (protected, problem, in use, selected all have a glyph or text).
- Usable in an 80x24 terminal: long names truncate, nothing wraps, panes
  collapse rather than overflow.
- Keyboard only.
