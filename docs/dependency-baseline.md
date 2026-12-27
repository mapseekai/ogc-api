# Set up the development workspace

English · [简体中文](dependency-baseline.zh-CN.md) · [Documentation](README.md)

Use Go 1.25.0 or later for the workspace. The core module supports Go 1.24.0 without the workspace. `make test` supports Python 3.8 or later. For the full checks, install Python 3.9 or later with venv, Make, and `xmllint`. On Ubuntu, `libxml2-utils` provides `xmllint`.

## Go modules

| Module | `go` directive | Purpose |
| --- | --- | --- |
| Root `github.com/mapseekai/ogc-api` | 1.24.0 | Protocols, catalogs, engines, and response interfaces |
| `examples/fiber3` | 1.25.0 | Fiber adapter and tests |
| `examples/gin` | 1.25.0 | Gin adapter and tests |
| `go.work` | 1.25.0 | Combined local development across all three modules |

The core module uses only the Go standard library. The Gin and Fiber example modules manage their own framework dependencies, while the standard HTTP example reuses the shared `net/http` helper.

CI runs full checks on Ubuntu with Go 1.25.x, 1.26.x, and 1.27.x. Only the Go 1.27.x job runs `make lint` and `apidiff`. The [workflow](../.github/workflows/check.yml) also tests the root module with Go 1.24.0, `GOWORK=off`, and `CGO_ENABLED=0`.

## Pinned dependencies and tools

| Tool or dependency | Pinned version | Purpose |
| --- | --- | --- |
| Fiber | `github.com/gofiber/fiber/v3 v3.5.0` | Fiber example module |
| fasthttp | `github.com/valyala/fasthttp v1.73.0` | Underlying HTTP and stream lifetime for Fiber |
| Gin | `github.com/gin-gonic/gin v1.12.0` | Gin example module |
| goimports | `golang.org/x/tools v0.51.0` | Import grouping and Go formatting |
| golangci-lint | 2.16.0 | Standard linters across all three modules, including tests |
| Staticcheck | `honnef.co/go/tools v0.8.2` | Static analysis compatible with Go 1.27 export data |
| apidiff | `golang.org/x/exp v0.0.0-20261218190411-d2ce13eaf1d9` | Public Go declaration comparison |
| Ruff | 0.9.10 | Python formatting |
| Python 3.8+ for `make test`, 3.9+ for full checks | `scripts/` | Check orchestration, XML validation, and compatibility tables |
| xmllint | System package | Local DTD and XSD validation |

Transitive dependencies and checksums are recorded in each module's `go.mod` and `go.sum`.

## Install the tools

Run these commands at the repository root.

```bash
python3 -m venv .artifacts/tools-venv
.artifacts/tools-venv/bin/pip install ruff==0.9.10
export PATH="$PWD/.artifacts/tools-venv/bin:$PATH"

make tools
```

The [Makefile](../Makefile) builds `goimports`, `staticcheck`, and `apidiff` into `.artifacts/tools` using `GOTOOLCHAIN=go1.27.2` and `GOWORK=off`. Allow the Go command to download that toolchain on the first run. [Staticcheck 2026.2.2 (v0.8.2)](https://github.com/dominikh/go-tools/releases/tag/2026.2.2) supports Go 1.27.2 export data, and `goimports` pins the matching `x/tools v0.51.0` tag. Staticcheck, `go vet`, tests, race checks, fuzzing, builds, and consumer checks still run under the Go version selected by your environment. Override tool paths with `GOIMPORTS` and `STATICCHECK`.

`make lint-tool` downloads the upstream Linux or macOS archive for the host architecture, checks its SHA-256 digest and installs the binary in `.artifacts/tools`. It requires curl, tar and shasum. `make tools` includes this step and `make go-tools`. If you already have the pinned linter, run only `make go-tools`. `make lint` prefers the local binary and falls back to PATH. Set `GOLANGCI_LINT` to override the path.

[The lint configuration](../.golangci.yml) excludes four style suggestions and checks errors in tests. Standalone Staticcheck and `go vet` still run in each module.

## Choose a check

| Command | Result |
| --- | --- |
| `make fmt` | Updates both languages' compatibility tables and formats Go, Python, and Go snippets in Markdown |
| `make test` | Tests all three workspace modules |
| `make schema` | Validates XML fixtures against [pinned definitions](schemas.lock.json) |
| `make lint` | Runs golangci-lint for every module in `go.work` |
| `make check` | Runs project checks without the external consumer |
| `./scripts/check.sh --consumers` | Runs the original checks with isolated consumers. Run `make lint` separately |
| `make apidiff` | Compares against [the published baseline](public-api.md) |
| `make tidy` | Updates each module's manifests with the workspace off |

`go run scripts/check_go.go` checks test file pairing, declaration order, test helper markers, receiver consistency, and exported GoDoc. Logs and machine-readable summaries are written to `.artifacts/check/` (`report.json` records commands, exit codes, durations, and log names). Build outputs live in `.artifacts/check/build/`. Official XML schemas and DTDs live in `testdata/schemas/` with sources and SHA-256 digests pinned in [schemas.lock.json](schemas.lock.json).

Text formatting follows `.editorconfig` (UTF-8, LF line endings, trailing newline, and trimmed trailing whitespace). Default listen address for examples is `127.0.0.1:8080`, overridable with `OGC_ADDR`.

## Run and diagnose fuzz checks

`make check` runs the seed corpus in normal Go tests, then fuzzes 12 targets with two workers each. [The check script](../scripts/check.py) selects `-fuzztime` from `go env GOVERSION`. Older Go coordinators can return `context deadline exceeded` when a timed run ends ([Go issue 75804](https://go.dev/issue/75804), [1.26.12 backport](https://go.dev/issue/82362)).

| Toolchain | Budget per target |
| --- | --- |
| Go 1.25.x and 1.26.0 through 1.26.11 | Execution count from `FUZZ_TARGETS` |
| Go 1.26.12 and later stable releases | `3s` |
| Development, prerelease, or unrecognized version | Execution count from `FUZZ_TARGETS` |

Counts approximate three seconds of work with two workers and vary by target. For `FuzzParseQuery`, 100,739 executions from [a CI run](https://github.com/mapseekai/ogc-api/actions/runs/50586078598/job/156089525950) were rounded to `100000x`. Parallel workers can finish slightly over budget. The runner stops each command after 120 seconds, including compilation and input minimization. An outer timeout exits with code 124. Any failure stops the checks without retrying.

Run the policy tests and the Go 1.25 query check from the repository root.

```sh
python3 scripts/check_test.py
go test -run='^$' -fuzz='^FuzzParseQuery$' -fuzztime=100000x -parallel=2 ./features
```

### Investigate a failure

1. Save `.artifacts/check/` before rerunning locally. For a failed CI matrix job, download `check-go-<matrix.go>-<run_id>-<run_attempt>` within 14 days. It includes `report.json`, `check-runner.log`, `fuzz-*.log`, and any new failure inputs under `corpus/`.
2. Match `analysis_toolchain` and the failed command in `report.json`. Check `timed_out` and the last `fuzz_executions` value. A null count means Go printed no execution total. An inner Go deadline can still leave a failing input.
3. If `samples` lists an input, copy it from `corpus/` to the same relative path in a clean checkout at the failing revision. Run the `go test -run` command from the log in that package. For a query input, `go test -count=1 -run '^FuzzParseQuery$' ./features` replays all saved seeds. If Go saved no input, repeat the exact command in the report and retain the original log.

## Reproduce a consumer build

The Gin and Fiber modules both require `github.com/mapseekai/ogc-api@v0.2.6` and retain its checksums in `go.sum`. By default, `go.work` maps that version to the local checkout. To check the published version a user downloads, run these commands from the repository root.

```sh
GOWORK=off CGO_ENABLED=0 go test -count=1 ./...
(cd examples/gin && GOWORK=off go test -mod=readonly ./...)
(cd examples/fiber3 && GOWORK=off go test -mod=readonly ./...)
```

Use `make consumers` for standalone builds and `go mod tidy -diff` checks as well. Do not replace dependencies with local module paths during tidying, because that drops release checksums from the example modules. Keep `replace` directives in `go.work`.

After upgrading a framework, retest request data lifetimes, deferred stream writes, context cancellation, and real TCP contracts. After upgrading tools, run formatting and Staticcheck and retain the toolchain version and command logs.

## Historical toolchain check

On October 15, 2026, the working tree based on `4100269` passed full checks on Linux amd64 using `GOTOOLCHAIN=local ./scripts/check.sh --consumers` with `GOMAXPROCS=3` and `GOFLAGS=-p=3`.

| Go version | Scope | Result |
| --- | --- | --- |
| 1.24.0 | `GOWORK=off CGO_ENABLED=0 go test -count=1 ./...` (isolated core) | Pass |
| 1.25.14 | Three-module full check and isolated consumers | 32/32 pass |
| 1.26.9 | Three-module full check and isolated consumers | 32/32 pass |
| 1.27.2 | Three-module full check and isolated consumers | 32/32 pass |

At that revision, the check covered 10 fuzz targets. Staticcheck v0.8.0 failed on Go 1.27.2 with `export data version 5 is greater than maximum supported version 4`. Version 0.8.2 resolved that error. Machine reports and logs are saved in `.artifacts/toolchain-validation/`.
