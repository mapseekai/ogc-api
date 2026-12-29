# Changelog

English · [简体中文](CHANGELOG.zh-CN.md)

## [v0.2.7](docs/release-v0.2.7.md), December 29, 2026

- Fix operation links in all four WMS versions when a path ends in `&` or a query value ends in `?`.
- Validate native axis order, geometry bounds and layer separators. Report WMTS limits that cannot be represented accurately.
- Preserve primary and cleanup errors, close streams once and distinguish backend failures from end of input.
- Add `features.Options.PrepareQuery`. The API engine prepares query rules when binding a collection and reuses them across requests.

## [v0.2.6](docs/release-v0.2.6.md), December 21, 2026

- Allow multiple JSON shapes per raw GeoJSON field and approve extra properties per WFS collection.
- Limit WFS link offsets, compute previous links from the requested position and allow whitespace-only values for selected filter extensions.
- Forward numeric tokens from FES to CQL2 Text without expanding exponents.

## [v0.2.5](docs/release-v0.2.5.md), December 21, 2026

- Allow line breaks per filter extension. Inspect type names for authorization before rejecting multiple XML queries.
- Accept CRS84 windows across the antimeridian. Both page links retain the original window. The Reader must interpret west greater than east.
- Set per-number byte and exponent limits for exact WFS filters and scalar CQL2 literals. Total request and expression budgets still apply.
- Allow objects, nested arrays or exact scalars per raw GeoJSON property. Declaring a shape publishes the entire value, including nested members.

## [v0.2.4](docs/release-v0.2.4.md), December 21, 2026

- Inspect WFS routing information before validating selectors. Declare host filter extensions explicitly.
- Choose a collection token for encoded feature IDs and carry an equivalent filter into pagination links.
- Separate filter types from output types. Preserve decimal spelling and group nested logical expressions in CQL2 Text.
- Declare raw GeoJSON scalar and array properties independently of GML. Opt into empty Points.

## [v0.2.3](docs/release-v0.2.3.md), December 21, 2026

- Parse WFS requests before selecting an authorized catalog. Reuse parsed GET and POST requests and accept decoded KVP input.
- Opt into exact decimal FES comparisons and always-quoted CQL2 Text property names.
- Configure WFS XML names, feature and geometry IDs, equivalent CRS labels, output formats and pagination URLs. Map GeoJSON IDs separately and validate raw features without duplicating geometry or properties.
- Preflight WCS requests without a catalog and identify grid and extent errors with `errors.Is`.
- Encode individual landing pages and conformance documents without generating OpenAPI.
- Construct Web Mercator WMTS grids and the corresponding numeric matrix order.

## [v0.2.2](docs/release-v0.2.2.md), December 20, 2026

- Encode authorized collections, directory pages, and OpenAPI operations independently. Pass decoded queries to OGC API and WCS.
- Resolve CQL2 property types on demand, classify errors, locate literals, and encode expressions as Text. Enable arithmetic, ILIKE, and function signatures explicitly.
- Map WFS XML filter references and preserve validated GeoJSON features. Encode WFS and WCS exceptions outside the engine.
- Distinguish WMS parameter validation failures and publish fixed WMTS ResourceURL query parameters.

## [v0.2.1](docs/release-v0.2.1.md), December 20, 2026

- Require matching media parameters even for empty values. Ignore empty `Accept` list elements while preserving `q=0` exclusions.
- Treat `Prefer: respond-async=""` like `respond-async`. Match ASCII preference names only. Describe the optional `Preference-Applied` header in OpenAPI.
- Preserve explicit `"outputs":{}` across JSON storage. Keep streamed output data intact at `MaxDocumentBytes = math.MaxInt`.
- Wait for capacity to recover in stream failure tests when the finish observer is still running.
- Check JSON negotiation and cancellation before dismissing a job. Honor `respond-async` only as a separate preference and acknowledge it only when applied.
- Reject `datetime` values and WFS timestamps that would lose precision beyond nanoseconds. Reject malformed hours, offsets, and decimal separators.
- Default an empty output transmission list to `value` in `Service.Normalize`. Return 500 for invalid stored output selections and keep 400 for invalid client selections.
- Preserve the job cursor and limit in `self` links. Check parameter counts and encoded sizes on collection, feature, and job page links.
- Forward repeated `Accept` and `Prefer` lines in the net/http, Gin, and Fiber examples.

## [v0.2.0](docs/release-v0.2.0.md), December 19, 2026

- Add read-only WFS 2.0.0 and WCS 1.0.0 packages. Hosts provide authorized catalogs, execute vector queries, and read and encode rasters.
- Let WMS and WMTS hosts customize discovery, request validation, and protocol errors. Accept decoded parameters without rebuilding a query string.
- Add scoped collection resolution, group discovery, bounded GeoJSON pages, and opt-in rules for quoted CQL2 names, datetime parsing, content negotiation, and JSON problems.

## [v0.1.0](docs/release-v0.1.0.md), December 19, 2026

- Publish the first non-prerelease Go module. The runtime and public API match rc.2.
- Test WMTS KVP pixel boundaries, including the exception code and locator for each axis.
- Document the [release policy](docs/release-policy.md) and [known conformance issues](KNOWN_ISSUES.md). The Gin and Fiber examples now use rc.2 as their standalone dependency and the API comparison covers 17 packages.

## [v0.1.0-rc.2](docs/release-v0.1.0-rc.2.md), December 19, 2026

- Keep the explicit format on process page links. If the configured query limits cannot accommodate a generated link, return 500.
- Include the WMS copyright lists and OGC and W3C notices. Check the distributed schemas against the source manifest.
- Reject extra map path segments with 404 before calling a renderer. Valid routes still return 405 for unsupported methods.
- Apply the same paging and validators to `/processes` and encoded aliases. Empty paging parameters return 400. Paged responses use `private, no-cache` and scope-specific ETags. Snapshots sort process IDs once.
- Describe `If-None-Match`, ETag, and bodyless 304 responses for GET in OpenAPI.
- Add `features.ErrFeatureTooLarge` for `errors.Is` checks, [Reader contract tests](providertest/), and runnable examples for engine setup and response completion.
- Preserve published checksums during `make tidy`. Add standalone example builds, an external consumer request, and `make apidiff`.
- Make English the default documentation language. Keep [Chinese documentation](README.zh-CN.md) alongside the English guides.

## v0.1.0-rc.1, November 2, 2026

The [technical preview](docs/release-v0.1.0-rc.1.md) publishes the Go core under MIT. The consumer minimum is Go 1.24.0. Workspace and framework examples use Go 1.25.0 or later. The release excludes feature writes, WFS, and WCS.

### October 31 changes included in the preview

- Forward conditional and encoding headers to WMS, WMTS, and shared providers. Support explicit 304 results and optional 204 responses. Check permissions before read delivery and merge `Vary` values.
- Add typed CQL2 Text and JSON parsing, queryables discovery, and per-collection filter limits. The Reader evaluates expressions.
- Add opt-in feature offsets and bounded collection pages with lazy descriptions. Rename any existing plain property filter named `offset`. CQL2 queryable names remain independent.

### October 14 changes included in the preview

- Add dataset maps, ordered collection selection, discovery extents, and negotiable links. Default CRS84 maps can omit `Content-Crs`. Publish coverage domain and range metadata together.
- Add resource discovery, OpenAPI, GeoJSON streams, regular tiles, map and coverage reads, and synchronous and asynchronous processes. Reuse WMS and WMTS backends through bridges.
- Validate identifiers consistently at publication and dispatch. Limit feature IDs to strings and numbers. Pass a positive description budget to `processes.Service.Prepare`.
- Validate explicit process options, describe scalar and multipart results, and preserve job identity during dismissal. Close remaining outputs even if a closer panics.
- Apply the wildcard condition to existing representations without tags. Check encoded lengths before allocating output buffers. Bound concurrent responses until `Finish` and drain replaced providers.

See [the October review](docs/fix-review-20261014.md) and [suite results](docs/cite-results-2026-10-15.md) for measurements and unresolved assertions.

### Earlier development

The original service supported WMS 1.0.0 through 1.3.0 and WMTS 1.0.0 over KVP and REST. It introduced catalog snapshots, bounded XML generation, and a shared response lifecycle. Adapter code moved into the examples.

When migrating older callers, pass a validated `wmts.Catalog` as the second argument of `Router.Resources(layerID, catalog, baseURL, featureInfo)`. The router needs the full grid and layer limits. See [the original regression record](docs/go-review-fixes.md).
