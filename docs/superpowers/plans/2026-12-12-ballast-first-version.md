# ballast first version Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship a Go TUI that shows what takes disk space on a Docker daemon and frees it safely, as a binary and as a container image.

**Architecture:** Pure packages do the thinking and are unit tested on synthetic `/system/df` payloads served by `httptest`: `dockerhost` resolves the endpoint and connects, `usage` turns Docker data into a snapshot (protection, cleanup plans, problems), `clean` executes a plan with a re-check, `hostdisk` reads the filesystem in host mode. `tui` is a Bubble Tea v2 program over these, tested on rendered strings.

**Tech Stack:** Go 1.27.5, `github.com/moby/moby/client` v0.6.4 (+ `github.com/moby/moby/api` v1.57.1 types), `charm.land/bubbletea/v2` v2.3.0, `charm.land/lipgloss/v2` v2.1.1, `charm.land/bubbles/v2` v2.2.2, GoReleaser, mise.

**Spec:** `docs/superpowers/specs/2026-12-12-ballast-design.md` and `PRODUCT.md`. Read both before any task.

## Global Constraints

- Module `github.com/jcgay/ballast`; repo `~/dev/golang/src/github.com/jcgay/ballast`, branch `first-version`, draft PR #1.
- Commits: gitmoji subject (`✨`, `🐛`, `✅`, `👷`, `📝`, `🔧`), English, body explaining why, footer `Closes #1` then `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Author is the repo-local `Jean-Christophe Gay <contact@jeanchristophegay.com>`. Push after every commit.
- Must work against API 1.39 (Docker 18.09). The moby client refuses to negotiate below `client.MinAPIVersion` ("1.40"), but accepts a fixed `client.WithAPIVersion`: ping first, then pin the daemon's version when it is lower than 1.40.
- Never `Force` on any remove; containers removed without `RemoveVolumes`; images removed with `PruneChildren: true` (same as `docker rmi`).
- Volumes never enter a quick cleanup. Protected objects are never deleted.
- Protection label key: `ballast.protect`, value `true`.
- Minimum ages: `1h`, `24h` (default), `7d`.
- Sizes in decimal units like `docker system df`: `B` without decimal, `kB`, `MB`, `GB`, `TB` with one decimal (`999 B`, `1.5 kB`, `4.7 GB`, `48.8 GB`). Unknown size renders `?`.
- UI and docs in English only. Honour `NO_COLOR`: every state (selected, protected, problem, in use) has a glyph or text, never colour alone. Usable at 80x24: names truncate with `…`, nothing wraps.
- No `ssh://` hosts: fail with `ssh:// hosts are not supported yet (context "<name>")`.
- No fixture may contain real host, company or project names: write synthetic payloads.
- Before Task 11, run `/impeccable shape` on the main screen and keep its DESIGN.md decisions; tasks 11 and 12 follow them for styling only, never for behaviour.

## Review Focus

1. Daemon unreachable or unknown context name: ballast prints one clear error line and exits 1, without opening the TUI (Task 3).
2. `/system/df` failing or timing out after the first load: the last data stays, the header shows the error, `r` retries (Task 10).
3. Docker refusing one deletion in a cleanup (image in use, conflict): the others still run, the report lists the refusal with Docker's message (Task 8).
4. An object deleted by someone else between scan and cleanup: reported as "already gone", not as an error, and not counted in reclaimed space (Task 8).
5. Terminal smaller than 80x24 or a 200-character image tag: no wrap, no panic, the list stays aligned (Task 12).

---

### Task 1: Project scaffold

**Files:**
- Create: `go.mod`, `main.go`, `main_test.go`, `mise.toml`, `.gitignore`, `renovate.json`, `.github/workflows/ci.yml`, `LICENSE`, `README.md`

**Interfaces:**
- Produces: `var version = "dev"` in `main.go` (set by `-ldflags -X main.version`); `func run(args []string, stdout, stderr io.Writer) int` in `main.go`, called by `main` as `os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))`.

- [ ] **Step 1: Write the failing test** `TestVersionFlag` in `main_test.go`: `run([]string{"--version"}, &out, &errOut)` returns `0` and `out.String() == "ballast dev\n"`.
- [ ] **Step 2: Run** `go test ./...`. Expected: FAIL (no `run`).
- [ ] **Step 3: Implement** `run` with the standard `flag` package (`flag.NewFlagSet("ballast", flag.ContinueOnError)`), flags declared now and used by later tasks: `--version`, `--host string`, `--context string`, `--protect string` (comma separated), `--data-root string`. Anything but `--version` prints `ballast: not implemented yet` to stderr and returns 1 for now.
- [ ] **Step 4: Add tooling** copied in spirit from `~/dev/golang/src/github.com/jcgay/glane`: `mise.toml` with `go = "1.27.5"` and tasks `build` (`go build -o ballast .`), `test`, `vet`, `format`, `check` (same bodies as glane); `renovate.json` identical to glane's; `.github/workflows/ci.yml` running `mise run check` on push and pull_request (mirror glane's `ci.yml`); `.gitignore` with `/ballast` and `/dist/`; `LICENSE` MIT, copyright `Jean-Christophe Gay`; `README.md` with one paragraph from PRODUCT.md "Product Purpose" and an "Install" heading left for Task 13.
- [ ] **Step 5: Run** `mise run check`. Expected: PASS.
- [ ] **Step 6: Commit** `👷 Scaffold the ballast module and tooling`, push.

### Task 2: Endpoint resolution

**Files:**
- Create: `internal/dockerhost/endpoint.go`, `internal/dockerhost/endpoint_test.go`

**Interfaces:**
- Produces:
  ```go
  type Flags struct{ Host, Context string }
  type TLSFiles struct{ CA, Cert, Key string }
  type Endpoint struct {
      Name    string    // context name, or "" when from --host/DOCKER_HOST/default
      Host    string    // e.g. tcp://h:2376, unix:///var/run/docker.sock
      TLS     *TLSFiles // nil when no TLS material
      SkipTLSVerify bool
      FromEnv bool      // true when DOCKER_HOST drives it: Connect uses client.FromEnv
  }
  func Resolve(f Flags, getenv func(string) string, configDir string) (Endpoint, error)
  func ConfigDir(getenv func(string) string) string // $DOCKER_CONFIG or ~/.docker
  ```

Order (spec "Connection"): `f.Host` → `f.Context` → `DOCKER_HOST` → `DOCKER_CONTEXT` → `currentContext` in `<configDir>/config.json` → `unix:///var/run/docker.sock`. Context `default` means "skip to DOCKER_HOST / socket". A named context is read from `<configDir>/contexts/meta/<hex(sha256(name))>/meta.json` (`{"Name":…,"Endpoints":{"docker":{"Host":…,"SkipTLSVerify":…}}}`) and TLS files from `<configDir>/contexts/tls/<hex(sha256(name))>/docker/{ca,cert,key}.pem` when present.

- [ ] **Step 1: Write failing table test** `TestResolve` with a `t.TempDir()` config dir holding a context `remote` (host `tcp://remote.example:2376`, TLS files) and `config.json` `{"currentContext":"remote"}`. Cases and expected `Host`/`Name`:
  - `Flags{Host:"tcp://a:1"}` → `tcp://a:1`, `""`
  - `Flags{Context:"remote"}` → `tcp://remote.example:2376`, `remote`, `TLS.CA` ends with `ca.pem`
  - env `DOCKER_HOST=tcp://b:2` → `tcp://b:2`, `FromEnv: true`
  - env `DOCKER_CONTEXT=remote` → `remote`
  - nothing set → `remote` (current context)
  - empty config dir → `unix:///var/run/docker.sock`
  - `Flags{Context:"nope"}` → error containing `context "nope" not found`
  - context with host `ssh://u@h` → error `ssh:// hosts are not supported yet (context "sshctx")`
- [ ] **Step 2: Run** `go test ./internal/dockerhost/`. Expected: FAIL.
- [ ] **Step 3: Implement** `Resolve` and `ConfigDir` (stdlib only: `crypto/sha256`, `encoding/json`, `os`).
- [ ] **Step 4: Run** the tests. Expected: PASS.
- [ ] **Step 5: Commit** `✨ Resolve the Docker endpoint like the docker CLI`, push.

### Task 3: Connect, old daemons included

**Files:**
- Create: `internal/dockerhost/connect.go`, `internal/dockerhost/connect_test.go`, `internal/testdaemon/testdaemon.go` (httptest daemon helper, shared by later packages)
- Modify: `main.go` (wire resolve + connect, error path)

**Interfaces:**
- Consumes: `Endpoint` (Task 2).
- Produces:
  ```go
  type Server struct {
      Name          string // ep.Name, or ep.Host when empty
      Version       string // e.g. "18.09.7"
      APIVersion    string // the version the client uses
      DockerRootDir string
  }
  func Connect(ctx context.Context, ep Endpoint) (*client.Client, Server, error)
  ```
  And in `internal/testdaemon`: `func New(t *testing.T, api string, routes map[string]string) string` returns an `httptest` URL serving `/_ping` with header `Api-Version: <api>` and each route (path without version prefix, e.g. `/system/df`) with its JSON body under any `/v<x>/` prefix.

- [ ] **Step 1: Write failing tests** in `connect_test.go`:
  - `TestConnectPinsOldAPI`: daemon with api `1.39`, `/version` `{"Version":"18.09.7","ApiVersion":"1.39"}`, `/info` `{"DockerRootDir":"/var/lib/docker"}` → `Server{APIVersion:"1.39", Version:"18.09.7", DockerRootDir:"/var/lib/docker"}`.
  - `TestConnectNegotiatesNewAPI`: api `1.47` → `APIVersion == "1.47"`.
  - `TestConnectUnreachable`: endpoint `tcp://127.0.0.1:1` → error whose message starts with `cannot reach Docker at tcp://127.0.0.1:1`.
  - In `main_test.go`, `TestRunUnknownContext`: `run([]string{"--context","nope"}, …)` with `DOCKER_CONFIG` set to an empty temp dir returns `1` and stderr is exactly one line starting `ballast: context "nope" not found`. (Review Focus 1.)
- [ ] **Step 2: Run** `go test ./...`. Expected: FAIL.
- [ ] **Step 3: Implement** `Connect`: build options (`client.FromEnv` when `ep.FromEnv`, else `client.WithHost` + `client.WithTLSClientConfig` when `ep.TLS != nil`); `Ping(ctx, client.PingOptions{})` without negotiation; if `versions.LessThan(ping.APIVersion, client.MinAPIVersion)` recreate the client with `client.WithAPIVersion(ping.APIVersion)`, else `Ping` again with `NegotiateAPIVersion: true`; then `ServerVersion` and `Info` for `Server`. Wrap dial errors as `cannot reach Docker at <host>: <err>`.
- [ ] **Step 4: Wire** `run`: resolve → connect with a 10 s timeout → on error print `ballast: <err>` and return 1. Still no TUI.
- [ ] **Step 5: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 6: Commit** `✨ Connect to old and new Docker daemons`, push.

### Task 4: Snapshot from Docker data

**Files:**
- Create: `internal/usage/snapshot.go`, `internal/usage/snapshot_test.go`, `internal/usage/testdata/df-1.39.json`, `internal/usage/testdata/df-1.47.json`, `internal/usage/testdata/lists/{images,containers,volumes}.json`

**Interfaces:**
- Consumes: `testdaemon.New` (Task 3) to get real `client.DiskUsageResult` values through the client's own legacy conversion.
- Produces:
  ```go
  type Kind int
  const (KindImage Kind = iota; KindContainer; KindVolume; KindBuildCache)
  type Object struct {
      Kind      Kind
      ID        string
      Name      string   // first tag | container name without "/" | volume name | cache description
      Tags      []string // images only, "<none>:<none>" removed
      Project   string   // label com.docker.compose.project
      Labels    map[string]string
      Size      int64    // displayed and sorted: image total, container SizeRw, volume UsageData.Size, cache Size; -1 unknown
      Unique    int64    // images: Size - max(SharedSize,0); -1 unknown
      Shared    int64    // images: SharedSize; -1 unknown
      Created   time.Time
      LastUsed  time.Time // build cache only
      InUse     bool      // image: Containers>0; container: running/paused/restarting; volume: RefCount>0; cache: InUse
      Users     []string  // image: names of containers using it; volume: names of containers mounting it
      State     string    // containers
      ImageID   string    // containers
      Volumes   []string  // containers: mounted volume names
      Dangling  bool      // images without tags
      Protected bool
      Problems  []Problem // Task 7
      LogSize   int64     // containers, host mode only; -1 unknown
  }
  type Totals struct{ Images, Containers, Volumes, BuildCache int64 } // Images = ImagesDiskUsage.TotalSize (shared layers once)
  type Snapshot struct {
      Images, Containers, Volumes, BuildCache []Object
      Totals  Totals
      Partial bool      // true when built from lists only (sizes may be -1, no build cache)
      At      time.Time
  }
  func FromDiskUsage(du client.DiskUsageResult, at time.Time) Snapshot
  func FromLists(images []image.Summary, containers []container.Summary, volumes []volume.Volume, at time.Time) Snapshot
  ```

- [ ] **Step 1: Write synthetic fixtures**: `df-1.39.json` in the legacy shape (`LayersSize`, `Images`, `Containers`, `Volumes`, `BuildCache`) with: a tagged image used by a running container (compose project `shop`), a dangling unused image, two versions of `example/app` unused, a stopped container 3 days old, a volume used, a volume with `RefCount: 0`, a volume with `Size: -1`, two cache records (one `InUse`). `df-1.47.json` the same content in the same legacy shape (API < 1.52). `lists/*.json` the outputs of `/images/json`, `/containers/json?all=1`, `/volumes` for the same objects without sizes.
- [ ] **Step 2: Write failing tests**: `TestFromDiskUsage139` fetches via `client.DiskUsage(ctx, client.DiskUsageOptions{Containers:true, Images:true, Volumes:true, BuildCache:true, Verbose:true})` against `testdaemon.New(t,"1.39",…)` and asserts: `Totals.Images == LayersSize` of the fixture; dangling image `Dangling && Name == "<none>"`; image `Unique == Size-SharedSize`; the used image's `Users == []string{"shop-web-1"}`; the volume with size -1 keeps `Size == -1`; `Partial == false`. `TestFromListsIsPartial`: `Partial == true`, `BuildCache` empty, container sizes `-1`.
- [ ] **Step 3: Run** `go test ./internal/usage/`. Expected: FAIL.
- [ ] **Step 4: Implement** `FromDiskUsage` and `FromLists` (shared mapping helpers; `Users`/`Volumes` filled by joining containers' `ImageID` and `Mounts[].Name`).
- [ ] **Step 5: Run** tests. Expected: PASS.
- [ ] **Step 6: Commit** `✨ Build a disk usage snapshot from Docker data`, push.

### Task 5: Protection

**Files:**
- Create: `internal/usage/protect.go`, `internal/usage/protect_test.go`
- Modify: `main.go` (parse `--protect`)

**Interfaces:**
- Consumes: `Snapshot`, `Object` (Task 4).
- Produces:
  ```go
  const ProtectLabel = "ballast.protect"
  type Protection struct{ Names []string } // from --protect, trimmed, empty entries dropped
  func ParseProtect(s string) Protection
  func (p Protection) Apply(s *Snapshot) // sets Object.Protected
  ```

Rules (spec "Protection"): an object is protected when its label `ballast.protect` is `true`, or a name in `p.Names` equals its `Project` or is a case-insensitive substring of a container name or an image tag. Closure: a protected container protects its image (`ImageID`) and its mounted volumes. Nothing protected by default.

- [ ] **Step 1: Write failing tests** `TestProtect` on the Task 4 fixture: label on container `shop-web-1` → its image and its volume protected; `ParseProtect("shop")` → same closure even though the image has no compose label; `ParseProtect(" , ")` → nothing protected; substring `APP` protects both `example/app` tags.
- [ ] **Step 2: Run**, expect FAIL. **Step 3: Implement.** **Step 4: Run**, expect PASS.
- [ ] **Step 5: Commit** `✨ Protect objects by label or by name`, push.

### Task 6: Cleanup plans and estimates

**Files:**
- Create: `internal/usage/plan.go`, `internal/usage/plan_test.go`, `internal/usage/format.go`, `internal/usage/format_test.go`

**Interfaces:**
- Consumes: `Snapshot` with protection applied.
- Produces:
  ```go
  type Cleanup int
  const (CleanBuildCache Cleanup = iota; CleanDangling; CleanUnused; CleanStopped; DeleteOne)
  var Ages = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}
  type Plan struct {
      Cleanup     Cleanup
      Age         time.Duration
      Objects     []Object
      Estimate    int64
      Commands    []string // equivalent docker commands, one per line
      Approximate bool     // build cache: Docker decides at prune time
  }
  func Plans(s Snapshot, age time.Duration, now time.Time) []Plan // the four quick cleanups, in Cleanup order
  func DeletePlan(s Snapshot, o Object) (Plan, error)
  func Bytes(n int64) string     // decimal units, "?" for -1
  func FormatAge(d time.Duration) string // "1h", "24h", "7d"
  ```

Selections (spec table "Quick cleanups"), all excluding `Protected`: build cache = `!InUse && LastUsed < now-age`, estimate sum of `Size`, `Approximate: true`, command `docker builder prune --all --force --filter until=<FormatAge(age)>`; dangling = `Dangling && !InUse`, estimate sum of `Unique`, command `docker rmi <shortID>…`; unused = `!Dangling && !InUse && Created < now-age`, estimate sum of `Unique`, one `docker rmi <tag>` argument per tag; stopped = `State in {exited, created, dead} && Created < now-age`, estimate sum of `Size`, `docker rm <name>…`. `DeletePlan` errors with `protected`, with `volume is used by <names>` for a referenced volume, with `build cache records cannot be deleted one by one` for cache, and for a volume sets command `docker volume rm <name>`.

- [ ] **Step 1: Write failing tests**: `TestPlans24h` asserts each plan's object names, estimate and exact `Commands` on the fixture with a fixed `now`; `TestPlansExcludeProtected`; `TestPlansNeverVolumes` (no `KindVolume` in any plan); `TestDeletePlanErrors` for the three error cases; `TestBytes` table: `0→"0 B"`, `999→"999 B"`, `1500→"1.5 kB"`, `4_700_000_000→"4.7 GB"`, `48_800_000_000→"48.8 GB"`, `-1→"?"`.
- [ ] **Step 2: Run**, expect FAIL. **Step 3: Implement.** **Step 4: Run**, expect PASS.
- [ ] **Step 5: Commit** `✨ Plan quick cleanups with their estimates`, push.

### Task 7: Problems

**Files:**
- Create: `internal/usage/problems.go`, `internal/usage/problems_test.go`

**Interfaces:**
- Produces:
  ```go
  type ProblemKind int
  const (UnusedVolume ProblemKind = iota; LargeLayer; ManyVersions; LargeLog)
  type Problem struct{ Kind ProblemKind; Detail string } // Detail e.g. "writable layer 2.1 GB", "7 versions of example/app"
  type Thresholds struct{ LargeLayer int64; ManyVersions int; LargeLog int64 }
  var DefaultThresholds = Thresholds{LargeLayer: 1_000_000_000, ManyVersions: 5, LargeLog: 1_000_000_000}
  func DetectProblems(s *Snapshot, t Thresholds) // fills Object.Problems
  func CountProblems(s Snapshot) map[ProblemKind]int
  ```

ManyVersions: images grouped by repository (tag without `:tag`), flagged on every image of a group with `>= ManyVersions` images. LargeLog only when `LogSize >= 0`.

- [ ] **Step 1: Write failing tests** with thresholds lowered in the test (`ManyVersions: 2`, `LargeLayer: 1`) on the fixture: the `RefCount 0` volume has `UnusedVolume`; both `example/app` images have `ManyVersions` with detail `2 versions of example/app`; a container with `LogSize: -1` never gets `LargeLog`.
- [ ] **Step 2: Run**, FAIL. **Step 3: Implement.** **Step 4: Run**, PASS.
- [ ] **Step 5: Commit** `✨ Flag unused volumes, large layers and image sprawl`, push.

### Task 8: Execute a plan safely

**Files:**
- Create: `internal/clean/clean.go`, `internal/clean/clean_test.go`

**Interfaces:**
- Consumes: `usage.Plan`, `usage.FromLists`, `usage.Protection` (Tasks 4–6).
- Produces:
  ```go
  type Docker interface { // satisfied by *client.Client
      ImageList(context.Context, client.ImageListOptions) (client.ImageListResult, error)
      ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error)
      VolumeList(context.Context, client.VolumeListOptions) (client.VolumeListResult, error)
      ImageRemove(context.Context, string, client.ImageRemoveOptions) (client.ImageRemoveResult, error)
      ContainerRemove(context.Context, string, client.ContainerRemoveOptions) (client.ContainerRemoveResult, error)
      VolumeRemove(context.Context, string, client.VolumeRemoveOptions) (client.VolumeRemoveResult, error)
      BuildCachePrune(context.Context, client.BuildCachePruneOptions) (client.BuildCachePruneResult, error)
  }
  type Outcome int
  const (Removed Outcome = iota; AlreadyGone; Skipped; Failed)
  type Result struct{ Object usage.Object; Outcome Outcome; Reason string }
  type Report struct{ Results []Result; Reclaimed int64; ReclaimedByDocker bool }
  func Run(ctx context.Context, d Docker, p usage.Plan, prot usage.Protection, progress func(done, total int)) Report
  ```

Before deleting, `Run` lists images, containers (`All: true`) and volumes once, rebuilds with `usage.FromLists` + `prot.Apply`, and per object: missing → `AlreadyGone`; now protected or now in use → `Skipped` with reason; otherwise remove (images: each tag, or short ID when dangling) without force → `Removed`, or `Failed` with Docker's error message, and continue. `Reclaimed` sums the estimate of `Removed` objects. Build cache plan: one `BuildCachePrune(All: true, Filters: until=<age>)`; `Reclaimed = SpaceReclaimed`, `ReclaimedByDocker = true`. If the daemon rejects `until` (API 1.39), retry once with the `unused-for` filter; never prune without an age filter.

- [ ] **Step 1: Write failing tests** with an in-memory fake `Docker`:
  - `TestRunRemovesAndContinuesAfterRefusal`: second image removal returns `conflict: image is being used`; result order Removed, Failed (reason contains `being used`), Removed. (Review Focus 3.)
  - `TestRunAlreadyGone`: an object absent from the fresh lists → `AlreadyGone`, not counted in `Reclaimed`. (Review Focus 4.)
  - `TestRunSkipsNewlyProtected`: label added between plan and run → `Skipped`, no remove call.
  - `TestRunNeverForces`: every recorded call has `Force == false`; container removes have `RemoveVolumes == false`.
  - `TestBuildCachePruneFallsBack`: fake rejects `until` → second call uses `unused-for`; neither call has an empty filter set.
- [ ] **Step 2: Run**, FAIL. **Step 3: Implement.** **Step 4: Run**, PASS.
- [ ] **Step 5: Commit** `✨ Run cleanups with a fresh re-check and no force`, push.

### Task 9: Host mode readings

**Files:**
- Create: `internal/hostdisk/hostdisk.go`, `internal/hostdisk/hostdisk_test.go`, `internal/hostdisk/statfs_unix.go`

**Interfaces:**
- Produces:
  ```go
  type Disk struct{ Free, Total uint64; Known bool }
  func Read(dataRoot string) Disk                       // Known=false if dataRoot unreadable
  func LogSizes(dataRoot string, ids []string) map[string]int64 // <root>/containers/<id>/<id>-json.log; missing → absent
  func DataRoot(flag, dockerRootDir string, endpointIsUnixSocket bool) string // flag wins; else dockerRootDir if unix socket and readable; else ""
  ```

- [ ] **Step 1: Write failing tests**: `TestReadTempDir` (`Known` true, `Total > 0`); `TestReadMissing` (`Known` false); `TestLogSizes` with a temp tree; `TestDataRoot` table (flag wins; tcp endpoint → `""`; unreadable dir → `""`).
- [ ] **Step 2: Run**, FAIL. **Step 3: Implement** with `golang.org/x/sys/unix.Statfs` behind a `//go:build unix` file, and a stub returning `Known:false` elsewhere. **Step 4: Run**, PASS.
- [ ] **Step 5: Commit** `✨ Read free space and log sizes in host mode`, push.

### Task 10: Loader (fast lists, background df)

**Files:**
- Create: `internal/tui/load.go`, `internal/tui/load_test.go`

**Interfaces:**
- Consumes: `usage.*`, `hostdisk.*`, `testdaemon.New`.
- Produces (Bubble Tea messages and commands):
  ```go
  type listsLoadedMsg struct{ snap usage.Snapshot; err error }
  type dfDoneMsg struct{ snap usage.Snapshot; err error; took time.Duration }
  type tickMsg time.Time
  type Source interface { // *client.Client satisfies it
      clean.Docker
      DiskUsage(context.Context, client.DiskUsageOptions) (client.DiskUsageResult, error)
  }
  type loader struct{ src Source; prot usage.Protection; dataRoot string; scanning bool; started time.Time }
  func (l *loader) loadLists() tea.Cmd
  func (l *loader) startDF() tea.Cmd // returns nil when a df is already running
  func (l *loader) enrich(s *usage.Snapshot) // protection, problems, log sizes when dataRoot != ""
  ```

- [ ] **Step 1: Write failing tests**: `TestStartDFNeverTwice` (second `startDF` while scanning returns nil); `TestDFErrorKeepsLastSnapshot` drives `Update` of a minimal model holding a previous snapshot with `dfDoneMsg{err: …}` and asserts the snapshot is unchanged and `lastErr` set (Review Focus 2); `TestListsThenDF` against `testdaemon` with the Task 4 fixtures: first snapshot `Partial`, second not.
- [ ] **Step 2: Run**, FAIL. **Step 3: Implement.** **Step 4: Run**, PASS.
- [ ] **Step 5: Commit** `✨ Show lists at once and fill sizes when df returns`, push.

### Task 11: Hierarchy

**Files:**
- Create: `internal/tui/tree.go`, `internal/tui/tree_test.go`

**Interfaces:**
- Produces:
  ```go
  type Grouping int
  const (ByType Grouping = iota; ByProject)
  type SortBy int
  const (BySize SortBy = iota; ByName; ByAge)
  type Node struct {
      Label    string
      Size     int64 // sum of children for groups; -1 if any unknown and none known
      Count    int
      Object   *usage.Object // nil for groups
      Children []*Node
  }
  func Build(s usage.Snapshot, g Grouping, by SortBy) []*Node
  ```
  By type: `Images`, `Containers`, `Volumes`, `Build cache` (group size = `Totals` value, not the sum, so shared layers count once). By project: one node per `Project`, plus `(no project)` last; inside, objects sorted. `BySize` descending on `Size` (unknown last); the displayed size is the sorted size.

- [ ] **Step 1: Write failing tests**: `TestBuildByType` order and sizes on the fixture; `TestBuildByProject` has `shop` then `(no project)`, the image of `shop-web-1` sits under `shop`; `TestSortBySizeUnknownLast`.
- [ ] **Step 2: Run**, FAIL. **Step 3: Implement.** **Step 4: Run**, PASS.
- [ ] **Step 5: Commit** `✨ Group the snapshot by type or by compose project`, push.

### Task 12: Screens

**Files:**
- Create: `internal/tui/model.go`, `internal/tui/view_header.go`, `internal/tui/view_list.go`, `internal/tui/view_details.go`, `internal/tui/view_confirm.go`, `internal/tui/view_help.go`, `internal/tui/keys.go`, `internal/tui/model_test.go`, `internal/tui/testdata/*.golden`
- Modify: `main.go` (start the program after connecting)

**Interfaces:**
- Consumes: everything above.
- Produces: `func New(src Source, srv dockerhost.Server, prot usage.Protection, dataRoot string) tea.Model`, run by `main` with `tea.NewProgram(m).Run()`, alt screen on.

Behaviour (spec "UI", sketch included there): header lines (daemon name, host, Docker version, scan age or "scanning… 42s"; disk line or `free space: unknown (run on the host to see it)`; reclaimable line for the current age; problems count line); list of the current level with size, count, bar; details pane on `tab`; keys `enter` open, `esc` back, `s` cycle sort, `g` toggle grouping, `a` cycle age, `d` delete selected (confirm), `c` choose a quick cleanup (menu of the four plans, disabled with `waiting for disk usage…` while `Partial`), `!` list problems, `r` rescan, `?` help, `q` quit. Confirm screen: plan objects, estimate (prefixed `about` when `Approximate`), commands verbatim, `y` to run; volume delete requires typing the volume name. After a run: report screen with `Removed`/`AlreadyGone`/`Skipped`/`Failed` lines and `Reclaimed`, then rescan.

- [ ] **Step 1: Write failing golden tests** in `model_test.go` that drive the model with `tea.WindowSizeMsg{Width:80, Height:24}`, a fixture snapshot and key messages, and compare `View().Content` with ANSI stripped against `testdata/*.golden`: `home_80x24`, `images_open`, `confirm_unused`, `confirm_volume_typed`, `report_with_refusal`, `partial_home` (cleanup menu disabled), `home_60x20` with a 200-character tag (no line wider than 60, no panic; Review Focus 5). Add `TestNoColorHasGlyphs`: with `NO_COLOR=1`, the selected line starts with `▸` and protected objects show `[protected]`. Generate goldens with `go test ./internal/tui -update` once the rendering matches the spec sketch, and review them by eye before committing.
- [ ] **Step 2: Run**, FAIL. **Step 3: Implement** the model and views with Lip Gloss, following DESIGN.md for styling. **Step 4: Run**, PASS.
- [ ] **Step 5: Manual check** against a local daemon: `mise run build && ./ballast`; then against a remote one with `--context`. Record a vhs GIF into `docs/demo.gif` from a synthetic daemon (no real names).
- [ ] **Step 6: Commit** `✨ Add the ballast screens`, push.

### Task 13: Release: binaries, Homebrew, image

**Files:**
- Create: `.goreleaser.yaml`, `.github/workflows/release.yml`, `Dockerfile`
- Modify: `README.md`

- [ ] **Step 1:** `.goreleaser.yaml` mirroring glane's (CGO disabled, linux/darwin × amd64/arm64, no windows, `-X main.version`, `brews` to `jcgay/homebrew-jcgay`), plus a `dockers_v2` (or the current GoReleaser equivalent) entry pushing `ghcr.io/jcgay/ballast:{{ .Version }}` and `latest` for linux/amd64 and linux/arm64. `Dockerfile`: `FROM scratch`, copy the binary, `ENTRYPOINT ["/ballast"]`.
- [ ] **Step 2:** `release.yml` mirroring glane's, with `packages: write` permission and a `docker/login-action` step for ghcr.io.
- [ ] **Step 3:** README "Install" (brew, binary, image) and "Run on the host" with `docker run --rm -ti -v /var/run/docker.sock:/var/run/docker.sock -v /var/lib/docker:/var/lib/docker:ro ghcr.io/jcgay/ballast`, "Protect" (label and `--protect`), "Safety" (from PRODUCT.md principles).
- [ ] **Step 4: Run** `goreleaser check` and `goreleaser release --snapshot --clean`. Expected: archives and a local image built. Run the image against the local socket and check the header shows a known free space.
- [ ] **Step 5: Commit** `👷 Release binaries, Homebrew formula and image`, push.
