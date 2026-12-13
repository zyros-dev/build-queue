# build queue (`bq`)

A build queue for coding agents, on machines you own.

Several agents working on the same project all want to build and test at once.
On one machine that means they fight over cores and memory, and builds that
would take a minute alone take ten together or get killed. `bq` gives them a
queue: each agent runs `bq build`, waits its turn, and gets its output and exit
code back.

- **Uncommitted files build.** `bq build` sends the folder as it is, not a pushed commit.
- **Workspaces stay warm.** Each project keeps its folder and caches on the worker between builds, so only changed files are uploaded and compilers reuse their earlier work.
- **The queue is sized, not counted.** Each build gets its own pinned cores and a memory reservation based on what it used last time, so builds run side by side only when they fit.
- **Any language.** A build is a shell command in a container image.

The name and logo are placeholders.

![Overview: one worker, two builds running, one waiting with its reason, and recent results](docs/screenshots/overview.png)

A worker's page shows which build holds which cores, and its history:

![Workers page: core map coloured per build, memory and disk bars, and history charts](docs/screenshots/workers.png)

Each build has its facts and live output:

![Build page: status, cores, reserved memory and the streaming log](docs/screenshots/build.png)

## Quick start

You need Docker (Docker Desktop, OrbStack or Colima on macOS; Docker Engine on
Linux), Go 1.27 or newer, Node 22 or newer and pnpm to build from source.

```bash
make build
```

```bash
./bin/bq server
```

The server adds this machine as the first worker and serves the web page at
<http://127.0.0.1:8743>. Then, in a project:

```bash
bq init
```

Edit `.bq.json`:

```json
{
  "workspace": "my-api",
  "image": "rust:1.90",
  "run": "cargo test --jobs $BQ_CPUS",
  "cpus": 4,
  "gpu": false,
  "cache": ["/usr/local/cargo/registry"],
  "artifacts": ["target/release/my-api"]
}
```

```bash
bq build
```

| Field | Meaning |
|---|---|
| `workspace` | The name of this project's warm folder on the worker. |
| `image` | The container image the build runs in. |
| `run` | The command, run with `sh -c` in `/workspace`. `$BQ_CPUS` is the number of cores it was given. |
| `cpus` | Cores to pin for the build. |
| `gpu` | Run only on a worker marked as having an NVIDIA GPU, with the GPU passed in. |
| `cache` | Absolute paths outside the workspace to keep between builds. Paths inside the workspace are kept already. |
| `artifacts` | Paths inside the workspace to collect after a passing build (`bq artifacts <id>`). |

Tell your agents to build with `bq build` instead of running the build
themselves. It prints the build's output and exits with its exit code.

## How the queue decides

- One build per workspace at a time. Submitting again replaces the workspace's running or waiting build.
- A workspace's first build runs with the machine to itself so its memory use can be measured.
- After that it reserves its measured peak plus a margin (25% by default) and its pinned cores, and runs beside other builds when both fit.
- A build that runs out of memory runs once more with the machine to itself.
- Builds start in arrival order. A later build may start first when it fits and the one ahead does not, but only a few times before everything behind has to wait.
- A workspace builds on the worker that holds its cache.
- Caches unused for 14 days are deleted.

Each waiting build shows the reason it is waiting, in `bq status` and on the web page.

## More workers

The server reaches a worker's Docker over SSH, so a worker needs only Docker
and an SSH login that can run it. Nothing is installed on the worker.

```bash
bq worker add forge ssh://nick@forge.lan --gpu --disk-gb 400
```

`--disk-gb` is a label, not a limit: the page warns when the worker's Docker
disk use passes it. Every command to a worker opens an SSH connection, so
connection sharing (`ControlMaster auto`, `ControlPersist 10m` in
`~/.ssh/config`) makes a real difference.

## Sharing it with other people

By default the server listens only on its own machine and nobody signs in.
To let others in:

```bash
bq server --shared
```

Every request then needs a user token. The first start prints the admin's
token once. Add people on the Users page or with `bq user add <name>`; either
way you get a block of Markdown instructions, with their token and the
server's address, to send them. Tokens are stored hashed.

Anyone who can submit builds can run containers on your workers, so only add
people you would give a shell on those machines. Put the server behind HTTPS
(a reverse proxy or Tailscale) before using it across an untrusted network.

## Layout

```
cmd/bq/              the one binary: server and command-line tool
internal/sched/      which builds start now (pure: values in, plan out)
internal/snapshot/   file lists and what changed between two (pure)
internal/store/      SQLite, the only place with SQL
internal/docker/     runs containers through the docker command
internal/engine/     ties sched, store and docker together; samples workers
internal/server/     HTTP API and the embedded web page
internal/client/     Go client for the API
internal/project/    reads a project folder on the user's machine
web/src/theme/       every colour, as JSON, looked up by key
web/src/locales/     every piece of text, as JSON, looked up by key
web/src/clients/     the only code that calls the server
web/src/state/       server state (TanStack Query) and browser state
web/src/lib/         pure helpers
web/src/components/  shared view pieces
web/src/pages/       one file per page
```

To change the colour scheme, edit or add a file in `web/src/theme/`. To add a
language, copy `web/src/locales/en.json` and list it in `locales/index.ts`.

## Developing

```bash
make check
```

That runs gofmt, go vet, golangci-lint (staticcheck, errcheck, gosec and
others), govulncheck and the Go tests with the race detector, then TypeScript
in strict mode, Biome and the frontend tests.

For the page with live reload, run `bq server` and then:

```bash
make dev
```

## Not done yet

- Single sign-on for the web page. Tokens cover agents and the command line.
- Releases as downloadable binaries; for now it builds from source.
- GPU sampling is written but has not been run on a machine with a GPU.
- Remote workers over SSH use the same code as the local worker but have only been exercised locally.
- Builds run Linux containers, so macOS workers produce Linux binaries.
