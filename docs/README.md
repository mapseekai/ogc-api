# Documentation

English · [简体中文](README.zh-CN.md)

Use this index to find guides, lookup tables, architecture notes, and archived records.

## Start here

If you are new to `ogc-api`, follow these three steps:

1. [Run the sample service](../README.md#run-the-sample-service) and call a live endpoint.
2. [Publish an OGC API](ogc-api.md) or [connect a WMS or WMTS backend](provider-guide.md) to expose your own data.
3. [Connect an HTTP server](adapter-guide.md) to wire the engine into `net/http`, Gin, or Fiber.

## How-to guides

Task-focused guides for integrating, configuring, and verifying a service.

- [Publish an OGC API](ogc-api.md). Build a catalog, bind Features, Tiles, Maps, Coverages, or Processes, and replace snapshots without dropping active requests.
- [Publish a collection directory and OpenAPI document](api-publication.md). Supply authorized metadata and describe public operations without binding a backend.
- [Connect an HTTP server](adapter-guide.md). Forward headers and paths to the engine, stream `response.Plan`, call `Finish`, and run TCP adapter tests.
- [Connect a WMS or WMTS backend](provider-guide.md). Register layers, styles, dimensions, and tile grids, then return bytes or streams from callbacks.
- [Map WFS filter references and preserve GeoJSON](wfs-options.md). Translate aliases and control feature representations.
- [Configure coordinate systems for Features](features-crs.md). Enable native axes, separate `bbox-crs` and output `crs`, and emit `Content-Crs`.
- [Filter features with CQL2](features-filtering.md). Configure queryables, parse CQL2 Text and JSON into typed expressions, and apply filter budgets.
- [Extend CQL2 Text](cql2-extensions.md). Resolve fields on demand, recover literal spellings, and round-trip typed expressions.
- [Page through features and catalogs](pagination.md). Return cursors or optional offsets for items, collections, processes, and jobs.
- [Handle conditional reads](conditional-responses.md). Forward `If-None-Match` and `Accept-Encoding`, return 304 or optional 204 responses, and merge `Vary`.
- [Size a deployment for concurrent requests](high-concurrency.md). Set admission limits, timeouts, and memory budgets, and drain replaced providers.
- [Run OGC conformance tests](cite.md). Run the CITE host and local ETS tooling against your service.

## Reference

Factual lookup tables for protocol rules, packages, tooling, and limits.

- [Protocol support](compatibility.md). Version matrix, wire rules, axis ordering, dimensions, and default limits for WMS, WMTS, WFS, WCS, and OGC APIs.
- [Public Go packages](public-api.md). Exported packages, stability boundaries, and the API comparison scope.
- [Set up the development workspace](dependency-baseline.md). Required Go versions, pinned tools, workspace modules, and check commands.
- [Contribution conventions](code-style.md). Formatting, naming, import grouping, and testing rules.
- [Known issues](../KNOWN_ISSUES.md). Active limitations and conformance gaps in `v0.2.7`.

## Architecture and decisions

Explanations of how the library works and why key tradeoffs were chosen.

- [How a request reaches a provider](architecture.md). Request flow across `api.Engine` and `server.Engine`, snapshot publication, and response ownership.
- [Protocol decisions and sources](standards-decisions.md). Standard documents, fixed schemas, and protocol semantics behind the implementation.
- [Where the protocols share code](ponytail-review.md). Shared helpers and boundaries that avoid duplicating logic across protocol packages.
- [Release policy for the Go module](release-policy.md). Versioning rules and the line between library checks and OGC service certification.

## Release notes

Read the latest release notes and [changelog](../CHANGELOG.md) before upgrading.

- [v0.2.7 release notes](release-v0.2.7.md). WMS operation links, spatial validation, stream cleanup and reusable feature queries.
- [v0.2.6 release notes](release-v0.2.6.md). WFS property approval, paging limits and numeric forwarding.
- [v0.2.5 release notes](release-v0.2.5.md). WFS multiline filters, antimeridian paging, numeric limits and nested properties.
- [v0.2.4 release notes](release-v0.2.4.md). Staged WFS validation, public IDs and paging, exact filters and independent GeoJSON fields.
- [v0.2.3 release notes](release-v0.2.3.md). WFS and WCS preflight, exact filters, public feature IDs, standalone discovery documents and WMTS grids.
- [v0.2.2 release notes](release-v0.2.2.md). Standalone collection documents, CQL2 Text extensions, decoded requests, and protocol output options.
- [v0.2.1 release notes](release-v0.2.1.md). Process output selection (`omitzero`), HTTP negotiation, job dismissal, and strict timestamp parsing.
- [v0.2.0 release notes](release-v0.2.0.md). Read-only WFS 2.0.0 and WCS 1.0.0, WMS and WMTS hooks, and opt-in OGC API profiles.
- [v0.1.0 release notes](release-v0.1.0.md). First stable Go module release.
- [v0.1.0-rc.2 upgrade guide](release-v0.1.0-rc.2.md). Process paging links, schema notices, and contract tests.
- [v0.1.0-rc.1 technical preview](release-v0.1.0-rc.1.md). Initial Go core technical preview scope.

## Historical reports

Point-in-time test, review, and release assessment records kept for traceability.

- [Release assessment, October 15, 2026](release-readiness-2026-10-15.md)
- [OGC suite results, October 15, 2026](cite-results-2026-10-15.md)
- [Release assessment, October 14, 2026](release-readiness-2026-10-14.md)
- [Implementation review, October 14, 2026](fix-review-20261014.md)
- [Resource API upgrade tests, October 14, 2026](upgrade-test-report.md)
- [Go review, October 13, 2026](go-review.md)
- [Regression record, October 13, 2026](go-review-fixes.md)
- [Local test record, October 13, 2026](test-report.md)
