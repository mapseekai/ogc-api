# Set up the development workspace

English · [简体中文](dependency-baseline.zh-CN.md) · [Documentation](README.md)

Use Go 1.25.0 or later for the workspace. The core module supports Go 1.24.0 without the workspace. Install Python 3 with venv, Make, and `xmllint`. On Ubuntu, `libxml2-utils` provides `xmllint`.

## Install the tools

Run these commands at the repository root.

```bash
python3 -m venv .artifacts/tools-venv
.artifacts/tools-venv/bin/pip install ruff==0.9.10
export PATH="$PWD/.artifacts/tools-venv/bin:$PATH"

make tools
```

The [Makefile](../Makefile) installs tools under `.artifacts/tools` with Go 1.27.2 and `GOWORK=off`. Allow the Go command to download that toolchain on the first run. Your chosen Go version still runs the tests. Use `GOIMPORTS` and `STATICCHECK` to override executable paths.

| Tool or dependency | Pinned version | Purpose |
| --- | --- | --- |
| goimports | x/tools v0.51.0 | Import grouping |
| Staticcheck | v0.8.2 | Static analysis compatible with Go 1.27 export data |
| apidiff | x/exp v0.0.0-20261218190411-d2ce13eaf1d9 | Public declaration comparison |
| Ruff | 0.9.10 | Python formatting |
| Fiber | v3.5.0 | Separate example module with fasthttp v1.73.0 |
| Gin | v1.12.0 | Separate example module |

## Choose a check

| Command | Result |
| --- | --- |
| `make test` | Tests all three workspace modules |
| `make fmt` | Updates both languages' compatibility tables and formats Go, Python, and Go examples |
| `make schema` | Validates XML fixtures against [pinned definitions](schemas.lock.json) |
| `make check` | Runs project checks without the external consumer |
| `./scripts/check.sh --consumers` | Adds isolated builds, module verification, and an external request |
| `make apidiff` | Compares against [the published baseline](public-api.md) |
| `make tidy` | Updates each module's manifests with the workspace off |

Inspect `.artifacts/check/report.json` for commands, exit codes, durations, and log names. CI runs Go 1.25.x, 1.26.x, and 1.27.x. Only the last job runs apidiff. The [workflow](../.github/workflows/check.yml) also tests the minimum core with CGO disabled.

## Run and diagnose fuzz checks

`make check` runs the seed corpus in the normal Go tests, then fuzzes 12 targets with two workers each. [The check script](../scripts/check.py) selects `-fuzztime` from `go env GOVERSION`. Older Go coordinators can return `context deadline exceeded` when a timed run ends ([Go issue 75804](https://go.dev/issue/75804), [1.26.12 backport](https://go.dev/issue/82362)).

| Toolchain | Budget per target |
| --- | --- |
| Go 1.25.x and 1.26.0 through 1.26.11 | Execution count from `FUZZ_TARGETS` |
| Go 1.26.12 and later stable releases | `3s` |
| Development, prerelease, or unrecognized version | Execution count from `FUZZ_TARGETS` |

Counts approximate three seconds of work with two workers. They vary by target. For `FuzzParseQuery` we rounded 100,739 executions from [a CI run](https://github.com/mapseekai/ogc-api/actions/runs/50586078598/job/156089525950) to `100000x`. Parallel workers can finish slightly over budget. The runner stops each command after 120 seconds, including compilation and input minimization. An outer timeout exits with code 124. Any failure stops the checks without retrying.

Run the policy tests and the Go 1.25 query check from the repository root.

```sh
python3 scripts/check_test.py
go test -run='^$' -fuzz='^FuzzParseQuery$' -fuzztime=100000x -parallel=2 ./features
```

### Investigate a failure

1. Save `.artifacts/check/` before rerunning locally. For a failed CI matrix job, download `check-go-<matrix.go>-<run_id>-<run_attempt>` within 14 days. It includes the available `report.json`, `check-runner.log`, `fuzz-*.log` and new failure inputs under `corpus/`.
2. Match `analysis_toolchain` and the failed command in `report.json`. Check `timed_out` and the last `fuzz_executions` value. A null count means Go printed no execution total. An inner Go deadline can still leave a failing input.
3. If `samples` lists an input, copy it from `corpus/` to the same relative path in a clean checkout at the failing revision. Run the `go test -run` command from the log in that package. For a query input, `go test -count=1 -run '^FuzzParseQuery$' ./features` replays all saved seeds. If Go saved no input, repeat the exact command in the report and retain the original log.

## Reproduce a consumer build

The Gin and Fiber modules both require `github.com/mapseekai/ogc-api@v0.2.1`. By default, `go.work` maps that version to the local checkout. To check the version a user downloads, run these commands from the repository root.

```sh
GOWORK=off CGO_ENABLED=0 go test -count=1 ./...
(cd examples/gin && GOWORK=off go test -mod=readonly ./...)
(cd examples/fiber3 && GOWORK=off go test -mod=readonly ./...)
```

Use `make consumers` for the standalone builds and `go mod tidy -diff` checks too. Local replacements can remove the release checksums from the example modules. Keep replacement directives in the workspace.

## Historical toolchain check

On October 15, 2026, the working tree based on `4100269` passed 32 checks on Linux amd64 with Go 1.25.14, 1.26.9, and 1.27.2. Go 1.24.0 passed the isolated core tests. Staticcheck v0.8.0 could not read export data version 5. Version 0.8.2 resolved that error.
