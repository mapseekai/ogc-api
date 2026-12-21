# Public Go packages

English · [简体中文](public-api.zh-CN.md) · [Documentation](README.md)

Import subpackages of `github.com/mapseekai/ogc-api`. The core module requires Go 1.24.0. Workspace development and the Gin and Fiber examples require Go 1.25.0. See the [changelog](../CHANGELOG.md) for changes in development.

| Packages | Contract | Available in |
| --- | --- | --- |
| `wfs`, `wcs` | Read-only feature queries and native-grid coverage retrieval | [v0.2.0](release-v0.2.0.md) |
| `api`, `server`, `response` | Engines, snapshots, response ownership, and completion | v0.1.0-rc.1 |
| `common`, `cql2`, `features` | Resource metadata, typed filters, and read-only feature queries. The Reader evaluates filters and transforms coordinates. | v0.1.0-rc.1 |
| `tiles`, `maps`, `coverages`, `processes` | Provider interfaces for tiles, rendering, draft coverage reads (19-087 1.0.0rc4), and execution. Job storage belongs to the host. | v0.1.0-rc.1 |
| `kvp`, `owscore`, `wms`, `wmts`, `exception` | Parameter parsing, service descriptions, operations, and exception documents | v0.1.0-rc.1 |
| `adaptertest` | HTTP contract tests for host adapters, with fixtures built from `examples/demo` | v0.1.0-rc.1 |
| `providertest` | Features Reader contract tests against a caller fixture | [v0.1.0-rc.2](release-v0.1.0-rc.2.md) |

Test packages belong in test code. The runtime packages do not depend on `adaptertest`, `providertest`, web frameworks, or demo providers. Packages under `internal/` are private. Examples, scripts, and fixtures carry no import compatibility guarantee.

## Upgrade a consumer

Pin a version and review the [changelog](../CHANGELOG.md) and [v0.2.5 release notes](release-v0.2.5.md). Use keyed struct literals so new optional fields do not break builds. If you serialize `processes.Execute` to JSON, note that `Outputs` changed its tag from `omitempty` to `omitzero` in v0.2.1 so a non-nil empty map stays distinct from nil.

During v0 development, prefer optional configuration fields or separate small interfaces over adding required methods to existing Reader and Renderer interfaces. Document replacements and migration steps before removing a contract. Protocol support scope and Go API versions are tracked separately in [protocol support](compatibility.md).

Run `make tools` and `make apidiff`. [check_api.py](../scripts/check_api.py) compares all 19 public packages against `v0.2.4`, including `adaptertest` and `providertest`. Missing packages or incompatible declarations fail the check. Update the baseline in `scripts/check_api.py` after a new release is published.

`make consumers` verifies the standalone modules and calls the current library from an external module. Declaration comparisons cannot catch changes to defaults, status codes, validators, error identity, or resource ownership. Unit tests, runnable examples, and TCP contract tests cover those behaviors.

## Integration examples and diagnostics

[ExampleNew](../api/config_test.go) builds a snapshot from a Reader and reads one page. [ExamplePlan_Finish](../response/plan_test.go) shows GET and HEAD handling. After receiving a plan, always pass the actual byte count and read or write error to `Plan.Finish`, then check its return value. See [the net/http example](../examples/internal/nethttp/) for the full HTTP write flow.

Starting with rc.2, use `errors.Is(err, features.ErrFeatureTooLarge)` with `EncodeFeature`, stream read errors, or `Plan.ProtocolError` instead of matching error text. An oversized single feature returns a generic 500. If streaming has started, abort the transfer and call `Finish` with the transfer error instead of writing a second error body.

[ExampleCheckFeatures](../providertest/features_test.go) uses a stable fixture with string IDs. Build a query with `features.ParseQuery`, then pass the complete ordered list of expected IDs to `providertest.CheckFeatures`. Start at the first cursor page or `offset=0`. Each nonterminal fixture page must contain at least one feature. The helper checks paging, item lookup, EOF, early close, a pre-canceled `Next`, and CRS acknowledgements. Test projection accuracy with known coordinates and set deadlines for blocking I/O separately.
