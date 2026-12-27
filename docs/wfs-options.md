# WFS filter mapping and GeoJSON output

English · [简体中文](wfs-options.zh-CN.md) · [Documentation](README.md)

## Map public FES references

Set either callback in [`Config.XMLFilter`](../wfs/filter.go) to resolve references for a deployment. Both XML POST and GET with a FES `FILTER` use these callbacks. A nil callback uses the built-in name or ID mapping.

Each callback receives an `XMLReference` with the original collection ID, the XML-decoded reference, its trimmed local name, and its resolved namespace URI. A prefix declaration in the nearest XML scope takes precedence over a GET `NAMESPACES` binding. An unqualified reference has an empty namespace URI. For `ResourceId`, the text before the first colon is a prefix when a colon is present.

Return the original declared field name from `ValueReference`. The engine uses the declared type to validate the comparison. Return the selected collection's original ID and the stable feature ID from `ResourceID`. The engine validates both IDs and delivers each feature ID once, in first occurrence order. For the standalone KVP `RESOURCEID` parameter, send the generated WFS feature ID.

Declared field names in the application namespace and valid WFS feature IDs must keep their original meanings. The engine rejects unbound prefixes, conflicting aliases, invalid results, and callback errors with an `InvalidParameterValue` exception at `FILTER`. It keeps callback errors in the server-side cause. Callbacks can run concurrently and receive the request context. The host chooses the authorized catalog and Reader.

## Preserve the Reader's GeoJSON

Set [`Config.GeoJSON.PreserveFeatures`](../wfs/feature.go) and return a complete GeoJSON Feature in `Feature.GeoJSON` for each result. Continue to populate the existing ID, geometry, and properties fields. The Reader transfers ownership of the raw bytes with the page. Supply only public values in any extra members.

The raw Feature must have a string or number `id` matching the public GeoJSON ID. This defaults to the Reader’s `Feature.ID`. If you configure `Config.GeoJSONID`, use the callback result. For example, mapping `42` to `roads.42` requires the raw `id` to be `"roads.42"`. A numeric token must match the public ID exactly, so `42` and `42.0` are distinct. GML identifiers and `RESOURCEID` filters still use the underlying Reader ID. Geometry and properties must match the Reader's values. Keys may appear in any order. The engine compares numbers by their exact token and strings by their decoded value. A null `properties` member is valid when the Reader supplies no properties. A `bbox` member must use the collection's coordinate dimensions.

The encoder retains the original ID type, numeric spelling, and public extra members. It compacts whitespace and applies JSON string escaping. The engine validates the entire page and emits an exception for an invalid result. `GeoJSON.MaxFeatureBytes` bounds each preserved feature, including input whitespace and output escaping. A zero value uses `MaxResponseBytes`, which also bounds the complete collection.

Set `Config.GeoJSON.OmitLinks` to omit the GeoJSON collection's pagination links. The engine generates counts and timestamps in both modes. Hits and zero-count requests return an empty `features` array. The zero-valued options use generated WFS feature IDs, encoded properties, and pagination links.

## Authorize before checking selectors

Use [Stage or StageDecoded](../wfs/stage.go) when a denied request must receive the host's authorization response even if the selector is invalid.

1. Call `wfs.Stage(ctx, input, limits, "cql_filter")` or pass ordered decoded fields to `StageDecoded`. Bound the original wire bytes before decoding. The first stage checks the envelope, duplicate keys, parameter names and limits. A malformed XML envelope can fail here.
2. Inspect `Operation()`, `TypeNames()`, `Namespaces()` and `ResourceIDs()` as untrusted hints. Authorize the caller and select a restricted catalog. Stop here for a denied request.
3. Call `staged.Validate(ctx)`, then `engine.HandleParsed(ctx, parsed)`. The engine binds fields to that catalog. Neither step reads the body again. Finish each response plan.

Declare the same extension names in `Config.FilterExtensions`. The host must validate and apply the filter. A Reader receives the uppercase name and decoded value in `Query.FilterExtension`. Only one of a host filter, FILTER, BBOX or RESOURCEID may be present. The original `Parse` and `ParseDecoded` accept standard parameters only.

## Public IDs and filtered paging

Set `Publication.EncodedIDCollection` to a stable public collection token. For example, token `001abc` and Reader ID `42` produce `f_001abc.NDI`. The suffix uses unpadded base64url. Use that ID for RESOURCEID or FES ResourceId. The token replaces the public type name in generated IDs. It cannot overlap another collection's ID, type name or token, or be combined with `FeatureIDPrefix`.

Use `Config.PageFilter` to translate a bound FES predicate into an equivalent declared extension for both paging links. For example, return `wfs.FilterExtension{Name: "cql_filter", Value: text}` where text is the expression your Reader evaluated. A zero result keeps FILTER. The engine controls the destination, offsets and query budget. `LowercasePageKeys` applies only to generated keys. The host must consume fixed PageEndpoint parameters before dispatch.

## Staging and paging limits

For staged requests, configure the same filter and window policies at both entry points.

```go
cfg.FilterExtensions = []string{"cql_filter", "single_line"}
cfg.MultilineFilterExtensions = []string{"cql_filter"}
cfg.AllowCrossingBBox = true
opts := wfs.StageOptions{
	FilterExtensions:          cfg.FilterExtensions,
	MultilineFilterExtensions: cfg.MultilineFilterExtensions,
	AllowCrossingBBox:         cfg.AllowCrossingBBox,
	DeferQueryCount:           true,
}
staged, err := opts.Stage(ctx, input, limits)
```

After checking the error, inspect each query's type and namespace in `staged.TypeNames()` for routing. The host may immediately deny access. Authorized requests still require `Validate`, which rejects multiple queries before the Reader runs. A missing Query, malformed XML envelope or oversized body still fails at staging. Use `opts.StageDecoded` for decoded GET fields.

Only cql_filter accepts CR and LF in this example. URL-encode each GET value once. Return decoded text from `PageFilter` and let the engine escape it. Duplicate keys, selector conflicts and link budgets are still checked.

For `bbox=170,-1,-170,2`, the Reader must query eastward from 170°E across the date line to 170°W. Keep the longitudes in that order. Collection metadata still requires west less than or equal to east.

If the Reader accepts nonempty whitespace-only filters, list their names in `WhitespaceFilterExtensions` on both `StageOptions` and `Config`. Declare each name in `FilterExtensions` first. Values with CR or LF also require `MultilineFilterExtensions`. Empty strings remain invalid. The Reader must validate the expression.

For a signed 32-bit backend offset, set `cfg.MaxPageOffset = 2147483647`. The engine omits links whose offsets exceed that limit. Zero leaves link offsets unrestricted. The host must still check incoming offsets.

By default, the engine caps the starting position at the match count before computing the previous page. Set `cfg.PreviousFromStartIndex = true` to subtract one page from the requested position, down to zero. With two matches, `STARTINDEX=9&COUNT=1` then returns an empty page with a previous link to position 8.

## Separate numeric input and output

Set `Field.FilterType` to Number on a String field to accept numeric comparisons while returning text such as `"NaN"`. For a Number field, `ExactNumberOutput` accepts bounded JSON numbers such as `1e400` and preserves their tokens in GML and typed GeoJSON. The XSD remains xsd:double. Clients that convert to float64 can still lose precision or overflow.

Enable `XMLFilter.PreserveNumberSpelling` for FES and `cql2.Options.PreserveNumberSpelling` for Text output to retain tokens such as `-1E-400`. The FES option implies exact conversion. `Literal.Number` remains authoritative. The encoder checks the spelling against that value and the target grammar. Set `ExplicitLogicalGrouping` to parenthesize nested logical operations. Dialect conversion stays with the host.

To retain `1e1025`, `0e-1025` or a fraction with 1,050 decimal places, use the same per-number limits for binding and encoding. Zero fields default independently to 1,024 bytes and an absolute exponent of 1,024. The maxima are 65,536 and 1,000,000,000 respectively. WFS accepts custom limits with `ExactNumbers`, `PreserveNumberSpelling` or `LexicalNumbers`. Request, expression and output field budgets stay unchanged. Enable `PropertyComparisons` for comparisons with a literal on the left.

```go
numbers := cql2.NumberLimits{MaxBytes: 2048, MaxExponent: 2048}
cfg.XMLFilter.PreserveNumberSpelling = true
cfg.XMLFilter.NumberLimits = numbers
textOptions := cql2.Options{
	Properties:          map[string]cql2.Type{"exact": cql2.Number},
	PropertyComparisons: true, PreserveNumberSpelling: true,
	NumberLimits: numbers,
}
```

For text forwarding, set `LexicalNumbers = true` on both `cfg.XMLFilter` and `cql2.Options`. This lets a token such as `1e1000000001` pass from FES to CQL2 Text. The parser checks syntax and byte limits and retains `Literal.NumberSpelling` without expanding the exponent. The backend must decide whether it can evaluate that number. Use the preceding configuration when you need normalization or an exponent limit.

This option applies to FES Number fields and scalar tokens in CQL2 Text. Limits on FES integers, geometry coordinates, CQL2 JSON input and string coercion still apply. Integer function arguments still require integral values within the configured exponent limit.

## Declare a raw GeoJSON projection

Set `GeoJSON.RawFeatures` and supply only the Reader ID and original Feature. A nil `Collection.RawGeoJSONFields` inherits the collection fields. An explicit map replaces them. By default, an empty map allows no properties.

```go
cfg.GeoJSON.RawFeatures = &wfs.RawFeaturePolicy{
	AllowArrayProperties: true, AllowEmptyPoint: true, AllowMixedDimensions: true,
}
collection.RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
	"tags": {ArrayElementType: cql2.Integer},
	"big":  {Type: cql2.Integer},
}
```

This example accepts integer arrays under tags and preserves large integers under big. A top-level Point with `coordinates: []` is allowed independently of null geometry. With these typed declarations, undeclared properties, nested arrays and invalid rows fail the entire page. The projection does not change the XSD, GML or filter fields.

When every nested member is public, use `JSONKind` to constrain the outer shape. Omit `Type` and `ArrayElementType` on that field.

```go
collection.RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
	"obj":     {JSONKind: wfs.JSONKindObject},
	"matrix":  {JSONKind: wfs.JSONKindArray},
	"exact":   {JSONKind: wfs.JSONKindScalar},
	"special": {JSONKind: wfs.JSONKindScalar},
}
```

Each field is nullable. Arrays can nest. Scalars may be strings, booleans or numbers. The token `1e400` stays numeric and `"NaN"` stays a string. Each object must have unique keys. The complete feature may reach depth 64 with its root at 0. `GeoJSON.MaxFeatureBytes` and `MaxResponseBytes` still apply.

A property can have different shapes across rows. Use `JSONKindObjectOrArray`, `JSONKindObjectOrScalar` or `JSONKindArrayOrScalar` to allow two shapes. Use `JSONKindAny` only when all shapes and nested contents are public.

With an explicit `RawGeoJSONFields` map, use `RawGeoJSONExtraField` to approve additional properties. The callback can run concurrently. Declared fields always use their original rules. An empty or unknown kind rejects the entire page.

```go
collection.RawGeoJSONFields = map[string]wfs.RawGeoJSONField{
	"nested": {JSONKind: wfs.JSONKindAny},
}
collection.RawGeoJSONExtraField = func(ctx context.Context, name string) wfs.JSONKind {
	if name == "big" {
		return wfs.JSONKindScalar
	}
	return ""
}
```
