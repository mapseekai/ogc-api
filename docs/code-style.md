# Contribution conventions

English · [简体中文](code-style.zh-CN.md) · [Documentation](README.md)

These conventions govern Go source files, tests, and bilingual documentation in `ogc-api`. They supplement the checks enforced by `make fmt`, `go run scripts/check_go.go`, and Staticcheck.

## Naming and file layout

Use short lowercase package names and `snake_case.go` filenames. Keep `ID`, `URL`, and `HTTP` capitalized in identifiers, as in `userID`. Exported names use `PascalCase`; unexported names use `camelCase`. Group files by responsibility instead of splitting mechanically by line count.

Order declarations from top to bottom so callers read public contracts before implementation details:

1. Package comment, package clause, and imports (standard library, third-party dependencies, and project packages).
2. File-level constants.
3. Primary types and exported entry points, ordered as request, response, and error for a given API.
4. Supporting types, constructors, public methods, and private helpers. Place callers before the helpers they invoke, with formatting and lookup utilities last.

## Simplicity and reuse

Reuse the Go standard library, existing dependencies, and shared protocol helpers before adding new code. Merge logic only when semantics match and must evolve together. Do not add speculative abstractions, registries, compatibility layers, or configuration flags for hypothetical future needs. Keep control flow direct and avoid unnecessary wrappers.

## Go rules

- Use a consistent receiver name for each type. Use pointer receivers for mutable state and structs that contain locks.
- Keep interfaces small and defined by the methods the caller uses. Do not add an interface for every struct.
- Write GoDoc for exported types, functions, and methods. Document zero values, mutations, ownership, cancellation, and concurrency requirements where they affect callers.
- Pass `ctx context.Context` as the first parameter for functions that need cancellation, and propagate it instead of substituting `context.Background()`.
- Put `error` as the last return value and return early on failure. Do not use `panic` for ordinary business failures.
- Schedule `defer` right after acquiring a resource that needs closing. Inside loops, release each iteration's resource before the next iteration rather than deferring to function exit.
- Keep ordinary functions synchronous. When starting a goroutine, define its exit condition and who receives its result and error.

## Boundaries and errors

Keep web framework handlers in `examples/`. Do not import web frameworks, GIS engines, databases, or storage SDKs from protocol packages.

Validate external inputs at the boundary. Do not repeat checks internally once an invariant is established. Preserve missing, empty, and invalid values when they carry different protocol meanings. Wrap causes with `%w` when callers need to inspect them, and use `errors.Is` and `errors.As` instead of matching error text. Handle each error once at the layer that can act on it.

Document who closes each stream, and test failures both before and after ownership transfer. Preserve limits, isolation, and authorization checks during refactoring.

## Regression tests and verification

Pair each source file with a same-directory `_test.go` file, such as `request.go` and `request_test.go`. Combine unit, regression, stress, fuzz, and benchmark tests in that file instead of creating separate `audit`, `review`, `regression`, or `stress` test files. Put constants first, then tests, examples, fuzz targets, and benchmarks, with shared helpers at the end.

Use table-driven tests with `t.Run`, and call `t.Helper()` in test helpers. Core package tests should prefer the public package interface.

For protocol changes, test request parsing, advertised metadata, and error responses. Add the failing case before changing the implementation. Run the focused package tests, then [the repository checks](dependency-baseline.md#choose-a-check). Run `go run scripts/check_go.go` to verify test pairing, declaration order, helper markers, receiver consistency, and exported GoDoc.

## Documentation

Write the default Markdown page in English and place its Chinese companion beside it with the suffix `.zh-CN.md`. Include a language switch at the top of each page. Give commands a working directory and an expected result, and note when an example requires a configured backend.

Edit both compatibility manifests before running `make fmt`. Follow [EditorConfig](../.editorconfig) for indentation and line endings. Inspect `git diff` to keep changes focused.
