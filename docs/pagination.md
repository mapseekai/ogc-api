# Page through features and catalogs

English · [简体中文](pagination.zh-CN.md) · [Documentation](README.md)

Follow the response link with `rel="next"` until it disappears. A full page can be the last page. An empty collection directory page can still have a next link.

| Route | How to enable paging | Position | Limit above maximum |
| --- | --- | --- | --- |
| `/collections/{id}/items` | Reader supplies a cursor or enables offsets | Opaque cursor or public offset | Cap at maximum |
| `/collections` | Set `Catalog.CollectionPaging` | Public offset | Reject by default, cap with `ClampLimit` |
| `/processes` | Automatic above 10 processes or with explicit parameters | Numeric cursor | Reject |
| `/jobs` | Register a `JobLister` | Opaque cursor | Reject |

Default page sizes are 10 with a maximum of 1,000. Collections and feature services can override them. Limits must be positive integers.

## Replay a job page

Follow `self` to fetch the same page with its effective limit. Follow `next` to advance. For example, if `JobLister` returns the cursor `a+b%,` for a page of one job, the next URL ends in `/jobs?cursor=a%2Bb%25%2C&limit=1`. Pass the URL unchanged. The lister receives `a+b%,`. Keep authorization and sort order stable across requests.

## Set query limits

Allow room for the longest encoded `self`, `next`, or `prev` query. The engine checks both `api.Limits.MaxParameters` and `MaxQueryBytes`. For example, a collection request with `f=json&limit=1` needs three parameters once the link includes `offset`. If a generated link exceeds either limit, the engine returns 500 and keeps the diagnostic in `Plan.ProtocolError`. Increase the limit or shorten provider cursors. Keep all filters when retrying.

## Read a feature page

A cursor belongs to the Reader. Copy it unchanged into `Page.NextCursor` when another page exists. Keep the order stable. For example, order by timestamp and use the feature ID to break ties.

To opt into offsets, set `features.Options.OffsetPagination` and request `items?offset=0&limit=20`. A nil `Query.Offset` selects cursor mode. An explicit zero selects the first offset page. The request cannot contain both position parameters.

1. Apply visibility and all filters before the offset.
2. Return at most `Query.Limit` features. Set `NextOffset` to the next position only if more results exist. It must advance and stay below a known `NumberMatched`.
3. Leave the other continuation field empty. Transfer ownership of the iterator and metadata pointers to the engine.

The engine preserves filters, CRS, format, and limit in subsequent links. The previous offset is the current offset minus the limit, floored at zero. Changes to the dataset can shift results between requests.

`offset` is reserved. Rename any legacy `FilterProperties` entry with that name. CQL2 queryables can still use it.

## Page a collection directory

Set `catalog.CollectionPaging = &api.CollectionPaging{DefaultLimit: 25, MaxLimit: 100}` before building the snapshot. Request `/collections?limit=25&offset=0`. Without a provider the engine slices the sorted static catalog. An offset beyond the end yields an empty array.

For expensive descriptions, implement [CollectionMetadataProvider](../api/collections.go).

- `Collections(ctx, scope, query)` reads one visible page.
- `Collection(ctx, scope, id)` retrieves one description without scanning the directory.

By default, register IDs and capabilities in the same authorized snapshot. The provider can fill in metadata but cannot publish new routes. A collection on a different page remains addressable. Publish another snapshot to change the available IDs.

When filtering hides an entire page, supply an advancing `NextOffset` if the scan continues. A previous position must go backwards. Count only visible collections in `NumberMatched` or omit it. Invalid provider metadata produces a 500 response.

## Resolve collections on demand

Set `Catalog.ResolveCollection` and `CollectionPaging.Provider` together. The directory supplies visible IDs and positions. The resolver supplies metadata and capability bindings for each ID on the page. A direct request calls the resolver once without listing the directory or calling the provider's `Collection` method. Return `common.ErrNotFound` for hidden IDs. The engine regenerates links from the public URL. It resolves each request before testing its ETag.

For a nested group, set `Catalog.BaseURL` to the complete public URL, such as `https://example.org/gis/groups/north/roads`. Pass only the current authorized bindings to `api.EncodeDiscovery`. Its landing page, conformance and OpenAPI documents describe that selection. The function never calls the resolver. Rebuild the documents after a permission change. Set `Catalog.PreserveEmptyText` to include empty titles and descriptions.

## Page a process directory

Request `/processes?limit=1` and follow the returned cursor. For 12 processes, the first link to the next page ends in `?cursor=1&limit=1`. A cursor equal to the total returns an empty page. A larger cursor or an empty parameter returns 400. Without published processes the route returns 404.

Paged metadata uses [private validators](conditional-responses.md). A cursor identifies a position within the current ordering. It cannot pin a database snapshot.
