# QA of a pull request

Project contract of the `testing-pull-requests` skill (harnais).

**ballast is a terminal UI, not an HTTP API nor a web front.** The skill's
contract is adapted as follows, read every section with it in mind:

- "The API" under test is the screen ballast draws for a key sequence, plus
  what it does to the Docker daemon it talks to. There is no URL to `curl`.
- An "instance" is a ballast binary built from a worktree (base or
  candidate), running in its own tmux session at a fixed 80x24 size, talking
  to its own throwaway Docker daemon (`docker:dind` on the user's local
  Docker). A request is `tmux send-keys`; a response is `tmux capture-pane -p`
  and, for a cleanup, `docker events` and the lists of that daemon.
- `BASE_URL` and `CANDIDATE_URL` are the two Docker daemons. A hostile input
  is a key sequence played on the candidate session, or a change made to the
  candidate daemon (objects changed during a confirmation, daemon stopped
  mid-scan). Neither ever touches the base.
- No browser, so no `playwright-cli`: "Driving the UI" below replaces it.

## Values

```bash
export PR=<n>
export CANDIDATE_URL=tcp://127.0.0.1:23751   # candidate Docker daemon
export BASE_URL=tcp://127.0.0.1:23752        # base Docker daemon
export DIFF_URL=                             # no tool: screens are diffed by hand
export CANDIDATE_TMUX=qa-$PR-candidate       # tmux session of the candidate ballast
export BASE_TMUX=qa-$PR-base
export DIND_IMAGE=docker:27-dind             # classic image store, see Pitfalls
```

## Start

Requires `tmux`, `docker` (a local daemon: Docker Desktop, OrbStack, colima)
and Go. Daemons first, candidate then base, each a privileged `docker:dind`
container published on 127.0.0.1 only, without TLS:

```bash
docker run -d --privileged --name ballast-qa-$PR-candidate --label ballast-qa=$PR \
  -e DOCKER_TLS_CERTDIR= -p 127.0.0.1:23751:2375 $DIND_IMAGE
docker run -d --privileged --name ballast-qa-$PR-base --label ballast-qa=$PR \
  -e DOCKER_TLS_CERTDIR= -p 127.0.0.1:23752:2375 $DIND_IMAGE
```

Once each answers (see Ready), seed both with the same committed script, from
the candidate worktree (about 20 s each, `mise run qa-seed <host>` works too):

```bash
"$QA_CANDIDATE/.agents/qa/seed.sh" "$CANDIDATE_URL"
"$QA_CANDIDATE/.agents/qa/seed.sh" "$BASE_URL"
```

It pulls `busybox:1.36` and `alpine:3.20` (two extra tags on alpine), builds
five versions of `qa/shop-web` dated 10 days back, a rebuilt `qa/blog:dev`
that leaves a dangling image and build cache (with a cache mount), compose
labelled containers of projects `shop` and `blog` (running, exited, one
never started), used and unused volumes with data, a protected container
(`keeper`) and volume (`backup_archive`), and `noisy-logger`, a running
container with a 1.1 GB log (`BALLAST_QA_LOG_MB` to change it).

Build each side from its worktree, then start the instances, lines of
`$QA_DIR/commands`:

```
candidate cd "$QA_CANDIDATE"; go build -o "$QA_DIR/ballast-candidate" . && tmux new -d -s "$CANDIDATE_TMUX" -x 80 -y 24 "$QA_DIR/ballast-candidate --host $CANDIDATE_URL"
base cd "$QA_BASE"; go build -o "$QA_DIR/ballast-base" . && tmux new -d -s "$BASE_TMUX" -x 80 -y 24 "$QA_DIR/ballast-base --host $BASE_URL"
```

The PID noted in `$QA_DIR/pids` is the pane's process:
`tmux display -p -t "$CANDIDATE_TMUX" '#{pane_pid}'`. Errors: ballast shows
Docker's own error messages, there is no debug mode to turn off.

### Host mode

Free disk space and container log sizes are read from the Docker data root,
so they only show when ballast runs on the daemon's host. Run it inside the
dind container, which is that host (verified: `noisy-logger  log 1.1 GB` in
the problems list):

```bash
cd "$QA_CANDIDATE" && CGO_ENABLED=0 GOOS=linux GOARCH=$(docker version -f '{{.Server.Arch}}') go build -o "$QA_DIR/ballast-candidate-linux" .
docker cp "$QA_DIR/ballast-candidate-linux" ballast-qa-$PR-candidate:/usr/local/bin/ballast
tmux new -d -s "$CANDIDATE_TMUX-host" -x 80 -y 24 "docker exec -it ballast-qa-$PR-candidate ballast"
```

Same for the base with its own binary and container. Only when the diff
touches `internal/hostdisk`, log sizes or the free space line.

## Ready

- Daemon: `docker -H "$CANDIDATE_URL" version --format '{{.Server.Version}}'`
  prints a version (a few seconds after `docker run`).
- Seed: the script exits 0 (it waits for the last line of the big log).
- Instance: `tmux capture-pane -p -t "$CANDIDATE_TMUX" | grep -q 'scanned'`
  (the header says `scanned just now` once `/system/df` answered). A build
  failure leaves no session: read the `go build` output.

## Stop and restart

- ballast: `tmux send-keys -t "$CANDIDATE_TMUX" q`, or
  `tmux kill-session -t "$CANDIDATE_TMUX"`. Restart: replay the line of
  `commands`; the daemon keeps its state.
- Daemon: a cleanup changes its data for good. To start over, remove the
  container (`docker rm -f -v ballast-qa-$PR-candidate`), start it again and
  reseed; then reseed the base too, or the witness is off. A
  `docker stop`/`docker start` keeps the data (same anonymous volume).
- Stopping a daemon does not stop its ballast: the instance shows the error in
  its header and keeps running.

## Ports

23751 (candidate daemon), 23752 (base daemon), 2399 and 2400 (fake daemon of
the `## Demo` section). Never 2375 or 2376 (a user's own Docker over TCP).
The user's Docker socket and every container without the `ballast-qa=$PR`
label are not ours.

```bash
for p in 23751 23752; do lsof -nP -iTCP:$p -sTCP:LISTEN; done
docker ps -a --filter label=ballast-qa=$PR --format '{{.Names}}'   # must be empty before Start
```

## Witness

Both daemons hold the same data: same sizes per kind, same containers.

```bash
w() { docker -H "$1" system df; docker -H "$1" ps -a --format '{{.Names}} {{.Image}} {{.State}}' | sort; }
diff <(w "$BASE_URL") <(w "$CANDIDATE_URL") && echo "witness ok" || echo "witness OFF"
```

Image IDs and creation times differ by a few seconds between sides (two
builds): the witness does not compare them. Then the home screen of both
instances, ports normalized, is the same (see Differential).

## Calling the API

The sane request: open ballast's home, then the quick cleanup menu, and read
the screen.

```bash
tmux send-keys -t "$CANDIDATE_TMUX" c; sleep 1
tmux capture-pane -p -t "$CANDIDATE_TMUX"
tmux send-keys -t "$CANDIDATE_TMUX" Escape
```

- Keys: `tmux send-keys` names (`Enter`, `Escape`, `Up`, `Down`, `Tab`, `y`,
  `q`, `!`, `?`). The full list is in `README.md`, "Usage". Wait about 1 s
  after a key before capturing; after `r` or a cleanup, until `scanned`.
- Ids: `docker -H "$X" ps -a`, `image ls -a`, `volume ls`,
  `buildx du --builder default` (with `DOCKER_HOST=$X`).
- What was done: a cleanup's deletions are in the daemon's events,
  `docker -H "$X" events --since <start> --until "$(date +%s)"` (`destroy`,
  `untag`, `delete`), and in the report screen. What ballast read: the lists
  then `/system/df`; there is no request log.
- Profiler: none. The header counts the scan seconds; `time docker -H "$X"
  system df` gives the daemon's share.
- Hostile inputs, candidate only: change an object while the confirmation
  screen is open (`docker -H "$CANDIDATE_URL" rm|tag|run|rmi …`), pause the
  daemon mid-scan (`docker pause ballast-qa-$PR-candidate`, then `unpause`),
  stop it, a protected object, a name with odd characters, many objects (loop
  of `docker create`).

## Read at step 1

`README.md` (Usage, Protect, Safety), `PRODUCT.md`, `DESIGN.md` when the diff
touches a screen, `docs/superpowers/specs/2026-12-12-ballast-design.md` for the
intended behaviour.

## Differential

No tool. The same key sequence on both sessions, then the screens compared,
the daemon port and the scan clock normalized:

```bash
cap() { tmux capture-pane -p -t "$1" | sed -E 's/2375[12]/PORT/; s/scann(ed|ing)[^·]*/scan/'; }
for k in c Down Enter; do tmux send-keys -t "$BASE_TMUX" "$k"; tmux send-keys -t "$CANDIDATE_TMUX" "$k"; sleep 1; done
diff <(cap "$BASE_TMUX") <(cap "$CANDIDATE_TMUX")
```

A cleanup run on both sides compares the report screens and then the witness:
both daemons must lose the same objects. After a hostile input the candidate
daemon has diverged: reseed both (Stop and restart) before the next
differential.

## Guardrails

- **Always `--host`.** ballast without it resolves the daemon like the
  `docker` CLI: `DOCKER_HOST`, then the current context, that is the user's own
  Docker. A cleanup there deletes their images. Check the header shows
  `tcp://127.0.0.1:2375x` before any key that deletes.
- Every `docker` command aimed at a QA daemon carries `-H "$X"`. A `docker`
  command without `-H` acts on the user's Docker: only `run`, `rm`, `pause`,
  `unpause`, `stop`, `start`, `exec`, `cp` of the `ballast-qa-$PR-*`
  containers. Never `docker system prune`, `image prune` or `volume prune`
  without `-H`.
- `seed.sh` takes the daemon as its argument and builds with
  `--builder default`: never run it without one, never against the user's
  daemon.
- Only the tmux sessions this QA created (`qa-$PR-*`); never `tmux kill-server`.

## Before each commit

From the candidate worktree: `go vet ./... && go test ./... && test -z "$(gofmt -l .)"`
(`mise run check`). Golden screens of `internal/tui`: rewrite them with
`go test ./internal/tui -update` only when the change of screen is intended,
and read the diff. Messages: `AGENTS.md`, "Commits" (gitmoji, English
imperative, body that says why, `Closes #<PR>`).

## Driving the UI

One front, the TUI itself (`main.go`, `internal/tui/`).

- `CANDIDATE_UI_URL` and `BASE_UI_URL`: the tmux sessions `$CANDIDATE_TMUX`
  and `$BASE_TMUX`, at 80x24. Resize with `tmux resize-window -t <s> -x W -y H`
  to test another size (the golden tests cover 80x24 and 60x20).
- Backend: `--host` on the command line, nothing to patch.
- Login: none.
- Component tests: the golden screens and key tests of `internal/tui`
  (`model_test.go`, `testdata/*.golden`), on `internal/testdaemon`.
- Coverage: `go test -coverprofile="$QA_DIR/cover.out" ./... && go tool cover -func="$QA_DIR/cover.out"`.
- End to end: none in the repo; a bug the golden tests cannot reach goes in
  the report with its `tmux send-keys` sequence.
- Witness journey: home screen, then `c` and `Escape`, on both sides, with no
  error in the header.

## Teardown

```bash
for s in "$CANDIDATE_TMUX" "$BASE_TMUX" "$CANDIDATE_TMUX-host" "$BASE_TMUX-host"; do tmux kill-session -t "$s" 2>/dev/null; done
docker ps -aq --filter label=ballast-qa=$PR | xargs docker rm -f -v
```

`-v` removes the daemons' anonymous volumes (their whole `/var/lib/docker`).
The `$DIND_IMAGE` image stays in the user's Docker, for the next QA. Then the
ports loop: nothing listens.

## Notes

None yet. One per file, added here with what triggers it and who reads it.

## Pitfalls

- Containers and build cache records are created during the seed: their age
  is minutes. The quick cleanups "stopped containers" and "build cache" stay
  empty until they are an hour old (`a` sets the minimum age: 1h, 24h, 7d).
  Images are dated 10 days back (`SOURCE_DATE_EPOCH`), so "unused images" has
  candidates at once. Test a young container through `d` (delete one).
- `docker:dind` (29 and later) uses the containerd image store: a rebuilt tag
  leaves no dangling image and sizes are computed differently. `docker:27-dind`
  keeps the overlay2 store most hosts ballast targets run. Set `DIND_IMAGE`
  to `docker:dind` to test the containerd store on purpose.
- The host CLI's current buildx builder may be another daemon (Docker
  Desktop's); `seed.sh` forces `--builder default`, which follows
  `DOCKER_HOST`.
- The big log takes 1.1 GB per daemon on the user's Docker disk.
- Log sizes and free space only show in host mode; with `--host tcp://…`
  they are "unknown" on both sides, which is expected.
- Bubble Tea redraws asynchronously: a capture taken right after a key may
  show the previous frame. Sleep, or capture twice until stable.
