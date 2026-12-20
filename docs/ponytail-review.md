# Where the protocols share code

English · [简体中文](ponytail-review.zh-CN.md) · [Documentation](README.md)

`ogc-api` keeps shared mechanics in the parameter, catalog, and response layers while leaving version-specific rules in each protocol package. That split avoids duplicating bounds checking and ownership logic without forcing WMS, WMTS, and resource APIs into one rigid request model. Start at the layer that owns the rule when a change spans more than one protocol.

## Shared implementations

| Rule | Implementation | What stays protocol-specific |
| --- | --- | --- |
| Raw query decoding, lists, and numeric inputs | [kvp](../kvp/) | WMS and WMTS parameter names |
| Protocol types, errors, versions, dimensions, and limits | [owscore](../owscore/) | Axis order, matrix bounds, and operation rules |
| XML escaping and output byte limits | [xmlutil](../internal/xmlutil/) | Capabilities and exception elements |
| Tile matrix, layer limits, and pixel bounds | [wmts/catalog.go](../wmts/catalog.go) | Request checks and REST URL generation |
| Payloads, headers, lengths, validators, and close guards | [response](../response/) | Which operations allow each status |
| Synchronous HTTP writing | [examples/internal/nethttp](../examples/internal/nethttp/) | Framework ownership in Fiber and Gin |
| TCP HTTP contract tests | [adaptertest](../adaptertest/) | Host middleware and deferred reads |

## Request and content paths

KVP parsing produces a reusable `kvp.Params` value that WMTS REST's `MatchParams` also accepts. WMS versions share one request model while keeping operation names, parameter names, axis orders, and XML layouts distinct. List parsing checks item counts before allocating slices, and REST matching validates candidate paths before allocating a field map.

Providers return a `response.Payload`, the engine constructs a `response.Plan`, and the host handles sending and calling `Finish`. Closing, completion events, and context cancellation follow a single ownership handoff. Protocol encoders produce exception documents while callbacks supply images, tiles, and query results. Standard HTTP and Fiber examples reuse the same engine error classification.

## Catalogs, updates, and bridges

Snapshots deep-copy catalog metadata, and callers publish updates by replacing the snapshot reference. Capabilities and request validation read the same catalog, and REST resource URLs share templates with request matching. Dynamic authorization selects the caller's resources in `CatalogProvider`, while custom dimension rules attach through callbacks.

API Maps and API Tiles can call the same backends as WMS and WMTS through [provider bridges](ogc-api.md#share-a-tile-reader-or-renderer). Sharing a renderer does not change the wire axis order. Keep a provider alive while any old snapshot can still invoke it. See [the request lifecycle](architecture.md).

## Checks and records

`scripts/check.sh` runs formatting, GoDoc, Staticcheck, tests, race detection, XML validation, and benchmarks. Tools install into `.artifacts/tools` and builds write to `.artifacts/check/build`. Run `make test` to exercise the workspace and `make consumers` to verify package boundaries outside it. Historical records live in [test results](test-report.md) and [behavioral regression notes](go-review-fixes.md).
