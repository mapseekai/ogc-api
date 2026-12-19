# Release assessment, October 15, 2026

English · [简体中文](release-readiness-2026-10-15.zh-CN.md) · [Documentation](README.md)

> Historical assessment. The [Go module release policy](release-policy.md) applies from v0.1.0. See [known issues](../KNOWN_ISSUES.md) for unresolved results.

The service still had two direct WMTS failures after the [October suite run](cite-results-2026-10-15.md). Maps and Coverages cleared 14 earlier failures against development definitions. The team kept skips, inherited failures, and CONTINUE outcomes separate.

## Engineering checks

`GOTOOLCHAIN=go1.27.2 ./scripts/check.sh --consumers` passed 32 groups. The team tested the standalone core with Go 1.24.0, `GOWORK=off`, and `CGO_ENABLED=0`. It reran the loopback tests and pinned the analysis toolchain to address the [previous environment issues](release-readiness-2026-10-14.md).

The archive split the final Maps and Coverages work into `.artifacts/cite-20261015-maps/` and the WMS and WMTS evidence into `.artifacts/cite-20261015-all/`. The engineering summary was `project-check-report.json`.

## Requirements for a final release

1. Resolve both original WMTS 1.11 exception assertions. Track [issue 99](https://github.com/opengeospatial/ets-wmts10/issues/99). Disclose skips, inconclusive outcomes, development suites, and manual checks. Disabling the operation cannot count as a pass.
2. Confirm the project license and the distribution rights for test data and schemas. The repository lacked a project license on the assessment date. The [MIT license](../LICENSE) and [third-party notices](../THIRD_PARTY_NOTICES.md) were added later.
3. Check remote CI for the exact release commit. Keep the results with the release record.
4. Confirm the version, tag, release notes, API changes, and real core dependency used by the standalone examples.

The review excluded sustained production GIS load, persistent job recovery, native Linux and Windows runtime testing, and certification. See [the subsequent technical preview](release-v0.1.0-rc.1.md).
