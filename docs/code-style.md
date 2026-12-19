# Contribution conventions

English · [简体中文](code-style.zh-CN.md) · [Documentation](README.md)

## Go code

- Use short lowercase package names and `snake_case.go` filenames. Keep `ID`, `URL`, and `HTTP` capitalized in identifiers.
- Use a consistent receiver name for each type. Use pointer receivers for mutable state and values that contain locks.
- Put package documentation before the package clause. Group imports into standard library, external dependencies, and project packages.
- Put constants before types. Keep constructors and public operations near the types they describe. Place implementation helpers after their callers.
- Write GoDoc for exported types, functions, and methods. State zero values, mutation, ownership, cancellation, and concurrency requirements where they affect callers.

## Boundaries and errors

Keep framework handlers in examples. Reuse an existing protocol helper when both callers need the same behavior. A provider interface should require only the methods the caller uses.

Validate external data at entry. Preserve missing, empty, and invalid values when they have different protocol meanings. Wrap causes with `%w` when callers need to inspect them. Use `errors.Is` and `errors.As`. Log a failure once at the boundary that can act on it.

Document who closes each stream. Test failures before and after ownership transfers. Keep limits and authorization checks in place during refactoring.

## Regression tests

Pair `request.go` with `request_test.go` in the same directory. Use the public package interface for core tests when possible. Put constants first, then tests, examples, fuzz targets, and benchmarks. Keep shared helpers at the end. Call `t.Helper()` in test helpers.

For protocol changes, exercise request parsing, advertised metadata, and error responses. Add the failing case before changing the implementation. Run the focused package tests, then [the repository checks](dependency-baseline.md#choose-a-check).

## Documentation

Write the default Markdown page in English. Keep its Chinese companion beside it with the suffix `.zh-CN.md`. Link to the matching language and include a switch at the top. Give commands a working directory and an expected result. Identify examples that require a configured backend.

Edit both compatibility manifests before running `make fmt`. Check `git diff` for unrelated changes. Follow [EditorConfig](../.editorconfig) for indentation and line endings. Run `go run scripts/check_go.go` to check Go declarations and test layout.
