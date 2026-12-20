# Filter features with CQL2

English · [简体中文](features-filtering.zh-CN.md) · [Documentation](README.md)

Set `features.Options.Filter` on the collection. Leave it nil if your Reader cannot evaluate CQL2. The parser validates types and builds an expression tree. The Reader evaluates it against authorized data.

## Declare queryable fields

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

Assign `FeatureOptions()` to your service. Inspect `/collections/roads/queryables` for the schema. The `name` property also accepts the original `?name=Main` parameter. Every `FilterProperties` entry must be a string queryable. Other queryables require a filter expression.

## Send a filter

These requests assume a `roads` service with the policy above. Both select records with a population of at least 1000.

```sh
curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'filter=population >= 1000'

curl -G 'http://localhost:8080/ogc/collections/roads/items' \
  --data-urlencode 'filter-lang=cql2-json' \
  --data-urlencode 'filter={"op":">=","args":[{"property":"population"},1000]}'
```

Use the CQL2 JSON operator form in the second request. Both encodings produce `Query.Filter.Expression`. The default language is `cql2-text`. You can restrict a collection to Text. JSON requires Text support too.

Combine the tree with `bbox`, `datetime`, and property conditions using AND. Retain only TRUE results under three-valued logic. Apply paging last. Map queryable names to known backend fields and bind literal values as parameters.

## Expression support

| Group | Accepted expressions |
| --- | --- |
| Basic | AND, OR, NOT, comparisons, IS NULL, IS NOT NULL |
| Optional comparisons | LIKE, numeric BETWEEN, nonempty IN, negation |
| Spatial | Eight operators, with declared geometry types and compatible coordinates |
| Temporal | Fifteen operators with typed instant and interval operands |
| Property comparisons | Enable `PropertyComparisons` for scalar comparisons beyond property against literal |

Declare each extension in `Operators`. Functions, arrays, arithmetic, CASEI, and ACCENTI are unsupported. Use `IS NULL` instead of comparing with a bare null. The parser validates structure. The backend computes topology and temporal relationships.

For temporal predicates, only five operators allow mixed instant and interval arguments. CONTAINS, DURING, FINISHEDBY, FINISHES, MEETS, METBY, OVERLAPPEDBY, OVERLAPS, STARTEDBY, and STARTS require two intervals. Supply literal endpoints of equal precision in order. At least one must be closed. Use UTC timestamps with a two-digit hour and up to nine fractional digits. Features exposes instant fields. Standalone `cql2` also supports `IntervalType`.

Use [filter-crs](features-crs.md) for geometry literals. Declare extra systems in `AdditionalCRS` and in the collection CRS policy. Keep native axes. Rings must close. Geometry collections require at least two simple members of the same dimension. Nested collections and bbox members are invalid.

## Diagnose a rejected request

- Send filters only to the collection items route. Supply `filter` with `filter-lang` or `filter-crs`.
- Encode the query once. Duplicate keys, unsupported fields, invalid types, and unknown operators return 400. Inspect `common.Error.Cause` in private diagnostics.
- A request URI over the configured budget returns 414. A filter over its own budget returns 400.
- The parser caps input at 65,536 bytes, depth at 64, and nodes, JSON values, and coordinate containers at 4,096. You can lower those limits. Numeric tokens allow up to 1,024 characters and an absolute exponent of 1,024. Exact numbers retain `json.Number` precision.

## Run the checks

The standalone fuzz commands use execution counts on all toolchains. See [fuzz checks](dependency-baseline.md#run-and-diagnose-fuzz-checks) for CI budgets and failure replay.

```sh
make tools
make fmt
./scripts/check.sh --consumers
go test -race -count=1 ./cql2 ./features ./api
go test -run='^$' -fuzz='^FuzzParse$' -fuzztime=30000x -parallel=2 ./cql2
go test -run='^$' -fuzz='^FuzzParseQuery$' -fuzztime=100000x -parallel=2 ./features
go test -run='^$' -bench=BenchmarkParse -benchmem ./cql2
```

The parser and queryables routes cover a subset of Part 3. The deployment must verify filter results before claiming a conformance class.
