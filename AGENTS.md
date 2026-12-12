# ballast

Go terminal UI (Bubble Tea v2, moby client) that shows what takes disk space on
a Docker daemon and cleans it up. Read `README.md` for the flags and keys,
`DESIGN.md` for the terminal look, `PRODUCT.md` for who it is for.

## Demo

ballast is shown against a fake Docker daemon, never a real one: the fake
serves an embedded demo dataset (`internal/cmd/fakedocker/demo.json`: compose
projects `shop` and `blog`, about 5 GB of images sharing layers, dangling
images, stopped containers, used and unused volumes, build cache, a protected
image and volume). Deletions change its in-memory state, so a cleanup shows a
result; Docker's refusals are kept (running container, image or volume in use:
409). It is never shipped: goreleaser builds only the root package.

- **Start**, from the checkout root (or a worktree of it):
  `go run ./internal/cmd/fakedocker -addr 127.0.0.1:2399 -df-delay 2s`
  (`mise run fake -- -addr 127.0.0.1:2399 -df-delay 2s`). `-df-delay` keeps
  `/system/df` waiting so the "scanning…" state is visible; leave it out for an
  instant scan. Then build ballast from the same checkout,
  `go build -o <capture dir>/ballast .`, and run
  `<capture dir>/ballast --host tcp://127.0.0.1:2399`.
- **Address**: `tcp://127.0.0.1:2399`. A second instance (`--compare`, base
  worktree) uses `-addr 127.0.0.1:2400` and `--host tcp://127.0.0.1:2400`.
- **Data**: embedded, nothing to fetch. Every start resets it; ages are
  relative to the start time, so the quick cleanups (default: older than 24h)
  always have candidates. Free disk space and log sizes stay "unknown": they
  need host mode, which a fake daemon cannot give.
- **Ready**: `curl -sf http://127.0.0.1:2399/_ping` prints `OK`. In ballast,
  the header shows `scanned just now` once `/system/df` answered.
- **Stop**: `q` in ballast; Ctrl-C or `kill` of the fake's process (with
  `go run`, kill the child `fakedocker` process too, or run a built binary:
  `go build -o <capture dir>/fakedocker ./internal/cmd/fakedocker`).
- **Compare**: no tool. Two fakes (2399 from the PR worktree, 2400 from the
  base worktree) serve the same dataset unless the PR changes `demo.json`;
  play the same tape against each.

A typical tape: `Type "<capture dir>/ballast --host tcp://127.0.0.1:2399"`,
`Enter`, `Sleep 3s`, then `Type "c"` (quick cleanups), `Down 3` (stopped
containers), `Enter` (review), `Type "y"` (run), `Escape` (back and rescan).

## QA

Testing a pull request against its base (skill `testing-pull-requests`)
follows `.agents/qa/README.md`: two throwaway `docker:dind` daemons seeded the
same way, ballast driven in tmux.

## Commits

- Subject: a gitmoji then an English imperative sentence, as in the history
  (`✨ Add …`, `🐛 Fix …`, `📝 …`, `✅ …`, `🔨 …`). No conventional commit prefix.
- Body: why the change is needed (the constraint, the failure, the option not
  taken), not a walk through the diff.
- Footer: `Closes #<PR>` once the branch has a pull request.
- A change asked for in a review goes in `git commit --fixup=<sha>` of the
  commit it corrects, never a new standalone commit.
- Before each commit: `go vet ./... && go test ./...` and
  `test -z "$(gofmt -l .)"` (all three: `mise run check`).
