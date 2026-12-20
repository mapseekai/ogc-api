# v0.2.1 release notes

English · [简体中文](release-v0.2.1.zh-CN.md) · [Known issues](../KNOWN_ISSUES.md)

December 20, 2026. This patch changes how the library negotiates HTTP responses, saves process output selections, and validates time filters. If you store jobs as JSON, check your encoder before upgrading.

## Process results and stored jobs

For a process with two outputs, `message` and `copy`, the following selections give the same document for synchronous execution and a completed job.

| Request field | Document contents |
| --- | --- |
| Omit `outputs` | Both outputs |
| `"outputs":{}` | An empty object, `{}` |
| `"outputs":{"message":{}}` | Only `message` |

In Go, keep `processes.Execute.Outputs` nil to select all outputs. A non-nil empty map selects none. Its JSON tag changes from `omitempty` to `omitzero`. Go 1.24 and later preserve that distinction with `encoding/json`. Check custom encoders, reflection code, and database mappings. If an older encoder dropped an empty map, the stored JSON alone cannot recover the original selection. Compare it with the original request before repairing a record.

- `Service.Normalize` defaults an empty `OutputTransmission` list to `value`. Declare `reference` to support links.
- An invalid client selection returns 400. An invalid selection read from storage returns 500. Compare the stored output names with the current process description.
- A streamed output in a document retains its bytes even at `MaxDocumentBytes = math.MaxInt` on 64-bit systems. Keep a finite budget for the encoded document, including base64 expansion. The default is 8 MiB.

## HTTP clients and adapters

- Send `Accept: application/json` to dismiss a job. For a visible job, the engine checks negotiation and cancellation before calling `Dismiss`. With `Accept: application/json;q=0, application/json;profile=""`, plain JSON is excluded and the engine returns 406. An empty parameter value requires the parameter to exist.
- Forward all `Accept` and `Prefer` lines in order, as the net/http, Gin, and Fiber examples do. Empty list elements between media ranges are ignored. A list of just commas and spaces yields 406. An absent header still uses the default.
- With both execution modes available, `Prefer: respond-async` and `Prefer: respond-async=""` both request a job. A successful submission returns 201 and `Location`. Check `Preference-Applied: respond-async` to see whether the preference was honored. Text inside a quoted extension and non-ASCII lookalikes do not select async execution. The generated OpenAPI document describes output selection and the optional response header.
- Job `self` links retain the cursor and limit. Collection, feature, and job page links must fit `MaxParameters` and `MaxQueryBytes` after encoding. Leave room for paging parameters and percent-encoded cursors.

## Time filters

Send two-digit hours, a decimal point for fractional seconds, and valid UTC offsets in `datetime` and WFS timestamps. Trailing zeros after nine fractional digits are allowed. A nonzero digit beyond nanoseconds causes a validation error, including at either end of an interval. Choose the rounding policy in your client before sending higher-precision timestamps.

## Upgrade from v0.2.0

The core still requires Go 1.24.0 and uses only the standard library. Import paths and provider methods stay the same. Run these commands in a module that imports a [public package](public-api.md).

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.1
GOWORK=off go mod verify
GOWORK=off go test ./...
```

Expect `all modules verified` and a passing test suite. The [README example](../README.md#add-the-library-to-a-go-module) prints `200 Roads`.

From the repository root, use Go 1.25 or later and run `go test ./... ./examples/gin/... ./examples/fiber3/...`. The workspace uses local sources. In the v0.2.1 tag, the standalone Gin and Fiber examples pin v0.2.0. Run the upgrade commands in each example module to test the published patch. The stream tests now allow a bounded wait for capacity after a disconnect. The engine still releases the slot after the finish observer returns.

See the [resource API guide](ogc-api.md) and [protocol matrix](compatibility.md). The historical WMTS and Features results still apply. WFS and WCS have local interoperability tests and no official ETS result.
