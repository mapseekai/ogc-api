# v0.1.0-rc.2 technical preview

English · [简体中文](release-v0.1.0-rc.2.zh-CN.md) · [Documentation](README.md)

**Release candidate in preparation.** The published preview is [v0.1.0-rc.1](release-v0.1.0-rc.1.md). Use this checkout to try the changes below. The core requires Go 1.24.0 or later. Use Go 1.25.0 or later for the workspace, Gin and Fiber examples.

## Upgrade from rc.1

After the tag is published, run these commands in an existing consumer module.

```bash
GOWORK=off go get github.com/mapseekai/ogc-api@v0.1.0-rc.2
GOWORK=off go mod verify
GOWORK=off go test -mod=readonly ./...
```

Keep your existing imports and provider methods. For a minimal integration check, run the [landing page example](../README.md#add-the-library-to-a-go-module). Expect `200 Roads`. Review these changes if you cache responses, construct URLs or generate clients.

| Area | What to check |
| --- | --- |
| Maps | Extra segments such as `/collections/roads/map/extra` now return 404 without calling a renderer. Unsupported methods on valid map routes still return 405. |
| Process pages | Follow the returned `next` URL. The server keeps an explicit `f` on both `self` and `next`. Empty `cursor` or `limit` returns 400. IDs are sorted once per snapshot. |
| Caching | Paged process lists use `private, no-cache`. Revalidate with the ETag for the current page and scope. Equivalent encoded paths share validators. Small unpaged directories keep the configured metadata cache policy. |
| OpenAPI | GET operations describe `If-None-Match`, ETag and 304. A 304 has no body. Skip decoding and still call `Plan.Finish`. |
| Features | Use `errors.Is(err, features.ErrFeatureTooLarge)` to recognize a feature that exceeds the encoding budget. A single-item request returns a generic 500. If a stream has already started, stop sending and pass the error to `Finish`. |

See [the Reader test example](../providertest/features_test.go) to check paging, lookup, cancellation and closing against a known fixture with `providertest.CheckFeatures`. Import this helper from tests only.

## Replay a page

On a service with at least two processes, request the first page with a format override.

```http
GET /ogc/processes?f=json&limit=1 HTTP/1.1
Host: example.org
Accept: text/html
```

The first response contains a `next` link ending in `/ogc/processes?cursor=1&f=json&limit=1`. Follow it with the same headers to receive the second process as JSON. If you configure tight query limits, allow three parameters and enough bytes for the escaped format and the largest cursor. A server that cannot produce a usable page link returns 500.

## Scope and verification

This preview covers the [documented protocol subsets](compatibility.md). Feature writes, WFS and WCS remain outside the scope. The host supplies storage, authorization, reprojection and persistent jobs.

The [historical WMTS results](cite-results-2026-10-15.md) include two direct failures for out-of-range I/J values. The [Features suite comparison](release-v0.1.0-rc.1.md#features-suite-comparison) records official failures and separate local runs. Maps and Coverages used development suites. These results predate rc.2. No new certification is claimed.

The module includes 62 validation resources for offline tests. Keep their [notices and license texts](../THIRD_PARTY_NOTICES.md) when redistributing the source.

Before tagging, run `./scripts/check.sh --consumers` and `make apidiff` against rc.1. Record the exact commit and its CI results. After publication, verify the tag in a fresh module, update the standalone examples and workspace together, and advance the API baseline. See the [final release requirements](release-readiness-2026-10-15.md#requirements-for-a-final-release).
