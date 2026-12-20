# Standalone CQL2 parsing and Text encoding

English · [简体中文](cql2-extensions.zh-CN.md) · [Features filtering](features-filtering.md)

Use `cql2.Parse` with `cql2.Text` or `cql2.JSON` to validate a filter and obtain a typed expression. The caller evaluates the expression and enforces backend authorization.

## Error categories

All parse and encoding errors match `errors.Is(err, cql2.ErrInvalid)`. Match a specific category to decide how to handle a failure. Error messages omit input values.

| Category | Meaning |
| --- | --- |
| `ErrSyntax`, `ErrEncoding` | Invalid grammar or character encoding |
| `ErrUnknownProperty`, `ErrType` | Unavailable property, invalid type, or incompatible value |
| `ErrByteLimit`, `ErrNodeLimit`, `ErrDepthLimit` | Byte, node, or nesting budget exceeded |
| `ErrUnsupported` | A recognized capability is disabled, or the encoding target lacks a declared function |
| `ErrInvalidOptions` | Conflicting or invalid policy |
| `ErrUnrepresentable` | The target Text profile cannot preserve the supplied representation |

The parser checks fields, types, and budgets before reporting a disabled capability. A host with a separate compatibility parser can restrict fallback to `ErrUnsupported` and enforce the same field authorization and resource limits in both parsers.

```go
expression, err := cql2.Parse(filter, cql2.Text, options)
if errors.Is(err, cql2.ErrUnsupported) {
	expression, err = parseCompatibilityFilter(filter, options)
}
```

## Property resolution and source positions

Set `Options.Properties` to a static allowlist or use `Options.ResolveProperty` with a nil `Properties` map. The resolver receives decoded names, including spaces and doubled double quotes in Text identifiers when `QuotedPropertyNames` is enabled. Return `false` for an unavailable name. The library calls the resolver once per distinct referenced name per successful call. A shared resolver must support concurrent calls. The same contract applies to Text, JSON, and encoding validation.

Call `ParseWithSource` to recover the spelling of a Text literal. `result.Literals` lists half-open UTF-8 byte spans in source order. Follow each span's zero-based `Path` through `result.Expression.Args` to find the literal. An empty path selects the root. For example, a span can recover `1.0E+1` while its AST literal holds the exact number `10`. Interval and geometry literals each occupy one span. Keep the input string while you need the original bytes.

The span count and each path length are limited by `MaxNodes` and `MaxDepth`. `MaxBytes` limits the input. JSON returns a nil span slice.

## Text dialect

Set independent fields in `Options.TextDialect` for a call. JSON uses its standard profile.

| Field | Behavior |
| --- | --- |
| `Arithmetic` | Enables binary `*`, `/`, `+`, and `-` with left associativity. Multiplication and division bind more tightly than addition and subtraction. Arithmetic binds more tightly than comparison. |
| `UnarySigns` | Enables prefix `+` and `-` on scalar expressions, with higher precedence than binary arithmetic. A numeric literal with a sign attached remains valid in the standard profile. Either arithmetic option permits scalar parentheses. |
| `ILike` | Enables `ILIKE` and `NOT ILIKE` for a string operand and a string pattern literal. The backend defines case handling. |
| `Functions` | Maps lowercase ASCII identifiers to fixed `FunctionSignature` values. Calls are case-insensitive. Each signature declares parameter and return types. A zero-length parameter list takes no arguments. The AST stores the name in `Operator` on a `Function` node. |
| `LiteralBackslashes` | Preserves each backslash in a single-quoted string. Double an apostrophe to represent it inside the string. By default, CQL2 character escapes are decoded. |
| `CoerceStringLiterals` | Allows a comparison, `IN` list, `BETWEEN` bound, or function parameter to convert a string literal to the required numeric, Boolean, date, or timestamp type. Conversion preserves exact numbers and requires an integral value for `Integer`. Boolean strings accept `true` or `false` case-insensitively. Temporal strings follow the standard literal grammar. |

For `name ILIKE 'A%' AND amount + 1 > 3`, enable `ILike` and `Arithmetic`. Use `Operators` for standard optional spatial and temporal predicates. Property references still pass through the declared allowlist or resolver.

By default, the first operand of a scalar comparison must reference a property and subsequent operands must be property-free. This rule also applies inside arithmetic and function arguments. For example, `height + 1 > 3` is allowed, while `height > width + 1` requires `PropertyComparisons`.

## Encode a typed predicate

Pass a typed AST and the target profile to `cql2.EncodeText`. The encoder uses canonical operators and escapes, preserves exact numbers, and can flatten adjacent `AND` or `OR` groups with the same operator. A populated `PropertyType` must agree with the target property declaration. Set `QuotedPropertyNames` if the target accepts extended quoted identifiers.

Limits apply to the tree walk, every output write, and the emitted Text. On an invalid or unrepresentable expression, the encoder returns an empty string and an error. Text geometries inherit the target CRS. Geometry envelopes from JSON and explicit CRS metadata that differs from the target produce `ErrUnrepresentable`.
