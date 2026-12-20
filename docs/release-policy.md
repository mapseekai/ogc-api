# Release policy for the Go module

English · [简体中文](release-policy.zh-CN.md) · [Documentation](README.md)

Starting with v0.1.0, this policy supersedes the [October 15 assessment](release-readiness-2026-10-15.md#requirements-for-a-final-release) for releases of `github.com/mapseekai/ogc-api`. That assessment required two original WMTS assertions to pass. The module can now ship with a documented suite discrepancy, subject to the checks below. The original outcomes remain on record.

## Before tagging

1. Define the supported operations and versions in the [protocol matrix](compatibility.md). Record API and behavior changes, migration steps, and [known issues](../KNOWN_ISSUES.md) in English and Chinese. Block the release for a reproducible defect in a promised operation, data corruption, or an undocumented breaking change.
2. Run `./scripts/check.sh --consumers` and `make apidiff` against the previous published baseline. Test the core at the declared Go minimum with `GOWORK=off` and `CGO_ENABLED=0`. Verify the example modules independently against a published dependency. Check the license, [third-party notices](../THIRD_PARTY_NOTICES.md), and bundled validation files.
3. Merge the pull request. Verify every remote check on the exact merged commit. Tag that commit only after all checks pass. Link the commit and CI run from the GitHub release.

## Handling conformance evidence

A library release covers the documented operations. Certification concerns the deployed service, including its adapters, providers, and data. Claim only the conformance classes verified for that deployment.

When a suite conflicts with the specification or leaves coverage uncertain, record the suite version, original outcome, user impact, available evidence, and retest plan. Preserve the specified behavior, test it locally where possible, and limit the claim to what the evidence supports. A confirmed library defect in the supported scope still blocks release.

For v0.1.0, this applies to the WMTS pixel assertions and the incomplete Features evidence. The [issue register](../KNOWN_ISSUES.md) explains what clients can expect. Keep official runs, modified suites, development snapshots, and manual checks separate. Never count a skipped or disabled operation as passing.

## After publication

Verify the tag through a public Go proxy with an empty module cache. Check the module checksum, run the README example and exercise the HTTP examples with that version. Check the tag workflow and retain the verification results. Advance example requirements, workspace replacement and the API baseline together once the version resolves. If a published artifact needs a correction, issue a new version and leave the old tag intact.
