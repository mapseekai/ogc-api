# Page through features and catalogs

English · [简体中文](pagination.zh-CN.md) · [Documentation](README.md)

Use this guide to enable paging on Features, collections, processes, and jobs. Clients follow each response link with `rel="next"` until that link disappears. A full page can be the last page, and an empty collection directory page can still include a `next` link.

| Route | How to enable paging | Position | Limit above maximum |
| --- | --- | --- | --- |
| `/collections/{id}/items` | Reader supplies a cursor, or set `features.Options.OffsetPagination` | Opaque cursor or public offset | Cap at maximum |
| `/collections` | Set `Catalog.CollectionPaging` | Public offset | Reject by default, cap with `ClampLimit` |
| `/processes` | Automatic above 10 processes or with explicit parameters | Numeric cursor | Reject |
| `/jobs` | Register a `JobLister` | Opaque cursor | Reject |

Default page sizes are 10 with a maximum of 1,000. Collections and feature services can override those defaults. Limits must be positive integers. These extensions do not add a new OGC conformance class or database paging engine. Your `Reader` or provider performs reads, authorization, and sorting.

## Replay a job page

Register a `JobLister` to expose `/jobs` paging. Follow `self` to fetch the same page with its effective limit, and follow `next` to advance. For example, if `JobLister` returns the cursor `a+b%,` for a page of one job, the next URL ends in `/jobs?cursor=a%2Bb%25%2C&limit=1`. Pass that URL unchanged. The lister receives `a+b%,`. Keep authorization scope and sort order stable across requests.

## Set query limits

Leave room in `api.Limits.MaxParameters` and `api.Limits.MaxQueryBytes` for the longest encoded `self`, `next`, or `prev` query string. Byte counts apply to the URL-encoded query. For example, a collection request with `f=json&limit=1` needs three parameters once the generated link adds `offset`. If a generated link exceeds either limit, the engine returns 500 and records the diagnostic in `Plan.ProtocolError`. Increase the limit or shorten provider cursors, and keep all filters when retrying.

## Read a feature page

In default cursor mode (`Query.Offset == nil`), the cursor belongs to the `Reader`. Copy it unchanged into `Page.NextCursor` when another page exists. Keep sort order stable, such as ordering by timestamp with the feature ID as a tiebreaker.

To opt into offsets, set `features.Options.OffsetPagination = true` and request `items?offset=0&limit=20`. An explicit zero selects the first offset page. URL `offset` values must be nonempty decimal `uint64` integers (0 to `18446744073709551615`). Negative numbers, signs, decimals, overflow, and duplicate parameters return 400. A request cannot combine `offset` with any `cursor`, including an empty `cursor`. Calling `offset` on an unconfigured collection or single-item route returns 400.

1. Authorize the caller and evaluate `BBox`, `Datetime`, `Properties`, and `Filter` before applying the offset.
2. Skip `*Query.Offset` matching features and return at most `Query.Limit` features.
3. Set `Page.NextOffset` to the next position only when more results exist. It must exceed the current offset and stay below a known `NumberMatched`. Leave `NextOffset` nil on the final page, even when the page is full.
4. Leave the other continuation field empty. Transfer ownership of the iterator and metadata pointers to the engine, and call `Plan.Finish` on every outcome.

The engine preserves `bbox`, `datetime`, plain properties, `filter`, `filter-lang`, `filter-crs`, `bbox-crs`, `crs`, `f`, and `limit` in subsequent links. `prev` uses `max(0, offset - limit)`. Dataset changes can shift results between requests. Feature `limit` values above `MaxLimit` still cap at `MaxLimit`, including positive decimal strings above `uint64`.

`offset` is reserved in `FilterProperties`. Rename any legacy `FilterProperties` entry named `offset`. CQL2 queryables can still declare an `offset` field inside explicit filter expressions.

## Page a collection directory

Set `catalog.CollectionPaging = &api.CollectionPaging{DefaultLimit: 25, MaxLimit: 100}` before building the snapshot. Zero values choose 10 and 1,000, and publishing rejects `DefaultLimit > MaxLimit`. Request `/collections?limit=25&offset=0`. Only `f`, `limit`, and `offset` are accepted. Without a provider, the engine slices the sorted static catalog and returns an empty array `[]` for offsets past the end.

For large catalogs with expensive descriptions, implement [CollectionMetadataProvider](../api/collections.go).

- `Collections(ctx, scope, query)` reads one bounded visible page.
- `Collection(ctx, scope, id)` retrieves one description for `/collections/{id}` without scanning the directory.

By default, register all authorized IDs and capability bindings in the same snapshot. The provider fills in metadata but cannot publish new routes or bypass authorization. A registered ID on another page stays addressable, while unknown IDs return 404 before calling `Collection`. Returning an unregistered, duplicate, or wrong ID causes an error. Publish a new snapshot via `AtomicCatalog` to change available IDs or permissions, and retire the old provider after in-flight requests drain.

The engine validates and copies returned metadata against document budgets and builds capability links from the snapshot. Provider links may add non-route public links only. When permission filtering hides an entire page, return an advancing `NextOffset` if the scan continues. Any `PreviousOffset` must move backward. Report only visible collections in `NumberMatched` or omit it. Invalid provider metadata (such as a bad extent) returns 500 with a private `Cause` instead of a client 400 error.

## Resolve collections on demand

Set `Catalog.ResolveCollection` and `CollectionPaging.Provider` together. The directory returns visible IDs and positions. The resolver supplies metadata and capability bindings for each ID on the page. A direct single-collection request calls the resolver once without listing the directory or calling the provider's `Collection` method. Return `common.ErrNotFound` for hidden IDs. The engine regenerates links from the public URL and resolves each request before testing its ETag.

For a nested group, set `Catalog.BaseURL` to the complete public URL, such as `https://example.org/gis/groups/north/roads`. Pass only the current authorized bindings to `api.EncodeDiscovery`. Its landing page, conformance, and OpenAPI documents describe that selection without calling the resolver. Rebuild those documents after a permission change. Set `Catalog.PreserveEmptyText` to keep empty titles and descriptions.

## Page a process directory

Request `/processes?limit=1` and follow the returned cursor. With 12 processes, the first `next` link ends in `?cursor=1&limit=1`. A cursor equal to the total returns an empty page. A larger cursor or an empty parameter returns 400. Without published processes, the route returns 404.

## Handle caching and compatibility

Paged metadata and lazy collection descriptions use `Cache-Control: private, no-cache` instead of public static metadata caching. ETags include the trusted scope, path, accepted parameters, and representation bytes. The engine selects the authorized snapshot and runs the provider before evaluating `If-None-Match`, so revoked access cannot return 304. Percent-encoded path aliases follow the same paging, authorization, and lookup path.

Reader and HTTP handler signatures remain unchanged, and new fields on `Options`, `Query`, `Page`, and `Catalog` are optional. External callers using unkeyed struct literals must switch to keyed fields. OpenAPI exposes paging parameters only when enabled. A cursor identifies a position in the current ordering and does not pin a database snapshot.

## Verify paging behavior

- `features/query_test.go` checks exact integer parsing, opt-in gating, and cursor versus offset exclusivity.
- `api/features_test.go` checks explicit continuation and iterator cleanup.
- `test/citefeatures/main_test.go` checks offset after all predicates across first, middle, full final, and empty pages, plus `uint64` max and preserved filter and CRS links.
- `api/collections_test.go` checks static and lazy pages, empty filtered pages, off-page routes, 304 revocation, and atomic swap.
- `api/catalog_test.go` and `api/openapi_test.go` check configuration ownership and discovery publication.

## Next steps

- [Handle conditional reads](conditional-responses.md) for private validator and `BeforeResponse` rules.
- [Filter features with CQL2](features-filtering.md) to combine filter expressions with paging.
- [Size a deployment for concurrent requests](high-concurrency.md) for query and encoding budgets.
