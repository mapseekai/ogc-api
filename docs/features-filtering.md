# Filter features with CQL2

English · [简体中文](features-filtering.zh-CN.md) · [Documentation](README.md)

Use this guide to enable [OGC API Features Part 3 1.0](https://docs.ogc.org/is/19-079r2/19-079r2.html) and [CQL2 1.0](https://docs.ogc.org/is/21-065r2/21-065r2.html) parsing and discovery on a collection. Leave `features.Options.Filter` nil if your `Reader` cannot evaluate CQL2 expressions.

The parser validates types and builds an expression tree. Your `Reader` evaluates that tree against authorized data.

## Declare queryable fields

Configure `features.Options.Filter` on each collection that supports CQL2.

```go
package application

import (
	"github.com/mapseekai/ogc-api/cql2"
	"github.com/mapseekai/ogc-api/features"
)

func FeatureOptions() features.Options {
	return features.Options{
		FilterProperties: []string{"name"}, // Accept the name query parameter.
		Filter: &features.FilterOptions{
			Queryables: map[string]features.Queryable{
				"name":       {Type: cql2.String, Title: "Road name"},
				"population": {Type: cql2.Integer},
				"observed":   {Type: cql2.Timestamp},
				"geom":       {Type: cql2.GeometryType, Format: "geometry-linestring", Role: "primary-geometry"},
			},
			// Enable only operators the Reader can evaluate.
			Operators: []cql2.Operator{cql2.SIntersects, cql2.TIntersects},
			Limits:    cql2.Limits{MaxBytes: 32768, MaxDepth: 32, MaxNodes: 2048},
		},
	}
}
```

Assign `FeatureOptions()` to your service and inspect `/collections/roads/queryables` for the generated schema. Every `FilterProperties` entry must be declared as a string queryable. The `name` property keeps accepting `?name=Main` through `Query.Properties`. Other queryables require a `filter` expression, and numeric fields never map into `map[string]string`.

Requests flow through one shared AST model.

```text
URL raw query
  -> common.ParseQuery (single URL decode, duplicate key, UTF-8, and size checks)
  -> features.ParseQuery (parameter policy and collection queryable type checks)
  -> features.Request.Query.Filter.Expression (shared cql2.Expression model)
  -> external Reader or Iterator (evaluates the filter)
```

Both CQL2 Text and CQL2 JSON produce the same AST. `IN` values normalize into `Args[1:]`. `IS NOT NULL`, `NOT LIKE`, `NOT IN`, and `NOT BETWEEN` normalize into `Not` wrappers. Language and explicit CRS metadata stay on `features.Filter`. Never concatenate a `Property` name directly into SQL.

The returned request, AST, literals, and coordinate slices are not pooled, so a `Reader` or `Iterator` may retain them after `Items`, `Handle`, or `Plan.Finish`. Keep shared configuration read-only during calls. `Options.Defaults` copies mutable maps and slices, and `api.NewSnapshot` freezes configuration and discovery documents.

## Send a filter

Both requests below assume a `roads` collection configured as above. Each selects records with a population of at least 1000.

```sh
curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'filter=population >= 1000'

curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'filter-lang=cql2-json' \
  --data-urlencode 'filter={"op":">=","args":[{"property":"population"},1000]}'
```

The default language is `cql2-text`. The default policy accepts both `cql2-text` and `cql2-json`. You can restrict a collection to Text only, but JSON requires Text support too. Language names are case-sensitive. Values such as `cql` or `sql` return 400.

Combine `Query.Filter`, `BBox`, `Datetime`, and `Properties` using AND. Keep Part 1 `BBox` semantics for empty geometries, 3D ranges, and antimeridian wrapping instead of rewriting `BBox` as `S_INTERSECTS`. Under CQL2 three-valued logic, retain only `TRUE` results and exclude `FALSE` and `NULL`. Apply paging last. Bind literal values as query parameters and map queryable names to known backend fields.

## Expression support

| Group | Accepted expressions |
| --- | --- |
| Basic | `AND`, `OR`, `NOT`, `=`, `<>`, `<`, `<=`, `>`, `>=`, `IS NULL`, `IS NOT NULL` |
| Optional comparisons | `LIKE`, numeric `BETWEEN`, nonempty `IN`, and negated forms |
| Spatial | 8 standard operators on declared geometry types with compatible coordinates |
| Temporal | 15 standard operators with typed instant and interval operands |
| Property comparisons | Scalar property-to-property, literal-to-property, and literal-to-literal comparisons when `PropertyComparisons` is true |

Enable each optional extension in `Operators`. By default, scalar comparisons allow only property-to-literal operands. `IS NULL` and `IS NOT NULL` accept supported properties, literals, and boolean expressions in both encodings. They parse as postfix operators on a complete predicate or value, allow chained suffixes, and bind tighter than `AND` and `OR`. `NOT` still binds to the following complete predicate. Each `IS NULL` layer and `Not` wrapper counts toward the node and depth limits.

Functions, arrays, arithmetic, `CASEI`, and `ACCENTI` are unsupported and rejected immediately. Use `IS NULL` instead of `= NULL`, JSON `null`, or a bare `NULL` predicate. The parser validates syntax and types. Your backend computes topology and temporal relations.

Under CQL2 Table 6, `T_CONTAINS`, `T_DURING`, `T_FINISHEDBY`, `T_FINISHES`, `T_MEETS`, `T_METBY`, `T_OVERLAPPEDBY`, `T_OVERLAPS`, `T_STARTEDBY`, and `T_STARTS` require two intervals. The other five temporal operators allow mixed instant and interval operands. Interval endpoints must be literals of equal precision in ascending order, with at least one closed endpoint. Timestamps pass strict ASCII lexical checks before calendar checks. They must match `YYYY-MM-DDTHH:MM:SS[.fraction]Z` with a two-digit hour and up to nine fractional digits. Features queryables expose instant fields only and reject interval-valued field configs. Standalone `cql2.Options.Properties` accepts `IntervalType`.

Use [filter-crs](features-crs.md) for geometry literals. Extra filter coordinate systems must appear in both `FilterOptions.AdditionalCRS` and the collection Part 2 `Supported` list. Keep native axes. Polygon rings must close. `GeometryCollection` requires at least two simple members of the same dimension. Nested collections, bbox members, `EMPTY`, custom GeoJSON `crs` members, and mixed dimensions return 400. `MultiPoint` requires parenthesized positions.

JSON rejects duplicate keys, unknown object members, trailing values, invalid UTF-8, and lone UTF-16 surrogates. Text supports Unicode identifiers, double-quoted properties, doubled single quotes, backslash-escaped single quotes and backslashes, and the control escapes `\a`, `\b`, `\t`, `\n`, `\v`, `\f`, and `\r`. Unknown escapes return 400.

## Diagnose a rejected request

- Send filters only to the collection items route. Single-item routes reject filter parameters.
- Supply `filter` whenever you send `filter-lang` or `filter-crs`. Sending either parameter alone returns 400.
- URL-encode each query once. Do not declare `filter-crs` as a legacy property filter.
- Duplicate keys, unknown fields, invalid types, disabled operators, unsupported languages, and unsupported CRS values return 400 (`InvalidParameterValue`) without echoing the expression. Check `common.Error.Cause` in private diagnostics.
- A request URI or query over the API limit returns 414. A filter over its own budget returns 400.
- Hard limits cap filter input at 65,536 bytes, nesting depth at 64 (including parser stack frames), and nodes, JSON values, and coordinate containers at 4,096. You can lower these limits, but you cannot raise them or set negative values.
- Numeric tokens default to at most 1,024 bytes and an absolute exponent of 1,024. Direct CQL2 callers can set `cql2.Options.NumberLimits` for scalars. Coordinate and expression limits stay in effect. Numbers stay in exact `json.Number` form without `float64` conversion.

## Publish queryables and conformance

Each enabled collection publishes `/collections/{id}/queryables`. It supports GET and HEAD, `application/schema+json` and JSON negotiation, ETag and 304 responses, and existing cache policies. Collection entries, FeatureCollection documents, and HTTP `Link` headers include the `queryables` relation. The schema uses JSON Schema 2020-12 with a query-free `$id`, an object root, and `additionalProperties: false`. Spatial properties omit `type` and `$ref` and use `geometry-*` formats. Temporal properties use `string` with `date` or `date-time`.

Nonstandard `x-ogc-filter-*` and `x-ogc-property-comparisons` annotations report supported languages, operators, and finite budgets. They are not conformance declarations. OpenAPI exposes queryables and filter parameters only when at least one collection enables filtering. The listed parameter languages are the union of enabled collections, and each collection enforces its own `queryables`.

Having this parser does not add Part 3 or CQL2 classes to `/conformance`. After you verify your `Reader` semantics, add verified URIs through `Catalog.ConformsTo`. That field is a deployment assertion, not library certification.

## Requirement status

| Requirement or class | Status | Notes and evidence |
| --- | --- | --- |
| Part 3 `/req/queryables/queryables-link` | Implemented per collection | Collection, FeatureCollection, and HTTP Link. `api/catalog_test.go`, `api/features_test.go` |
| `/req/queryables/get-queryables-op` | Implemented | Route, Schema JSON negotiation, GET and HEAD, errors, caching |
| `/req/queryables/get-queryables-response` | Implemented | Closed 2020-12 profile with scalar, temporal, and spatial schemas. `features/filter_test.go` |
| `/req/queryables-query-parameters/parameters` | Not claimed | Keeps explicit string `FilterProperties` only |
| `/req/filter/filter-param` | Implemented in protocol layer | Single URL decode to typed AST. Disabled by default |
| `/req/filter/filter-lang-param` | Implemented | Default Text, per-collection allowlist, 400 on invalid input |
| `/req/filter/filter-crs-wgs84` | Implemented | 2D CRS84 and 3D CRS84h |
| `/req/filter/filter-crs-param` | Standard geographic and explicit Part 2 CRS | `FilterOptions.AdditionalCRS`, native axis order, no reprojection |
| `/req/filter/mixing-expressions` | Shared AND contract | Keeps `BBox`, `Datetime`, and `Properties` distinct for the `Reader` |
| `/req/filter/get-functions-operation` and response | Not applicable | No Functions support or `/functions` route |
| Part 3 §8.7 filtering language | Limited CQL2 profile | See CQL2 rows below |
| `/req/filter/response` | External `Reader` responsibility | Three-valued logic and filtering run outside the library |
| `/req/features-filter/get-queryables-op` and link | Implemented | Enabled collections only |
| `/req/features-filter/filter-param` and `filter-lang-param` | Implemented | Items route only. Rejected on single-item routes |
| `/req/features-filter/filter-crs-param` | Limited Part 2 and 3 binding | Independent of `bbox` and output CRS |
| `/req/features-filter/response` | Parsing and 400 implemented | Execution belongs to the `Reader` |
| CQL2 Basic, Text, and JSON | Limited profile | Same AST. Does not auto-declare conformance |
| CQL2 Advanced comparison | Opt-in per operator | `LIKE`, numeric `BETWEEN`, nonempty `IN`, `NOT` wrapper. No `CASEI` or `ACCENTI` |
| CQL2 Spatial | Opt-in per operator | 8 operators. Validates structure only |
| CQL2 Temporal | Opt-in per operator | 15 operators enforcing Table 5 and Table 6 signatures |
| CQL2 Property-property | Opt-in scalar comparisons | Uses declared queryable types |
| CQL2 Case, accent, array, functions, arithmetic | Unsupported | Rejected immediately |

## Run the checks

The standalone fuzz commands below use execution-count budgets on all toolchains. See [fuzz checks](dependency-baseline.md#run-and-diagnose-fuzz-checks) for CI budgets and failure replay.

```sh
make tools
make fmt
./scripts/check.sh --consumers
go test -race -count=1 ./cql2 ./features ./api
go test -run='^$' -fuzz='^FuzzParse$' -fuzztime=30000x -parallel=2 ./cql2
go test -run='^$' -fuzz='^FuzzParseQuery$' -fuzztime=100000x -parallel=2 ./features
go test -run='^$' -bench=BenchmarkParse -benchmem ./cql2
```

Integration tests live in `api/features_test.go`, `api/catalog_test.go`, and `api/openapi_test.go`. They cover retained ASTs across deferred iterators, parallel requests, cancellation, post-publication mutation, legacy protocol regressions, and fuzz inputs. Full check logs are written to `.artifacts/check/`.

## Next steps

- [Configure coordinate systems for Features](features-crs.md) to declare `AdditionalCRS` and output CRS options.
- [Page through features and catalogs](pagination.md) to combine filters with cursor or offset paging.
- [Set up the development workspace](dependency-baseline.md) to install tools and replay fuzz failures.
